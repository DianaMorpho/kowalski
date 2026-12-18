package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type promptDirection struct {
	Number        int      `json:"number"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	SessionTitles []string `json:"sessionTitles"`
}

type promptSession struct {
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	Messages []string `json:"messages"`
}

type autoClassifyPrompt struct {
	Directions []promptDirection `json:"directions"`
	Sessions   []promptSession   `json:"sessions"`
}

func readAutoClassifyPrompt(t *testing.T, prompt string) *autoClassifyPrompt {
	t.Helper()
	_, encoded, found := strings.Cut(prompt, "\nInput:\n")
	require.True(t, found)
	var input autoClassifyPrompt
	require.NoError(t, json.Unmarshal([]byte(encoded), &input))
	return &input
}

func (p *autoClassifyPrompt) sessionTitles() []string {
	return xslices.Map(p.Sessions, func(s promptSession) string { return s.Title })
}

type autoClassifyFixture struct {
	service       *service_impl.ClassifyServiceImpl
	asker         *fakeAsker
	lister        *fakeSessionLister
	directionRepo *fakeDirectionRepo
	messageRepo   *fakeMessageRepo
	cursorRepo    *fakeClassifyCursorRepo
}

func newUnassignedSession(id, title string, minute int) *model.Session {
	return &model.Session{ID: id, CLI: "antigravity", Title: title, LastActivityAt: time.Unix(int64(minute)*60, 0)}
}

func newMessageAt(sessionID, id, sender string, minute int, text string) model.Message {
	return model.Message{SessionID: sessionID, ID: id, Sender: sender, At: time.Unix(int64(minute)*60, 0).UTC(), Text: text}
}

// newAutoClassifyFixture has the direction billing holding session b1, the direction infra, the open sessions u1 and u2
// in no direction, and the closed session c1 in no direction. Only u1 has messages.
func newAutoClassifyFixture(t *testing.T, answer string) *autoClassifyFixture {
	t.Helper()
	ctx := context.Background()
	f := &autoClassifyFixture{
		asker:         &fakeAsker{answer: answer},
		directionRepo: &fakeDirectionRepo{},
		messageRepo:   newFakeMessageRepo(),
		cursorRepo:    newFakeClassifyCursorRepo(),
		lister: &fakeSessionLister{sessions: []*model.Session{
			newUnassignedSession("b1", "invoice export", 1),
			newUnassignedSession("u1", "rounding bug in invoices", 3),
			newUnassignedSession("u2", "set up the new server", 2),
			{ID: "c1", Title: "old work", Closed: true, LastActivityAt: time.Unix(240, 0)},
		}},
	}
	billing, err := model.NewDirection("billing", "money")
	require.NoError(t, err)
	billing.Assign("b1")
	infra, err := model.NewDirection("infra", "servers")
	require.NoError(t, err)
	require.NoError(t, f.directionRepo.Create(ctx, billing))
	require.NoError(t, f.directionRepo.Create(ctx, infra))
	f.messageRepo.humanMessages = []*model.HumanMessage{{Message: newMessageAt("u1", "h1", model.SenderHuman, 10, "invoices round the cents wrong")}}
	f.messageRepo.botMessages = []*model.BotMessage{{Message: newMessageAt("u1", "o1", model.SenderBot, 11, "please take the rounding fix")}}
	f.messageRepo.sessionMessages = []*model.SessionMessage{{Message: newMessageAt("u1", "m1", model.SenderSession, 12, "fixed the rounding")}}
	f.service = &service_impl.ClassifyServiceImpl{
		Asker:              f.asker,
		SessionLister:      f.lister,
		DirectionRepo:      f.directionRepo,
		MessageRepo:        f.messageRepo,
		ClassifyCursorRepo: f.cursorRepo,
	}
	return f
}

func (f *autoClassifyFixture) sessionsOf(t *testing.T, name string) []string {
	t.Helper()
	direction, err := f.directionRepo.GetByName(context.Background(), name)
	require.NoError(t, err)
	return direction.SessionIDs
}

// answerFor answers with the direction number and confidence for each session number.
func answerFor(choices ...string) string {
	return `{"sessions":[` + strings.Join(choices, ",") + `]}`
}

func choice(session, direction int, confidence string) string {
	return fmt.Sprintf(`{"session":%d,"direction":%d,"confidence":%q,"reason":"r%d"}`, session, direction, confidence, session)
}

// TestClassifyServiceImplClassifyUnassigned covers:
// - when open sessions are in no direction, sends their titles and newest human, bot and session messages, and the directions with the titles of their sessions
// - when the stored messages keep a title for a session, sends that title instead of the one botmux keeps
// - when a session is in a direction or closed, does not send it
// - when a session has no title and no messages, does not send it
// - when there are no directions, asks nothing
// - when the answer is confident, puts the session in the direction and records the newest message it read
// - when the answer is not confident or names no direction, leaves the session in no direction and still records the newest message it read
// - when the answer names a direction number not in the prompt, creates no direction and leaves the session in no direction
// - when the session went into another direction while the answer was coming, leaves it there
// - when the direction went away while the answer was coming, leaves the session in no direction
// - when no message came since the last try, does not ask again, and asks again once a message comes
// - when a session with only a title was tried, does not ask again until a message comes
// - when the answer repeats a session or names unknown session numbers, keeps the first answer for each known session
// - when the answer leaves a session out, records nothing for it, so it is asked next time
// - when more than 30 sessions are in no direction, sends the 30 with the newest activity
// - when the asker fails, returns its error, assigns nothing and records nothing
func TestClassifyServiceImplClassifyUnassigned(t *testing.T) {
	ctx := context.Background()

	t.Run("when open sessions are in no direction, sends their titles and newest human, bot and session messages, and the directions with the titles of their sessions", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor())

		_, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		input := readAutoClassifyPrompt(t, f.asker.prompt)
		require.Len(t, input.Sessions, 2)
		assert.Equal(t, 1, input.Sessions[0].Number)
		assert.Equal(t, "rounding bug in invoices", input.Sessions[0].Title)
		assert.Equal(t, []string{"[human] invoices round the cents wrong", "[bot] please take the rounding fix", "[session] fixed the rounding"}, input.Sessions[0].Messages)
		require.Len(t, input.Directions, 2)
		assert.Equal(t, 1, input.Directions[0].Number)
		assert.Equal(t, "billing", input.Directions[0].Name)
		assert.Equal(t, "money", input.Directions[0].Description)
		assert.Equal(t, []string{"invoice export"}, input.Directions[0].SessionTitles)
		assert.Equal(t, "infra", input.Directions[1].Name)
		assert.NotEmpty(t, f.asker.schema)
		assert.Equal(t, []llm.CallScope{{}}, f.asker.scopes, "a call about several sessions is about none")
	})
	t.Run("when the stored messages keep a title for a session, sends that title instead of the one botmux keeps", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor())
		f.messageRepo.cursors["u1"] = &model.TranscriptCursor{SessionID: "u1", Title: "Invoice rounding fix"}

		_, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"Invoice rounding fix", "set up the new server"}, readAutoClassifyPrompt(t, f.asker.prompt).sessionTitles())
	})
	t.Run("when a session is in a direction or closed, does not send it", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor())

		_, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.NotContains(t, readAutoClassifyPrompt(t, f.asker.prompt).sessionTitles(), "invoice export")
		assert.NotContains(t, readAutoClassifyPrompt(t, f.asker.prompt).sessionTitles(), "old work")
	})
	t.Run("when a session has no title and no messages, does not send it", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor())
		f.lister.sessions[2].Title = " "

		_, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"rounding bug in invoices"}, readAutoClassifyPrompt(t, f.asker.prompt).sessionTitles())
	})
	t.Run("when there are no directions, asks nothing", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor())
		f.directionRepo.stored = nil

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Empty(t, f.asker.prompts)
		assert.Empty(t, classification.Matches)
		assert.Empty(t, f.cursorRepo.cursorMap)
	})
	t.Run("when the answer is confident, puts the session in the direction and records the newest message it read", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 1, "high")))

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"b1", "u1"}, f.sessionsOf(t, "billing"))
		require.Len(t, classification.Matches, 1)
		assert.Equal(t, "u1", classification.Matches[0].Session.ID)
		assert.Equal(t, "billing", classification.Matches[0].DirectionName)
		assert.Equal(t, "r1", classification.Matches[0].Reason)
		assert.True(t, classification.Matches[0].Assigned)
		assert.Equal(t, model.MessagePosition{At: time.Unix(720, 0).UTC(), SessionID: "u1", MessageID: "m1"}, f.cursorRepo.cursorMap["u1"].SeenUntil)
	})
	t.Run("when the answer is not confident or names no direction, leaves the session in no direction and still records the newest message it read", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 1, "low"), choice(2, 0, "high")))

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"b1"}, f.sessionsOf(t, "billing"))
		assert.Empty(t, f.sessionsOf(t, "infra"))
		assert.Equal(t, 0, classification.AssignedCount())
		assert.Equal(t, "billing", classification.Matches[0].DirectionName)
		assert.Empty(t, classification.Matches[1].DirectionName)
		assert.Contains(t, f.cursorRepo.cursorMap, "u1")
		assert.Contains(t, f.cursorRepo.cursorMap, "u2")
	})
	t.Run("when the answer names a direction number not in the prompt, creates no direction and leaves the session in no direction", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 3, "high"), choice(2, -1, "high")))

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Len(t, f.directionRepo.stored, 2)
		assert.Equal(t, 0, classification.AssignedCount())
		assert.Empty(t, classification.Matches[0].DirectionName)
	})
	t.Run("when the session went into another direction while the answer was coming, leaves it there", func(t *testing.T) {
		f := newAutoClassifyFixture(t, "")
		f.asker.reply = func(prompt string) string {
			infra, _ := f.directionRepo.GetByName(ctx, "infra")
			infra.Assign("u1")
			_ = f.directionRepo.Update(ctx, infra)
			return answerFor(choice(1, 1, "high"))
		}

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"b1"}, f.sessionsOf(t, "billing"))
		assert.Equal(t, []string{"u1"}, f.sessionsOf(t, "infra"))
		assert.False(t, classification.Matches[0].Assigned)
	})
	t.Run("when the direction went away while the answer was coming, leaves the session in no direction", func(t *testing.T) {
		f := newAutoClassifyFixture(t, "")
		f.asker.reply = func(prompt string) string {
			billing, _ := f.directionRepo.GetByName(ctx, "billing")
			_ = f.directionRepo.Delete(ctx, billing)
			return answerFor(choice(1, 1, "high"))
		}

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Len(t, f.directionRepo.stored, 1)
		assert.Empty(t, f.sessionsOf(t, "infra"))
		assert.False(t, classification.Matches[0].Assigned)
	})
	t.Run("when no message came since the last try, does not ask again, and asks again once a message comes", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 1, "low")))
		f.lister.sessions[2].Closed = true
		_, err := f.service.ClassifyUnassigned(ctx)
		require.NoError(t, err)

		_, err = f.service.ClassifyUnassigned(ctx)
		require.NoError(t, err)
		asksBeforeNewMessage := len(f.asker.prompts)
		f.messageRepo.humanMessages = append(f.messageRepo.humanMessages, &model.HumanMessage{Message: newMessageAt("u1", "h2", model.SenderHuman, 20, "also the tax")})
		_, err = f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, 1, asksBeforeNewMessage)
		assert.Len(t, f.asker.prompts, 2)
		assert.Contains(t, f.asker.prompt, "also the tax")
	})
	t.Run("when a session with only a title was tried, does not ask again until a message comes", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 0, "low")))
		f.lister.sessions[1].Closed = true
		_, err := f.service.ClassifyUnassigned(ctx)
		require.NoError(t, err)

		_, err = f.service.ClassifyUnassigned(ctx)
		require.NoError(t, err)
		asksBeforeNewMessage := len(f.asker.prompts)
		f.messageRepo.humanMessages = append(f.messageRepo.humanMessages, &model.HumanMessage{Message: newMessageAt("u2", "h3", model.SenderHuman, 1, "which region?")})
		_, err = f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, 1, asksBeforeNewMessage)
		assert.Len(t, f.asker.prompts, 2)
	})
	t.Run("when the answer repeats a session or names unknown session numbers, keeps the first answer for each known session", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 2, "low"), choice(1, 1, "high"), choice(0, 1, "high"), choice(7, 1, "high")))

		classification, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		require.Len(t, classification.Matches, 1)
		assert.Equal(t, "infra", classification.Matches[0].DirectionName)
		assert.Equal(t, []string{"b1"}, f.sessionsOf(t, "billing"))
	})
	t.Run("when the answer leaves a session out, records nothing for it, so it is asked next time", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 0, "low")))

		_, err := f.service.ClassifyUnassigned(ctx)
		require.NoError(t, err)
		recordedAfterFirstTry := slices.Collect(maps.Keys(f.cursorRepo.cursorMap))
		_, err = f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"u1"}, recordedAfterFirstTry)
		assert.Equal(t, []string{"set up the new server"}, readAutoClassifyPrompt(t, f.asker.prompt).sessionTitles())
	})
	t.Run("when more than 30 sessions are in no direction, sends the 30 with the newest activity", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor())
		f.lister.sessions = nil
		for i := range 31 {
			f.lister.sessions = append(f.lister.sessions, newUnassignedSession(fmt.Sprintf("n%d", i), fmt.Sprintf("work %d", i), i))
		}

		_, err := f.service.ClassifyUnassigned(ctx)

		require.NoError(t, err)
		titles := readAutoClassifyPrompt(t, f.asker.prompt).sessionTitles()
		assert.Len(t, titles, 30)
		assert.Equal(t, "work 30", titles[0])
		assert.NotContains(t, titles, "work 0")
	})
	t.Run("when the asker fails, returns its error, assigns nothing and records nothing", func(t *testing.T) {
		errAsk := errors.New("agy down")
		f := newAutoClassifyFixture(t, "")
		f.asker.err = errAsk

		_, err := f.service.ClassifyUnassigned(ctx)

		assert.ErrorIs(t, err, errAsk)
		assert.Equal(t, []string{"b1"}, f.sessionsOf(t, "billing"))
		assert.Empty(t, f.cursorRepo.cursorMap)
	})
}

// TestClassifyServiceImplProposeForUnassigned covers:
// - when the answer is confident, returns the match and writes neither the session's direction nor what it read
func TestClassifyServiceImplProposeForUnassigned(t *testing.T) {
	ctx := context.Background()

	t.Run("when the answer is confident, returns the match and writes neither the session's direction nor what it read", func(t *testing.T) {
		f := newAutoClassifyFixture(t, answerFor(choice(1, 1, "high")))

		classification, err := f.service.ProposeForUnassigned(ctx)

		require.NoError(t, err)
		require.Len(t, classification.Matches, 1)
		assert.True(t, classification.Matches[0].ShouldAssign())
		assert.False(t, classification.Matches[0].Assigned)
		assert.Equal(t, []string{"b1"}, f.sessionsOf(t, "billing"))
		assert.Zero(t, f.cursorRepo.saves)
	})
}
