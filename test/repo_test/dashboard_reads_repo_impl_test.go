package repo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestDecisionItemRepoImplGet covers:
// - when the item is stored, returns it with its summary and when it was reopened
// - when the session's message has no item, returns ErrNotFound
func TestDecisionItemRepoImplGet(t *testing.T) {
	ctx := context.Background()

	t.Run("when the item is stored, returns it with its summary and when it was reopened", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		item := newTestSummarizedItem("s1", "m1", "merge?")
		item.ReopenedAt = time.UnixMilli(5000)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{item}))

		got, err := r.Get(ctx, "s1", "m1")

		require.NoError(t, err)
		assert.Equal(t, "merge?", got.Summary.Ask)
		assert.True(t, got.ReopenedAt.Equal(time.UnixMilli(5000)))
	})
	t.Run("when the session's message has no item, returns ErrNotFound", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemPending, 1000)}))

		_, err := r.Get(ctx, "s2", "m1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

func saveWindowMessages(t *testing.T, r interface {
	SaveSync(context.Context, *model.TranscriptCursor, *model.Transcript) (*model.SessionSync, error)
}, sessionID string, count int) {
	t.Helper()
	transcript := &model.Transcript{Title: "title " + sessionID}
	for i := range count {
		at := time.UnixMilli(int64(1000 * (i + 1)))
		message := model.Message{SessionID: sessionID, ID: string(rune('a' + i)), At: at, Text: "text"}
		switch i % 3 {
		case 0:
			message.Sender = model.SenderHuman
			transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: message})
		case 1:
			message.Sender = model.SenderSession
			transcript.SessionMessages = append(transcript.SessionMessages, &model.SessionMessage{Message: message})
		default:
			message.Sender = model.SenderSystem
			transcript.SystemMessages = append(transcript.SystemMessages, &message)
		}
	}
	cursor := model.NewTranscriptCursor(sessionID)
	cursor.TakeTitle(transcript.Title)
	_, err := r.SaveSync(context.Background(), cursor, transcript)
	require.NoError(t, err)
}

func windowIDs(messages []*model.Message) []string {
	return xslices.Map(messages, func(message *model.Message) string { return message.ID })
}

// TestMessageRepoImplListMessageWindow covers:
// - when the window has no message to center on, returns the newest messages of every sender, oldest first
// - when the window centers on a message, returns the messages before it, it and the ones after it, oldest first
// - when the window centers on a message the session does not have, returns ErrNotFound
func TestMessageRepoImplListMessageWindow(t *testing.T) {
	ctx := context.Background()

	t.Run("when the window has no message to center on, returns the newest messages of every sender, oldest first", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		saveWindowMessages(t, r, "s1", 6)
		saveWindowMessages(t, r, "s2", 2)

		messages, err := r.ListMessageWindow(ctx, &model.MessageWindow{SessionID: "s1", Before: 4})

		require.NoError(t, err)
		assert.Equal(t, []string{"c", "d", "e", "f"}, windowIDs(messages))
		assert.Equal(t, "botmux", messages[0].Sender)
	})
	t.Run("when the window centers on a message, returns the messages before it, it and the ones after it, oldest first", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		saveWindowMessages(t, r, "s1", 7)

		messages, err := r.ListMessageWindow(ctx, &model.MessageWindow{SessionID: "s1", AroundMessageID: "d", Before: 2, After: 1})

		require.NoError(t, err)
		assert.Equal(t, []string{"b", "c", "d", "e"}, windowIDs(messages))
	})
	t.Run("when the window centers on a message the session does not have, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		saveWindowMessages(t, r, "s1", 2)

		_, err := r.ListMessageWindow(ctx, &model.MessageWindow{SessionID: "s1", AroundMessageID: "zz", Before: 2, After: 2})

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestMessageRepoImplListKnownSessions covers:
// - when sessions were read, returns each with its title, most recently read first
func TestMessageRepoImplListKnownSessions(t *testing.T) {
	t.Run("when sessions were read, returns each with its title, most recently read first", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		saveWindowMessages(t, r, "s1", 1)
		time.Sleep(10 * time.Millisecond)
		saveWindowMessages(t, r, "s2", 1)

		known, err := r.ListKnownSessions(context.Background())

		require.NoError(t, err)
		require.Len(t, known, 2)
		assert.Equal(t, "s2", known[0].ID)
		assert.Equal(t, "title s2", known[0].Title)
		assert.False(t, known[0].SyncedAt.IsZero())
	})
}
