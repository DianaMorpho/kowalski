package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

func newClassifySession(id, bot string, minute int) *model.Session {
	return &model.Session{ID: id, CLI: "claude-code", BotAppID: bot, TranscriptPath: "/t/" + id, LastActivityAt: time.Unix(int64(minute)*60, 0)}
}

func promptSessionIDs(t *testing.T, prompt string) []string {
	t.Helper()
	var input struct {
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
	}
	_, encoded, found := strings.Cut(prompt, "\nInput:\n")
	require.True(t, found)
	require.NoError(t, json.Unmarshal([]byte(encoded), &input))
	ids := []string{}
	for _, session := range input.Sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

func newTestClassifyService(answer string) (*service_impl.ClassifyServiceImpl, *fakeAsker, *fakeDirectionRepo) {
	asker := &fakeAsker{answer: answer}
	directionRepo := &fakeDirectionRepo{}
	service := &service_impl.ClassifyServiceImpl{
		Asker: asker,
		SessionLister: &fakeSessionLister{sessions: []*model.Session{
			newClassifySession("s1", "bot1", 1),
			newClassifySession("s2", "bot1", 2),
			newClassifySession("s3", "bot2", 3),
		}},
		TranscriptReader: &fakeTranscriptReader{results: map[string]*readResult{
			"/t/s1": {transcript: &model.Transcript{Title: "title-one", HumanMessages: []*model.HumanMessage{{Message: model.Message{Text: "message-one"}}}}},
			"/t/s2": {transcript: &model.Transcript{Title: "title-two"}},
			"/t/s3": {transcript: &model.Transcript{Title: "title-three"}},
		}},
		DirectionRepo: directionRepo,
	}
	return service, asker, directionRepo
}

// TestClassifyServiceImplClassify covers:
// - when sessions are open, sends their titles and last messages and the existing directions to the asker
// - when a bot is excluded, does not send its sessions
// - when a session is closed, does not send it
// - when another agent started a headless session, does not send it
// - when a Claude Code session has no transcript yet, does not send it
// - when a session is not Claude Code, sends the title botmux keeps for it
// - when sessions are sent, sends them newest activity first
// - when there are more than 80 sessions, sends the 80 with the newest activity
// - when a transcript file does not exist, skips that session
// - when a transcript cannot be read for another reason, returns the error
// - when the asker answers with unknown ids, repeated ids and empty directions, returns the cleaned classification
// - when the asker fails, returns its error
// - when the lister cannot read some bots, returns their ids
func TestClassifyServiceImplClassify(t *testing.T) {
	ctx := context.Background()
	const answer = `{"directions":[{"name":"billing","description":"money","sessionIds":["s1","s1","ghost"]},{"name":"empty","description":"","sessionIds":["ghost"]}],"unassigned":["s2","ghost"]}`

	t.Run("when sessions are open, sends their titles and last messages and the existing directions to the asker", func(t *testing.T) {
		service, asker, directionRepo := newTestClassifyService(answer)
		existing, err := model.NewDirection("infra", "servers")
		require.NoError(t, err)
		require.NoError(t, directionRepo.Create(ctx, existing))

		_, err = service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Contains(t, asker.prompt, "title-one")
		assert.Contains(t, asker.prompt, "message-one")
		assert.Contains(t, asker.prompt, "infra")
		assert.Contains(t, asker.prompt, "servers")
		assert.NotEmpty(t, asker.schema)
	})
	t.Run("when a bot is excluded, does not send its sessions", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)

		_, err := service.Classify(ctx, []string{"bot2"})

		require.NoError(t, err)
		assert.NotContains(t, asker.prompt, "title-three")
		assert.Contains(t, asker.prompt, "title-two")
	})
	t.Run("when a session is closed, does not send it", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		service.SessionLister.(*fakeSessionLister).sessions[1].Closed = true

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"s3", "s1"}, promptSessionIDs(t, asker.prompt))
	})
	t.Run("when another agent started a headless session, does not send it", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		service.SessionLister.(*fakeSessionLister).sessions[1].HeadlessID = "hl_1"

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"s3", "s1"}, promptSessionIDs(t, asker.prompt))
	})
	t.Run("when a Claude Code session has no transcript yet, does not send it", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		service.SessionLister.(*fakeSessionLister).sessions[1].TranscriptPath = ""

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"s3", "s1"}, promptSessionIDs(t, asker.prompt))
	})
	t.Run("when a session is not Claude Code, sends the title botmux keeps for it", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		lister := service.SessionLister.(*fakeSessionLister)
		lister.sessions = append(lister.sessions, &model.Session{ID: "a1", CLI: "antigravity", LastActivityAt: time.Unix(240, 0)})
		service.TurnSendReader = &fakeTurnSendReader{transcripts: map[string]*model.Transcript{"a1": {Title: "title-antigravity"}}}

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"a1", "s3", "s2", "s1"}, promptSessionIDs(t, asker.prompt))
		assert.Contains(t, asker.prompt, "title-antigravity")
	})
	t.Run("when sessions are sent, sends them newest activity first", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"s3", "s2", "s1"}, promptSessionIDs(t, asker.prompt))
	})
	t.Run("when there are more than 80 sessions, sends the 80 with the newest activity", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		lister := service.SessionLister.(*fakeSessionLister)
		lister.sessions = nil
		for minute := 1; minute <= 81; minute++ {
			lister.sessions = append(lister.sessions, newClassifySession(fmt.Sprintf("m%d", minute), "bot1", minute))
		}

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		ids := promptSessionIDs(t, asker.prompt)
		assert.Len(t, ids, 80)
		assert.Equal(t, "m81", ids[0])
		assert.NotContains(t, ids, "m1")
	})
	t.Run("when a transcript file does not exist, skips that session", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		service.TranscriptReader.(*fakeTranscriptReader).results["/t/s2"] = &readResult{err: fmt.Errorf("open transcript: %w", fs.ErrNotExist)}

		_, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.NotContains(t, asker.prompt, "title-two")
	})
	t.Run("when a transcript cannot be read for another reason, returns the error", func(t *testing.T) {
		service, _, _ := newTestClassifyService(answer)
		readErr := errors.New("bad transcript")
		service.TranscriptReader = &fakeTranscriptReader{results: map[string]*readResult{
			"/t/s1": {err: readErr}, "/t/s2": {err: readErr}, "/t/s3": {err: readErr},
		}}

		_, err := service.Classify(ctx, nil)

		assert.ErrorIs(t, err, readErr)
	})
	t.Run("when the asker answers with unknown ids, repeated ids and empty directions, returns the cleaned classification", func(t *testing.T) {
		service, _, _ := newTestClassifyService(answer)

		got, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		require.Len(t, got.Directions, 1)
		assert.Equal(t, "billing", got.Directions[0].Name)
		assert.Equal(t, "money", got.Directions[0].Description)
		assert.Equal(t, []string{"s1"}, got.Directions[0].SessionIDs)
		assert.Equal(t, []string{"s2"}, got.Unassigned)
	})
	t.Run("when the asker fails, returns its error", func(t *testing.T) {
		service, asker, _ := newTestClassifyService(answer)
		asker.err = errors.New("claude down")

		_, err := service.Classify(ctx, nil)

		assert.ErrorIs(t, err, asker.err)
	})
	t.Run("when the lister cannot read some bots, returns their ids", func(t *testing.T) {
		service, _, _ := newTestClassifyService(answer)
		service.SessionLister.(*fakeSessionLister).unreachable = []string{"bot9"}

		classification, err := service.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"bot9"}, classification.UnreachableBotAppIDs)
	})
}

// TestClassifyServiceImplSaveClassification covers:
// - when a direction does not exist, creates it with its description and sessions
// - when a direction exists, keeps its description and adds the sessions
// - when saved twice, stores the same directions and sessions
// - when a direction has no name, returns ErrEmptyName
// - when a session is in another direction, moves it into the classified direction and returns the move
// - when a session is listed under two directions, returns ErrSessionInTwoDirections and stores nothing
// - when a later direction takes a session from an earlier one, returns the earlier one with its final sessions
// - when the sessions cannot be stored, returns the error and creates no direction
func TestClassifyServiceImplSaveClassification(t *testing.T) {
	ctx := context.Background()
	newClassification := func() *model.Classification {
		return &model.Classification{Directions: []*model.ClassifiedDirection{
			{Name: "billing", Description: "proposed", SessionIDs: []string{"s2", "s1"}},
		}}
	}

	t.Run("when a direction does not exist, creates it with its description and sessions", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")

		got, err := service.SaveClassification(ctx, newClassification())

		require.NoError(t, err)
		require.Len(t, directionRepo.stored, 1)
		assert.Equal(t, "proposed", directionRepo.stored[0].Description)
		assert.Equal(t, []string{"s1", "s2"}, directionRepo.stored[0].SessionIDs)
		require.Len(t, got, 1)
		assert.Equal(t, "billing", got[0].Direction.Name)
	})
	t.Run("when a direction exists, keeps its description and adds the sessions", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")
		existing, err := model.NewDirection("billing", "mine")
		require.NoError(t, err)
		existing.Assign("s0")
		require.NoError(t, directionRepo.Create(ctx, existing))

		_, err = service.SaveClassification(ctx, newClassification())

		require.NoError(t, err)
		require.Len(t, directionRepo.stored, 1)
		assert.Equal(t, "mine", directionRepo.stored[0].Description)
		assert.Equal(t, []string{"s0", "s1", "s2"}, directionRepo.stored[0].SessionIDs)
	})
	t.Run("when saved twice, stores the same directions and sessions", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")

		_, err := service.SaveClassification(ctx, newClassification())
		require.NoError(t, err)
		_, err = service.SaveClassification(ctx, newClassification())

		require.NoError(t, err)
		require.Len(t, directionRepo.stored, 1)
		assert.Equal(t, "proposed", directionRepo.stored[0].Description)
		assert.Equal(t, []string{"s1", "s2"}, directionRepo.stored[0].SessionIDs)
	})
	t.Run("when a direction has no name, returns ErrEmptyName", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")
		classification := &model.Classification{Directions: []*model.ClassifiedDirection{{SessionIDs: []string{"s1"}}}}

		_, err := service.SaveClassification(ctx, classification)

		assert.ErrorIs(t, err, model.ErrEmptyName)
		assert.Empty(t, directionRepo.stored)
	})
	t.Run("when a session is in another direction, moves it into the classified direction and returns the move", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")
		existing, err := model.NewDirection("infra", "")
		require.NoError(t, err)
		existing.Assign("s1", "s3")
		require.NoError(t, directionRepo.Create(ctx, existing))

		got, err := service.SaveClassification(ctx, newClassification())

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, []*model.SessionMove{{SessionID: "s1", FromDirection: "infra"}}, got[0].MovedSessions)
		assert.Equal(t, []string{"s3"}, directionRepo.stored[0].SessionIDs)
		assert.Equal(t, []string{"s1", "s2"}, directionRepo.stored[1].SessionIDs)
	})
	t.Run("when a session is listed under two directions, returns ErrSessionInTwoDirections and stores nothing", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")
		classification := newClassification()
		classification.Directions = append(classification.Directions, &model.ClassifiedDirection{Name: "infra", SessionIDs: []string{"s1"}})

		_, err := service.SaveClassification(ctx, classification)

		assert.ErrorIs(t, err, model.ErrSessionInTwoDirections)
		assert.Empty(t, directionRepo.stored)
	})
	t.Run("when a later direction takes a session from an earlier one, returns the earlier one with its final sessions", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")
		existing, err := model.NewDirection("infra", "")
		require.NoError(t, err)
		existing.Assign("s1", "s3")
		require.NoError(t, directionRepo.Create(ctx, existing))
		classification := &model.Classification{Directions: []*model.ClassifiedDirection{
			{Name: "infra", SessionIDs: []string{"s2"}},
			{Name: "billing", SessionIDs: []string{"s3"}},
		}}

		got, err := service.SaveClassification(ctx, classification)

		require.NoError(t, err)
		assert.Equal(t, []string{"s1", "s2"}, got[0].Direction.SessionIDs)
		assert.Equal(t, []string{"s1", "s2"}, directionRepo.stored[0].SessionIDs)
	})
	t.Run("when the sessions cannot be stored, returns the error and creates no direction", func(t *testing.T) {
		service, _, directionRepo := newTestClassifyService("")
		errUpdate := errors.New("disk full")
		directionRepo.updateErr = errUpdate

		_, err := service.SaveClassification(ctx, newClassification())

		assert.ErrorIs(t, err, errUpdate)
		assert.Empty(t, directionRepo.stored)
	})
}
