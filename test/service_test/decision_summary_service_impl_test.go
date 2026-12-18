package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const emptySummaryAnswer = `{"title":"","background":"","stuck":"","ask":"","options":[],"recommendation":"","recommendationReason":""}`

type summaryFixture struct {
	messageRepo   *fakeMessageRepo
	itemRepo      *fakeDecisionItemRepo
	directionRepo *fakeDirectionRepo
	notesStore    *fakeNotesStore
	asker         *fakeAsker
	service       *service_impl.DecisionSummaryServiceImpl
}

func newSummaryFixture(messages ...*model.Message) *summaryFixture {
	f := &summaryFixture{
		messageRepo:   newFakeMessageRepo(),
		itemRepo:      newFakeDecisionItemRepo(),
		directionRepo: &fakeDirectionRepo{},
		notesStore:    newFakeNotesStore(),
		asker:         &fakeAsker{answer: emptySummaryAnswer},
	}
	for _, m := range messages {
		if m.Sender == model.SenderHuman {
			f.messageRepo.humanMessages = append(f.messageRepo.humanMessages, &model.HumanMessage{Message: *m})
		} else {
			f.messageRepo.sessionMessages = append(f.messageRepo.sessionMessages, &model.SessionMessage{Message: *m})
		}
	}
	f.service = &service_impl.DecisionSummaryServiceImpl{
		Asker: f.asker, DecisionItemRepo: f.itemRepo, MessageRepo: f.messageRepo, DirectionRepo: f.directionRepo, NotesStore: f.notesStore,
	}
	return f
}

func (f *summaryFixture) addItem(messageID, status string) {
	message := f.messageRepo.sessionMessages[slices.IndexFunc(f.messageRepo.sessionMessages, func(m *model.SessionMessage) bool { return m.ID == messageID })]
	f.itemRepo.items[message.SessionID+"/"+messageID] = &model.DecisionItem{
		SessionID: message.SessionID, MessageID: messageID, Needs: model.NeedsDecide, MessageAt: message.At, Status: status,
	}
}

func (f *summaryFixture) summary(messageID string) *model.DecisionSummary {
	return f.itemRepo.items["sess1/"+messageID].Summary
}

func newSummaryMessage(id, sender string, at time.Duration, text string) *model.Message {
	return &model.Message{SessionID: "sess1", ID: id, Sender: sender, At: time.Unix(0, 0).Add(at), Text: text}
}

func newConversation(pairs int, gap time.Duration) []*model.Message {
	messages := []*model.Message{}
	var at time.Duration
	for i := 1; i <= pairs; i++ {
		messages = append(messages, newSummaryMessage(fmt.Sprintf("h%d", i), model.SenderHuman, at, fmt.Sprintf("human-%d", i)))
		at += time.Minute
		messages = append(messages, newSummaryMessage(fmt.Sprintf("s%d", i), model.SenderSession, at, fmt.Sprintf("session-%d", i)))
		at += time.Minute
	}
	at += gap
	return append(messages, newSummaryMessage("target", model.SenderSession, at, "decision-needed"))
}

func addDirection(t *testing.T, f *summaryFixture, name, notes string) {
	t.Helper()
	direction, err := model.NewDirection(name, "")
	require.NoError(t, err)
	direction.Assign("sess1")
	if notes != "" {
		direction.NotesFile = name
		f.notesStore.fileMap[name] = notes
	}
	require.NoError(t, f.directionRepo.Create(context.Background(), direction))
}

// TestDecisionSummaryServiceImplSummarize covers:
// - when the human was away under 30 minutes, sends the message and the human's last message only
// - when the human was away 30 minutes to 24 hours, sends the last 3 exchanges in time order
// - when the human was away over 24 hours, sends the last 10 exchanges
// - when there is no earlier human message, treats the away time as very long
// - when the human was away over 24 hours, includes the notes of the session's directions that have notes
// - when the notes have links and tags, sends their words without urls or tags
// - when the human was away under 24 hours, does not include direction notes
// - when a notes file cannot be read, returns the error
// - when an earlier message is longer than 800 characters, truncates it
// - when the message needing the decision is longer than 800 characters, sends it up to 4000
// - when the prompt grows too long, drops the oldest messages and keeps the one needing the decision
// - when the session has a title, sends it
// - when the human was away under 30 minutes, clears the background of the summary
// - when the human was away 30 minutes or more, keeps the background of the summary
// - when done, stores the summary with the away time and the options
// - when the message has no decision item, returns ErrNotFound
// - when the asker fails, returns its error and stores no summary
// - when the item changes while the model writes the summary, stores the summary and keeps the change
func TestDecisionSummaryServiceImplSummarize(t *testing.T) {
	ctx := context.Background()
	newTargetFixture := func(messages ...*model.Message) *summaryFixture {
		f := newSummaryFixture(messages...)
		f.addItem("target", model.DecisionItemPending)
		return f
	}

	t.Run("when the human was away under 30 minutes, sends the message and the human's last message only", func(t *testing.T) {
		f := newTargetFixture(newConversation(5, 5*time.Minute)...)

		result, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "human-5")
		assert.Contains(t, f.asker.prompt, "decision-needed")
		assert.NotContains(t, f.asker.prompt, "session-5")
		assert.NotContains(t, f.asker.prompt, "human-4")
		assert.Equal(t, 7*time.Minute, result.Summary.Away)
		assert.Equal(t, []llm.CallScope{{SessionID: "sess1"}}, f.asker.scopes, "the call is about the message's session")
	})
	t.Run("when the human was away 30 minutes to 24 hours, sends the last 3 exchanges in time order", func(t *testing.T) {
		f := newTargetFixture(newConversation(5, 2*time.Hour)...)

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		prompt := f.asker.prompt
		assert.NotContains(t, prompt, "human-2")
		assert.NotContains(t, prompt, "session-2")
		for _, text := range []string{"session-3", "human-4", "session-4", "human-5", "session-5", "decision-needed"} {
			assert.Contains(t, prompt, text)
		}
		assert.Less(t, strings.Index(prompt, "session-3"), strings.Index(prompt, "human-4"))
		assert.Less(t, strings.Index(prompt, "session-5"), strings.Index(prompt, "decision-needed"))
	})
	t.Run("when the human was away over 24 hours, sends the last 10 exchanges", func(t *testing.T) {
		f := newTargetFixture(newConversation(12, 48*time.Hour)...)

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		prompt := f.asker.prompt
		assert.NotContains(t, prompt, "human-3\n")
		assert.NotContains(t, prompt, "session-2\n")
		assert.Contains(t, prompt, "session-3\n")
		assert.Contains(t, prompt, "human-4\n")
		assert.Contains(t, prompt, "decision-needed")
	})
	t.Run("when there is no earlier human message, treats the away time as very long", func(t *testing.T) {
		f := newTargetFixture(newSummaryMessage("target", model.SenderSession, time.Hour, "decision-needed"))

		result, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Equal(t, model.LongestAway, result.Summary.Away)
	})
	t.Run("when the human was away over 24 hours, includes the notes of the session's directions that have notes", func(t *testing.T) {
		f := newTargetFixture(newConversation(2, 48*time.Hour)...)
		addDirection(t, f, "alpha", "alpha notes")
		addDirection(t, f, "beta", "")

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "### alpha\nalpha notes")
		assert.NotContains(t, f.asker.prompt, "### beta")
	})
	t.Run("when the notes have links and tags, sends their words without urls or tags", func(t *testing.T) {
		f := newTargetFixture(newConversation(2, 48*time.Hour)...)
		addDirection(t, f, "alpha", "# proj\n状态 <span>重要</span> 见[原消息](https://chat.example.com/x?a=1) 和 https://example.com/y")

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "### alpha\n# proj\n状态 重要 见原消息 和 ")
		assert.NotContains(t, f.asker.prompt, "https://")
		assert.NotContains(t, f.asker.prompt, "<span>")
	})
	t.Run("when the human was away under 24 hours, does not include direction notes", func(t *testing.T) {
		f := newTargetFixture(newConversation(2, 2*time.Hour)...)
		addDirection(t, f, "alpha", "alpha notes")

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.NotContains(t, f.asker.prompt, "alpha notes")
	})
	t.Run("when a notes file cannot be read, returns the error", func(t *testing.T) {
		errRead := errors.New("no permission")
		f := newTargetFixture(newConversation(2, 48*time.Hour)...)
		addDirection(t, f, "alpha", "alpha notes")
		f.notesStore.readErr = errRead

		_, err := f.service.Summarize(ctx, "target")

		assert.ErrorIs(t, err, errRead)
	})
	t.Run("when an earlier message is longer than 800 characters, truncates it", func(t *testing.T) {
		f := newTargetFixture(
			newSummaryMessage("h1", model.SenderHuman, 0, strings.Repeat("字", 900)),
			newSummaryMessage("target", model.SenderSession, time.Minute, "decide"))

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, strings.Repeat("字", 800)+"...")
		assert.NotContains(t, f.asker.prompt, strings.Repeat("字", 801))
	})
	t.Run("when the message needing the decision is longer than 800 characters, sends it up to 4000", func(t *testing.T) {
		f := newTargetFixture(
			newSummaryMessage("h1", model.SenderHuman, 0, "go"),
			newSummaryMessage("target", model.SenderSession, time.Minute, strings.Repeat("字", 4100)))

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, strings.Repeat("字", 4000)+"...")
		assert.NotContains(t, f.asker.prompt, strings.Repeat("字", 4001))
	})
	t.Run("when the prompt grows too long, drops the oldest messages and keeps the one needing the decision", func(t *testing.T) {
		messages := []*model.Message{}
		var at time.Duration
		for i := 1; i <= 10; i++ {
			messages = append(messages, newSummaryMessage(fmt.Sprintf("h%d", i), model.SenderHuman, at, fmt.Sprintf("human-%d ", i)+strings.Repeat("x", 790)))
			at += time.Minute
			messages = append(messages, newSummaryMessage(fmt.Sprintf("s%d", i), model.SenderSession, at, fmt.Sprintf("session-%d ", i)+strings.Repeat("y", 790)))
			at += time.Minute
		}
		messages = append(messages, newSummaryMessage("target", model.SenderSession, at+48*time.Hour, "decision-needed"))
		f := newTargetFixture(messages...)
		addDirection(t, f, "alpha", strings.Repeat("d", 5000))

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.LessOrEqual(t, len([]rune(f.asker.prompt)), 16000)
		assert.Contains(t, f.asker.prompt, "decision-needed")
		assert.NotContains(t, f.asker.prompt, "session-1 ")
		assert.Contains(t, f.asker.prompt, "session-10 ")
	})
	t.Run("when the session has a title, sends it", func(t *testing.T) {
		f := newTargetFixture(newConversation(1, time.Hour)...)
		f.messageRepo.cursors["sess1"] = &model.TranscriptCursor{SessionID: "sess1", Title: "fix login"}

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "## Session title\nfix login")
	})
	t.Run("when the human was away under 30 minutes, clears the background of the summary", func(t *testing.T) {
		f := newTargetFixture(newConversation(1, time.Minute)...)
		f.asker.answer = `{"title":"t","background":"some background","stuck":"","ask":"q","options":[],"recommendation":"","recommendationReason":""}`

		result, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Empty(t, result.Summary.Background)
		assert.Equal(t, "q", result.Summary.Ask)
	})
	t.Run("when the human was away 30 minutes or more, keeps the background of the summary", func(t *testing.T) {
		f := newTargetFixture(newConversation(1, time.Hour)...)
		f.asker.answer = `{"title":"t","background":"some background","stuck":"","ask":"q","options":[],"recommendation":"","recommendationReason":""}`

		result, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.Equal(t, "some background", result.Summary.Background)
	})
	t.Run("when done, stores the summary with the away time and the options", func(t *testing.T) {
		f := newTargetFixture(newConversation(1, time.Hour)...)
		f.asker.answer = `{"title":"t","background":"","stuck":"s","ask":"q","options":[{"key":"A","text":"go"}],"recommendation":"A","recommendationReason":"safer"}`

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		summary := f.summary("target")
		require.NotNil(t, summary)
		assert.Equal(t, 62*time.Minute, summary.Away)
		assert.Equal(t, "q", summary.Ask)
		assert.Equal(t, "s", summary.Stuck)
		assert.Equal(t, []model.DecisionOption{{Key: "A", Text: "go"}}, summary.Options)
		assert.Equal(t, "A", summary.Recommendation)
		assert.Equal(t, "safer", summary.RecommendationReason)
	})
	t.Run("when the message has no decision item, returns ErrNotFound", func(t *testing.T) {
		f := newSummaryFixture()

		_, err := f.service.Summarize(ctx, "missing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when the asker fails, returns its error and stores no summary", func(t *testing.T) {
		errAsk := errors.New("ask failed")
		f := newTargetFixture(newConversation(1, time.Hour)...)
		f.asker.err = errAsk

		_, err := f.service.Summarize(ctx, "target")

		assert.ErrorIs(t, err, errAsk)
		assert.Nil(t, f.summary("target"))
	})
	t.Run("when the item changes while the model writes the summary, stores the summary and keeps the change", func(t *testing.T) {
		f := newTargetFixture(newConversation(1, time.Hour)...)
		answer := f.asker.answer
		f.asker.reply = func(prompt string) string {
			f.itemRepo.items["sess1/target"].Status = model.DecisionItemHandled
			return answer
		}

		_, err := f.service.Summarize(ctx, "target")

		require.NoError(t, err)
		assert.NotNil(t, f.summary("target"))
		assert.Equal(t, model.DecisionItemHandled, f.itemRepo.items["sess1/target"].Status)
	})
}

// TestDecisionSummaryServiceImplSummarizeNeeded covers:
// - when pending items have no summary, summarizes them newest first up to the limit
// - when an item is handled or closed, skips it
// - when an item already has a summary, skips it
// - when a summary cannot be stored, returns the error
func TestDecisionSummaryServiceImplSummarizeNeeded(t *testing.T) {
	ctx := context.Background()
	newNeededFixture := func() *summaryFixture {
		f := newSummaryFixture(
			newSummaryMessage("h1", model.SenderHuman, 0, "hi"),
			newSummaryMessage("old", model.SenderSession, time.Minute, "old"),
			newSummaryMessage("mid", model.SenderSession, 2*time.Minute, "mid"),
			newSummaryMessage("new", model.SenderSession, 3*time.Minute, "new"),
			newSummaryMessage("handled", model.SenderSession, 4*time.Minute, "handled"),
			newSummaryMessage("closed", model.SenderSession, 5*time.Minute, "closed"))
		for _, id := range []string{"old", "mid", "new"} {
			f.addItem(id, model.DecisionItemPending)
		}
		f.addItem("handled", model.DecisionItemHandled)
		f.addItem("closed", model.DecisionItemClosed)
		return f
	}
	ids := func(results []*model.DecisionSummaryResult) []string {
		list := []string{}
		for _, result := range results {
			list = append(list, result.Summary.MessageID)
		}
		return list
	}

	t.Run("when pending items have no summary, summarizes them newest first up to the limit", func(t *testing.T) {
		f := newNeededFixture()

		results, err := f.service.SummarizeNeeded(ctx, 2)

		require.NoError(t, err)
		assert.Equal(t, []string{"new", "mid"}, ids(results))
		assert.NotNil(t, f.summary("new"))
		assert.Nil(t, f.summary("old"))
	})
	t.Run("when an item is handled or closed, skips it", func(t *testing.T) {
		f := newNeededFixture()

		results, err := f.service.SummarizeNeeded(ctx, 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"new", "mid", "old"}, ids(results))
	})
	t.Run("when an item already has a summary, skips it", func(t *testing.T) {
		f := newNeededFixture()
		_, err := f.service.SummarizeNeeded(ctx, 1)
		require.NoError(t, err)
		callsBefore := len(f.asker.prompts)

		results, err := f.service.SummarizeNeeded(ctx, 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"mid", "old"}, ids(results))
		assert.Equal(t, 2, len(f.asker.prompts)-callsBefore)
	})
	t.Run("when a summary cannot be stored, returns the error", func(t *testing.T) {
		f := newNeededFixture()
		f.itemRepo.saveErr = errors.New("disk full")

		results, err := f.service.SummarizeNeeded(ctx, 10)

		assert.Error(t, err)
		assert.Empty(t, results)
	})
}
