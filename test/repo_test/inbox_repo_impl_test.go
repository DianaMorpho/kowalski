package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

var pst = time.FixedZone("PST", -8*3600)

func newReceivedMessage(sessionID, id string, opensSession bool) *model.ReceivedMessage {
	return &model.ReceivedMessage{
		Message:      model.Message{SessionID: sessionID, ID: id, Sender: model.SenderHuman, At: time.UnixMilli(1796077140930).UTC(), Text: "text " + id, ExternalMessageID: id},
		SenderOpenID: "ou_user",
		SenderType:   "user",
		OpensSession: opensSession,
	}
}

func newReceivedBotMessage(sessionID, id string) *model.ReceivedMessage {
	return &model.ReceivedMessage{
		Message:      model.Message{SessionID: sessionID, ID: id, Sender: model.SenderBot, At: time.UnixMilli(1796077141000).UTC(), Text: "build passed", ExternalMessageID: id},
		SenderOpenID: "ou_bot",
		SenderType:   "bot",
	}
}

func newRecordedSend(id string) *model.SessionMessage {
	return &model.SessionMessage{
		Message:        model.Message{ID: id, Sender: model.SenderSession, At: time.Date(2026, 11, 30, 14, 45, 41, 0, pst), Text: "MR 已提 " + id, ExternalMessageID: "om_" + id},
		MentionOpenIDs: []string{"ou_user"},
		MentionBack:    true,
		ResponseKind:   "final",
		ContentFile:    "/tmp/body.md",
		Needs:          "review",
		RaisedHand:     true,
	}
}

func messageIDs(list []*model.HumanMessage) []string {
	ids := []string{}
	for _, message := range list {
		ids = append(ids, message.ID)
	}
	return ids
}

func sendIDs(list []*model.SessionMessage) []string {
	ids := []string{}
	for _, message := range list {
		ids = append(ids, message.ID)
	}
	return ids
}

func inboxFileSize(t *testing.T, dir, key string) int64 {
	t.Helper()
	info, err := os.Stat(filepath.Join(dir, key+".jsonl"))
	require.NoError(t, err)
	return info.Size()
}

// TestInboxRepoImplReadSince covers:
// - when a session's opening message and replies were added, returns the opening message first with the session's id
// - when read, returns each message a person sent as a human message with its sender open_id and its message id as the external message id
// - when a bot sent a message, returns it as a bot message with the bot's open_id
// - when a line was written before the inbox kept senders, returns it as a human message
// - when the session recorded sends, leaves them out but moves the inbox offset past them
// - when read again, returns the opening message again but only the replies added since
// - when the session has no root message id, returns only its replies
// - when another session received messages, does not return them
// - when a message time carries a local offset, returns it in UTC
func TestInboxRepoImplReadSince(t *testing.T) {
	ctx := context.Background()
	session := &model.Session{ID: "a1", RootMessageID: "om_root"}
	newRepo := func(t *testing.T) *repo_impl.InboxRepoImpl {
		repo := &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: t.TempDir()}}
		require.NoError(t, repo.AddReceived(ctx, newReceivedMessage("", "om_root", true)))
		require.NoError(t, repo.AddReceived(ctx, newReceivedMessage("a1", "om_r1", false)))
		require.NoError(t, repo.AddReceived(ctx, newReceivedMessage("b1", "om_other", false)))
		return repo
	}

	t.Run("when a session's opening message and replies were added, returns the opening message first with the session's id", func(t *testing.T) {
		repo := newRepo(t)

		transcript, err := repo.ReadSince(ctx, session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []string{"om_root", "om_r1"}, messageIDs(transcript.HumanMessages))
		assert.Equal(t, "a1", transcript.HumanMessages[0].SessionID)
	})
	t.Run("when read, returns each message a person sent as a human message with its sender open_id and its message id as the external message id", func(t *testing.T) {
		repo := newRepo(t)
		received := newReceivedMessage("a1", "om_r1", false)

		transcript, err := repo.ReadSince(ctx, session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		require.Len(t, transcript.HumanMessages, 2)
		assert.Equal(t, &model.HumanMessage{Message: received.Message, SenderOpenID: "ou_user"}, transcript.HumanMessages[1])
		assert.Empty(t, transcript.BotMessages)
	})
	t.Run("when a bot sent a message, returns it as a bot message with the bot's open_id", func(t *testing.T) {
		repo := newRepo(t)
		received := newReceivedBotMessage("a1", "om_bot1")
		require.NoError(t, repo.AddReceived(ctx, received))

		transcript, err := repo.ReadSince(ctx, session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []*model.BotMessage{{Message: received.Message, SenderOpenID: "ou_bot"}}, transcript.BotMessages)
		assert.Equal(t, []string{"om_root", "om_r1"}, messageIDs(transcript.HumanMessages))
	})
	t.Run("when a line was written before the inbox kept senders, returns it as a human message", func(t *testing.T) {
		dir := t.TempDir()
		oldLine := `{"messageId":"om_old","sessionId":"a1","senderOpenId":"ou_user","sentAt":"2026-11-29T08:00:00Z","text":"旧消息"}` + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a1.jsonl"), []byte(oldLine), 0o600))
		repo := &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: dir}}

		transcript, err := repo.ReadSince(ctx, &model.Session{ID: "a1"}, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []*model.HumanMessage{{
			Message: model.Message{
				SessionID:         "a1",
				ID:                "om_old",
				Sender:            model.SenderHuman,
				At:                time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC),
				Text:              "旧消息",
				ExternalMessageID: "om_old",
			},
			SenderOpenID: "ou_user",
		}}, transcript.HumanMessages)
	})
	t.Run("when the session recorded sends, leaves them out but moves the inbox offset past them", func(t *testing.T) {
		repo := newRepo(t)
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call1:0"), newRecordedSend("call1:1")}))
		cursor := model.NewTranscriptCursor("a1")

		transcript, err := repo.ReadSince(ctx, session, cursor)

		require.NoError(t, err)
		assert.Empty(t, transcript.SessionMessages)
		assert.Equal(t, []string{"om_root", "om_r1"}, messageIDs(transcript.HumanMessages))
		assert.Equal(t, inboxFileSize(t, repo.InboxDao.Dir, "a1"), cursor.InboxOffset)
	})
	t.Run("when read again, returns the opening message again but only the replies added since", func(t *testing.T) {
		repo := newRepo(t)
		cursor := model.NewTranscriptCursor("a1")
		_, err := repo.ReadSince(ctx, session, cursor)
		require.NoError(t, err)
		require.NoError(t, repo.AddReceived(ctx, newReceivedMessage("a1", "om_r2", false)))

		transcript, err := repo.ReadSince(ctx, session, cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"om_root", "om_r2"}, messageIDs(transcript.HumanMessages))
		assert.Equal(t, inboxFileSize(t, repo.InboxDao.Dir, "a1"), cursor.InboxOffset)
	})
	t.Run("when the session has no root message id, returns only its replies", func(t *testing.T) {
		repo := newRepo(t)

		transcript, err := repo.ReadSince(ctx, &model.Session{ID: "a1"}, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []string{"om_r1"}, messageIDs(transcript.HumanMessages))
	})
	t.Run("when another session received messages, does not return them", func(t *testing.T) {
		repo := newRepo(t)

		transcript, err := repo.ReadSince(ctx, &model.Session{ID: "c1"}, model.NewTranscriptCursor("c1"))

		require.NoError(t, err)
		assert.Empty(t, transcript.HumanMessages)
		assert.Empty(t, transcript.BotMessages)
	})
	t.Run("when a message time carries a local offset, returns it in UTC", func(t *testing.T) {
		repo := &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: t.TempDir()}}
		message := newReceivedMessage("a1", "om_r1", false)
		message.At = time.Date(2026, 11, 30, 14, 45, 41, 0, pst)
		require.NoError(t, repo.AddReceived(ctx, message))

		transcript, err := repo.ReadSince(ctx, &model.Session{ID: "a1"}, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		require.Len(t, transcript.HumanMessages, 1)
		assert.Equal(t, time.UTC, transcript.HumanMessages[0].At.Location())
		assert.True(t, transcript.HumanMessages[0].At.Equal(message.At))
	})
}

// TestInboxRepoImplListRecordedSends covers:
// - when sends were added, returns each with every field, the session's id and its time in UTC
// - when sends were added together and apart, returns them in order
// - when the session received messages too, leaves them out
// - when ReadSince already moved past the sends, still returns all of them
// - when the session recorded nothing, returns nothing
// - when an empty list of sends is added, writes nothing
func TestInboxRepoImplListRecordedSends(t *testing.T) {
	ctx := context.Background()
	session := &model.Session{ID: "a1", RootMessageID: "om_root"}
	newRepo := func(t *testing.T) *repo_impl.InboxRepoImpl {
		return &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: t.TempDir()}}
	}

	t.Run("when sends were added, returns each with every field, the session's id and its time in UTC", func(t *testing.T) {
		repo := newRepo(t)
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call1:0")}))

		sends, err := repo.ListRecordedSends(ctx, session)

		require.NoError(t, err)
		want := newRecordedSend("call1:0")
		want.SessionID = "a1"
		want.At = want.At.UTC()
		assert.Equal(t, []*model.SessionMessage{want}, sends)
		assert.Equal(t, time.UTC, sends[0].At.Location())
	})
	t.Run("when sends were added together and apart, returns them in order", func(t *testing.T) {
		repo := newRepo(t)
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call1:0"), newRecordedSend("call1:1")}))
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call2:0")}))

		sends, err := repo.ListRecordedSends(ctx, session)

		require.NoError(t, err)
		assert.Equal(t, []string{"call1:0", "call1:1", "call2:0"}, sendIDs(sends))
	})
	t.Run("when the session received messages too, leaves them out", func(t *testing.T) {
		repo := newRepo(t)
		require.NoError(t, repo.AddReceived(ctx, newReceivedMessage("a1", "om_r1", false)))
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call1:0")}))
		require.NoError(t, repo.AddReceived(ctx, newReceivedBotMessage("a1", "om_bot1")))

		sends, err := repo.ListRecordedSends(ctx, session)

		require.NoError(t, err)
		assert.Equal(t, []string{"call1:0"}, sendIDs(sends))
	})
	t.Run("when ReadSince already moved past the sends, still returns all of them", func(t *testing.T) {
		repo := newRepo(t)
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call1:0")}))
		cursor := model.NewTranscriptCursor("a1")
		_, err := repo.ReadSince(ctx, session, cursor)
		require.NoError(t, err)
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{newRecordedSend("call2:0")}))

		sends, err := repo.ListRecordedSends(ctx, session)

		require.NoError(t, err)
		assert.Equal(t, []string{"call1:0", "call2:0"}, sendIDs(sends))
	})
	t.Run("when the session recorded nothing, returns nothing", func(t *testing.T) {
		repo := newRepo(t)
		require.NoError(t, repo.AddSent(ctx, "b1", []*model.SessionMessage{newRecordedSend("call1:0")}))

		sends, err := repo.ListRecordedSends(ctx, session)

		require.NoError(t, err)
		assert.Empty(t, sends)
	})
	t.Run("when an empty list of sends is added, writes nothing", func(t *testing.T) {
		repo := newRepo(t)

		err := repo.AddSent(ctx, "a1", nil)

		require.NoError(t, err)
		entries, err := os.ReadDir(repo.InboxDao.Dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
}

// TestInboxRepoImplLastHumanMessageAt covers:
// - when the session received messages from people and bots and sent some, returns the time of the newest from a person
// - when the session received nothing, returns zero
func TestInboxRepoImplLastHumanMessageAt(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	t.Run("when the session received messages from people and bots and sent some, returns the time of the newest from a person", func(t *testing.T) {
		repo := &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: t.TempDir()}}
		require.NoError(t, repo.AddReceived(ctx, &model.ReceivedMessage{Message: model.Message{SessionID: "a1", ID: "h1", Sender: model.SenderHuman, At: at}}))
		require.NoError(t, repo.AddReceived(ctx, &model.ReceivedMessage{Message: model.Message{SessionID: "a1", ID: "b1", Sender: model.SenderBot, At: at.Add(time.Minute)}}))
		require.NoError(t, repo.AddSent(ctx, "a1", []*model.SessionMessage{{Message: model.Message{ID: "s1", At: at.Add(2 * time.Minute)}}}))

		last, err := repo.LastHumanMessageAt(ctx, "a1")

		require.NoError(t, err)
		assert.True(t, at.Equal(last), last)
	})
	t.Run("when the session received nothing, returns zero", func(t *testing.T) {
		repo := &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: t.TempDir()}}

		last, err := repo.LastHumanMessageAt(ctx, "a1")

		require.NoError(t, err)
		assert.True(t, last.IsZero())
	})
}
