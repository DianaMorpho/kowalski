package repo

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newTestMessageRepo(t *testing.T) (*repo_impl.MessageRepoImpl, *gorm.DB) {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.MessageRepoImpl{DB: db, MessageDao: &dal.MessageDao{}}, db
}

func newTranscript(sessionID string, humanIDs []string, sessionMessageIDs ...string) *model.Transcript {
	transcript := &model.Transcript{HumanMessages: []*model.HumanMessage{}, SessionMessages: []*model.SessionMessage{}}
	for _, id := range humanIDs {
		transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{
			Message:      model.Message{SessionID: sessionID, ID: id, Sender: model.SenderHuman, At: time.UnixMilli(1000), Text: "hi " + id, ExternalMessageID: "om_" + id},
			SenderOpenID: "ou_user1",
		})
	}
	for _, id := range sessionMessageIDs {
		transcript.SessionMessages = append(transcript.SessionMessages, &model.SessionMessage{
			Message:        model.Message{SessionID: sessionID, ID: id, Sender: model.SenderSession, At: time.UnixMilli(2000), Text: "ok " + id},
			MentionOpenIDs: []string{"ou_user1"}, MentionBack: true, ResponseKind: "final", ContentFile: "/tmp/a.md", Needs: "review", RaisedHand: true,
		})
	}
	return transcript
}

func countMessages(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&dal.Message{}).Count(&count).Error)
	return count
}

// TestMessageRepoImplSaveSync covers:
// - when the messages are new, stores them with the cursor and counts human and session messages
// - when a message is stored with all its fields, reads them back unchanged
// - when the same messages are saved again, counts 0 and keeps one copy
// - when some messages were stored before, counts only the new ones
// - when two sessions use the same message id, stores both
// - when there are no messages, still stores the cursor
// - when storing the messages fails, keeps the old cursor
// - when the cursor already exists, replaces its offsets and title
// - when the transcript has the external message id of a new session message, stores it on the message
// - when the external message id of a message comes in a later sync, stores it on the stored message
// - when the transcript has system messages, stores them with the botmux sender older databases use and counts them
// - when the transcript has bot messages, stores them with the bot sender, its open_id and external message id, and counts them
// - when the same bot messages are saved again, counts 0 and keeps one copy
// - when message times are in other time zones, stores them in UTC so they keep their order by time
func TestMessageRepoImplSaveSync(t *testing.T) {
	ctx := context.Background()

	t.Run("when the messages are new, stores them with the cursor and counts human and session messages", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		cursor := &model.TranscriptCursor{SessionID: "s1", Offset: 50, Title: "T1", UpdatedAt: time.Now()}

		sync, err := r.SaveSync(ctx, cursor, newTranscript("s1", []string{"u1", "u2"}, "t1:0"))

		require.NoError(t, err)
		assert.Equal(t, &model.SessionSync{SessionID: "s1", NewHuman: 2, NewSession: 1}, sync)
		assert.Equal(t, int64(3), countMessages(t, db))
		got, err := r.GetCursor(ctx, "s1")
		require.NoError(t, err)
		assert.Equal(t, int64(50), got.Offset)
		assert.Equal(t, "T1", got.Title)
	})
	t.Run("when a message is stored with all its fields, reads them back unchanged", func(t *testing.T) {
		r, db := newTestMessageRepo(t)

		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), newTranscript("s1", []string{"u1"}, "t1:0"))

		require.NoError(t, err)
		var human, session dal.Message
		require.NoError(t, db.Where("sender = ?", "human").Take(&human).Error)
		require.NoError(t, db.Where("sender = ?", "session").Take(&session).Error)
		assert.Equal(t, "s1", human.SessionID)
		assert.Equal(t, "u1", human.MessageID)
		assert.Equal(t, "ou_user1", human.SenderOpenID)
		assert.Equal(t, "hi u1", human.Text)
		assert.Equal(t, "om_u1", human.ExternalMessageID)
		assert.True(t, time.UnixMilli(1000).Equal(human.SentAt))
		assert.Equal(t, "s1", session.SessionID)
		assert.Equal(t, []string{"ou_user1"}, session.MentionOpenIDs)
		assert.True(t, session.MentionBack)
		assert.Equal(t, "final", session.ResponseKind)
		assert.Equal(t, "/tmp/a.md", session.ContentFile)
		assert.Equal(t, "review", session.Needs)
		assert.True(t, session.RaisedHand)
	})
	t.Run("when the same messages are saved again, counts 0 and keeps one copy", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		transcript := newTranscript("s1", []string{"u1"}, "t1:0")
		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)
		require.NoError(t, err)

		sync, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)

		require.NoError(t, err)
		assert.Zero(t, sync.Total())
		assert.Equal(t, int64(2), countMessages(t, db))
	})
	t.Run("when some messages were stored before, counts only the new ones", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), newTranscript("s1", []string{"u1"}))
		require.NoError(t, err)

		sync, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), newTranscript("s1", []string{"u1", "u2"}, "t1:0"))

		require.NoError(t, err)
		assert.Equal(t, 1, sync.NewHuman)
		assert.Equal(t, 1, sync.NewSession)
		assert.Equal(t, int64(3), countMessages(t, db))
	})
	t.Run("when two sessions use the same message id, stores both", func(t *testing.T) {
		r, db := newTestMessageRepo(t)

		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), newTranscript("s1", []string{"u1"}))
		require.NoError(t, err)
		sync, err := r.SaveSync(ctx, model.NewTranscriptCursor("s2"), newTranscript("s2", []string{"u1"}))

		require.NoError(t, err)
		assert.Equal(t, 1, sync.NewHuman)
		assert.Equal(t, int64(2), countMessages(t, db))
	})
	t.Run("when there are no messages, still stores the cursor", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)

		sync, err := r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1", Offset: 7}, newTranscript("s1", nil))

		require.NoError(t, err)
		assert.Zero(t, sync.Total())
		got, err := r.GetCursor(ctx, "s1")
		require.NoError(t, err)
		assert.Equal(t, int64(7), got.Offset)
	})
	t.Run("when storing the messages fails, keeps the old cursor", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		_, err := r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1", Offset: 7}, newTranscript("s1", nil))
		require.NoError(t, err)
		require.NoError(t, db.Migrator().DropTable(&dal.Message{}))

		_, err = r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1", Offset: 99}, newTranscript("s1", []string{"u1"}))

		require.Error(t, err)
		got, err := r.GetCursor(ctx, "s1")
		require.NoError(t, err)
		assert.Equal(t, int64(7), got.Offset)
	})
	t.Run("when the cursor already exists, replaces its offsets and title", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		_, err := r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1", Offset: 7, InboxOffset: 3, Title: "old"}, newTranscript("s1", nil))
		require.NoError(t, err)

		_, err = r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1", Offset: 9, InboxOffset: 5, Title: "new"}, newTranscript("s1", nil))

		require.NoError(t, err)
		got, err := r.GetCursor(ctx, "s1")
		require.NoError(t, err)
		assert.Equal(t, int64(9), got.Offset)
		assert.Equal(t, int64(5), got.InboxOffset)
		assert.Equal(t, "new", got.Title)
	})
	t.Run("when the transcript has the external message id of a new session message, stores it on the message", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		transcript := newTranscript("s1", nil, "t1:0")
		transcript.ExternalMessageIDMap = map[string]string{"t1:0": "om_msg1"}

		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)

		require.NoError(t, err)
		message, err := r.GetSessionMessage(ctx, "s1", "t1:0")
		require.NoError(t, err)
		assert.Equal(t, "om_msg1", message.ExternalMessageID)
	})
	t.Run("when the external message id of a message comes in a later sync, stores it on the stored message", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), newTranscript("s1", nil, "t1:0", "t1:1"))
		require.NoError(t, err)
		later := newTranscript("s1", nil)
		later.ExternalMessageIDMap = map[string]string{"t1:1": "om_msg2"}

		_, err = r.SaveSync(ctx, model.NewTranscriptCursor("s1"), later)

		require.NoError(t, err)
		first, err := r.GetSessionMessage(ctx, "s1", "t1:0")
		require.NoError(t, err)
		second, err := r.GetSessionMessage(ctx, "s1", "t1:1")
		require.NoError(t, err)
		assert.Empty(t, first.ExternalMessageID)
		assert.Equal(t, "om_msg2", second.ExternalMessageID)
	})
	t.Run("when the transcript has system messages, stores them with the botmux sender older databases use and counts them", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		transcript := newTranscript("s1", []string{"u1"})
		transcript.SystemMessages = []*model.Message{{SessionID: "s1", ID: "b1", Sender: model.SenderSystem, At: time.UnixMilli(1500), Text: "daily report"}}

		sync, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)

		require.NoError(t, err)
		assert.Equal(t, &model.SessionSync{SessionID: "s1", NewHuman: 1, NewSystem: 1}, sync)
		var systemMessage dal.Message
		require.NoError(t, db.Where("message_id = ?", "b1").Take(&systemMessage).Error)
		assert.Equal(t, "botmux", systemMessage.Sender)
		assert.Equal(t, "daily report", systemMessage.Text)
	})
	t.Run("when the transcript has bot messages, stores them with the bot sender, its open_id and external message id, and counts them", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		transcript := newTranscript("s1", []string{"u1"})
		transcript.BotMessages = []*model.BotMessage{{
			Message:      model.Message{SessionID: "s1", ID: "bot1", Sender: model.SenderBot, At: time.UnixMilli(1500), Text: "build passed", ExternalMessageID: "om_bot1"},
			SenderOpenID: "ou_bot1",
		}}

		sync, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)

		require.NoError(t, err)
		assert.Equal(t, &model.SessionSync{SessionID: "s1", NewHuman: 1, NewBot: 1}, sync)
		var botMessage dal.Message
		require.NoError(t, db.Where("message_id = ?", "bot1").Take(&botMessage).Error)
		assert.Equal(t, model.SenderBot, botMessage.Sender)
		assert.Equal(t, "ou_bot1", botMessage.SenderOpenID)
		assert.Equal(t, "build passed", botMessage.Text)
		assert.Equal(t, "om_bot1", botMessage.ExternalMessageID)
		assert.True(t, time.UnixMilli(1500).Equal(botMessage.SentAt))
	})
	t.Run("when the same bot messages are saved again, counts 0 and keeps one copy", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		transcript := newTranscript("s1", nil)
		transcript.BotMessages = []*model.BotMessage{{Message: model.Message{SessionID: "s1", ID: "bot1", Sender: model.SenderBot, At: time.UnixMilli(1500), Text: "build passed"}}}
		_, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)
		require.NoError(t, err)

		sync, err := r.SaveSync(ctx, model.NewTranscriptCursor("s1"), transcript)

		require.NoError(t, err)
		assert.Zero(t, sync.NewBot)
		assert.Equal(t, int64(1), countMessages(t, db))
	})
	t.Run("when message times are in other time zones, stores them in UTC so they keep their order by time", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		utcPlus8 := time.FixedZone("UTC+8", 8*60*60)
		transcript := &model.Transcript{
			HumanMessages:   []*model.HumanMessage{{Message: model.Message{SessionID: "s1", ID: "early", At: time.Date(2026, 11, 30, 18, 0, 0, 0, utcPlus8)}}},
			SessionMessages: []*model.SessionMessage{{Message: model.Message{SessionID: "s1", ID: "late", At: time.Date(2026, 11, 30, 10, 0, 1, 0, time.UTC)}}},
			SystemMessages:  []*model.Message{{SessionID: "s1", ID: "botmux", At: time.Date(2026, 11, 30, 18, 0, 2, 0, utcPlus8)}},
		}
		_, err := r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1"}, transcript)
		require.NoError(t, err)

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, Limit: 60})

		require.NoError(t, err)
		require.Len(t, messages, 2)
		assert.Equal(t, []string{"early", "late"}, []string{messages[0].ID, messages[1].ID})
		assert.True(t, messages[0].At.Equal(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)))
	})
}

// TestMessageRepoImplGetCursor covers:
// - when the session has no cursor, returns ErrNotFound
// - when the session has a cursor, returns its session id, offset, title, final mark and update time
func TestMessageRepoImplGetCursor(t *testing.T) {
	ctx := context.Background()

	t.Run("when the session has no cursor, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)

		_, err := r.GetCursor(ctx, "s1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when the session has a cursor, returns its session id, offset, title, final mark and update time", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)
		updatedAt := time.UnixMilli(5000)
		_, err := r.SaveSync(ctx, &model.TranscriptCursor{SessionID: "s1", Offset: 12, Title: "T1", FinalSynced: true, UpdatedAt: updatedAt}, newTranscript("s1", nil))
		require.NoError(t, err)

		got, err := r.GetCursor(ctx, "s1")

		require.NoError(t, err)
		assert.Equal(t, "s1", got.SessionID)
		assert.Equal(t, int64(12), got.Offset)
		assert.Equal(t, "T1", got.Title)
		assert.True(t, got.FinalSynced)
		assert.True(t, updatedAt.Equal(got.UpdatedAt))
	})
}

// TestMessageRepoImplGetSessionMessage covers:
// - when the message exists, returns it
// - when another session has a message with the same id, returns the one of the asked session
// - when the message does not exist, returns ErrNotFound
// - when only a human message has the id, returns ErrNotFound
func TestMessageRepoImplGetSessionMessage(t *testing.T) {
	ctx := context.Background()

	t.Run("when the message exists, returns it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "m1", model.SenderSession, 1000, "hello")

		message, err := r.GetSessionMessage(ctx, "s1", "m1")

		require.NoError(t, err)
		assert.Equal(t, "s1", message.SessionID)
		assert.Equal(t, model.SenderSession, message.Sender)
		assert.Equal(t, "hello", message.Text)
	})
	t.Run("when another session has a message with the same id, returns the one of the asked session", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "m1", model.SenderSession, 1000, "earlier")
		storeMessage(t, db, "s2", "m1", model.SenderSession, 5000, "later")

		message, err := r.GetSessionMessage(ctx, "s2", "m1")

		require.NoError(t, err)
		assert.Equal(t, "later", message.Text)
	})
	t.Run("when the message does not exist, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)

		_, err := r.GetSessionMessage(ctx, "s1", "missing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when only a human message has the id, returns ErrNotFound", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "m1", model.SenderHuman, 1000, "hello")

		_, err := r.GetSessionMessage(ctx, "s1", "m1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestMessageRepoImplListMessagesUpTo covers:
// - when the session has many messages, returns the newest ones up to and including the message, oldest first
// - when messages come after the message, leaves them out
// - when another session has messages in between, leaves them out
// - when the limit is larger than the history, returns all of it
// - when messages share the sent time, ends with the message
func TestMessageRepoImplListMessagesUpTo(t *testing.T) {
	ctx := context.Background()
	ids := func(messages []*model.Message) []string {
		list := []string{}
		for _, m := range messages {
			list = append(list, m.ID)
		}
		return list
	}
	target := func(r *repo_impl.MessageRepoImpl, id string) *model.SessionMessage {
		message, err := r.GetSessionMessage(ctx, "s1", id)
		require.NoError(t, err)
		return message
	}

	t.Run("when the session has many messages, returns the newest ones up to and including the message, oldest first", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		for i, id := range []string{"a", "b", "c", "d", "e"} {
			storeMessage(t, db, "s1", id, model.SenderSession, int64(i+1)*1000, "t")
		}

		messages, err := r.ListMessagesUpTo(ctx, target(r, "e"), 3)

		require.NoError(t, err)
		assert.Equal(t, []string{"c", "d", "e"}, ids(messages))
	})
	t.Run("when messages come after the message, leaves them out", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		for i, id := range []string{"a", "b", "c"} {
			storeMessage(t, db, "s1", id, model.SenderSession, int64(i+1)*1000, "t")
		}

		messages, err := r.ListMessagesUpTo(ctx, target(r, "b"), 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, ids(messages))
	})
	t.Run("when another session has messages in between, leaves them out", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s2", "x", model.SenderHuman, 1500, "t")
		storeMessage(t, db, "s1", "b", model.SenderSession, 2000, "t")

		messages, err := r.ListMessagesUpTo(ctx, target(r, "b"), 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, ids(messages))
	})
	t.Run("when the limit is larger than the history, returns all of it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderSession, 1000, "t")

		messages, err := r.ListMessagesUpTo(ctx, target(r, "a"), 20)

		require.NoError(t, err)
		assert.Equal(t, []string{"a"}, ids(messages))
	})
	t.Run("when messages share the sent time, ends with the message", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "b", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "c", model.SenderSession, 1000, "t")

		messages, err := r.ListMessagesUpTo(ctx, target(r, "b"), 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, ids(messages))
	})
}

// TestMessageRepoImplListNotesMessages covers:
// - when messages differ in sender, returns human, bot and session messages of any grade and leaves system messages out
// - when a session is not in the list, leaves its messages out
// - when a message is not after the position, leaves it out
// - when messages share the send time of the position, returns the ones after it by session id and message id
// - when the position has only a time, returns the messages sent at that time too
// - when there are more messages than the limit, returns the oldest ones first
// - when the position is zero, returns messages from the start
// - when the session list is empty, returns an empty list
// - when a message has a external message id, returns it
func TestMessageRepoImplListNotesMessages(t *testing.T) {
	ctx := context.Background()
	newRepos := func(t *testing.T) (*repo_impl.MessageRepoImpl, *repo_impl.GradeRepoImpl, *gorm.DB) {
		t.Helper()
		r, db := newTestMessageRepo(t)
		return r, &repo_impl.GradeRepoImpl{DB: db, GradeDao: &dal.GradeDao{}}, db
	}
	ids := func(messages []*model.Message) []string {
		list := []string{}
		for _, m := range messages {
			list = append(list, m.ID)
		}
		return list
	}

	t.Run("when messages differ in sender, returns human, bot and session messages of any grade and leaves system messages out", func(t *testing.T) {
		r, grades, db := newRepos(t)
		storeMessage(t, db, "s1", "progress", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "needs-you", model.SenderSession, 2000, "t")
		storeMessage(t, db, "s1", "ungraded", model.SenderSession, 3000, "t")
		storeMessage(t, db, "s2", "decision", model.SenderHuman, 4000, "t")
		storeMessage(t, db, "s2", "schedule", dal.SystemSender, 5000, "t")
		storeMessage(t, db, "s2", "build", model.SenderBot, 6000, "t")
		require.NoError(t, grades.Save(ctx, []*model.Grade{newGrade("s1", "progress", "info"), newGrade("s1", "needs-you", "operate")}))

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1", "s2"}, Limit: 60})

		require.NoError(t, err)
		assert.Equal(t, []string{"progress", "needs-you", "ungraded", "decision", "build"}, ids(messages))
		assert.Equal(t, model.SenderBot, messages[4].Sender)
	})
	t.Run("when a session is not in the list, leaves its messages out", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s9", "other", model.SenderHuman, 1000, "t")

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, Limit: 60})

		require.NoError(t, err)
		assert.Empty(t, messages)
	})
	t.Run("when a message is not after the position, leaves it out", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s1", "old", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "new", model.SenderHuman, 1001, "t")
		after := model.MessagePosition{At: time.UnixMilli(1000), SessionID: "s1", MessageID: "old"}

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, After: after, Limit: 60})

		require.NoError(t, err)
		assert.Equal(t, []string{"new"}, ids(messages))
	})
	t.Run("when messages share the send time of the position, returns the ones after it by session id and message id", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s2", "a", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "c", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "b", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "a", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "later", model.SenderHuman, 1001, "t")
		after := model.MessagePosition{At: time.UnixMilli(1000), SessionID: "s1", MessageID: "a"}

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1", "s2"}, After: after, Limit: 60})

		require.NoError(t, err)
		assert.Equal(t, []string{"b", "c", "a", "later"}, ids(messages))
		assert.Equal(t, []string{"s1", "s1", "s2", "s1"}, []string{messages[0].SessionID, messages[1].SessionID, messages[2].SessionID, messages[3].SessionID})
	})
	t.Run("when the position has only a time, returns the messages sent at that time too", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s1", "older", model.SenderHuman, 999, "t")
		storeMessage(t, db, "s1", "same", model.SenderHuman, 1000, "t")

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, After: model.MessagePosition{At: time.UnixMilli(1000)}, Limit: 60})

		require.NoError(t, err)
		assert.Equal(t, []string{"same"}, ids(messages))
	})
	t.Run("when there are more messages than the limit, returns the oldest ones first", func(t *testing.T) {
		r, _, db := newRepos(t)
		for i, id := range []string{"a", "b", "c", "d", "e"} {
			storeMessage(t, db, "s1", id, model.SenderHuman, int64(i+1)*1000, "t")
		}

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, Limit: 3})

		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b", "c"}, ids(messages))
	})
	t.Run("when the position is zero, returns messages from the start", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s1", "first", model.SenderHuman, 1, "t")

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, Limit: 60})

		require.NoError(t, err)
		assert.Equal(t, []string{"first"}, ids(messages))
	})
	t.Run("when the session list is empty, returns an empty list", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s1", "a", model.SenderHuman, 1000, "t")

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: nil, Limit: 60})

		require.NoError(t, err)
		assert.NotNil(t, messages)
		assert.Empty(t, messages)
	})
	t.Run("when a message has a external message id, returns it", func(t *testing.T) {
		r, _, db := newRepos(t)
		storeMessage(t, db, "s1", "m1", model.SenderHuman, 1000, "t")
		require.NoError(t, db.Model(&dal.Message{}).Where("message_id = ?", "m1").Update("external_message_id", "om_m1").Error)

		messages, err := r.ListNotesMessages(ctx, &model.NotesMessageQuery{SessionIDs: []string{"s1"}, Limit: 60})

		require.NoError(t, err)
		require.Len(t, messages, 1)
		assert.Equal(t, "om_m1", messages[0].ExternalMessageID)
	})
}

// TestMessageRepoImplListNewestMessages covers:
// - when the session has more messages than the limit, returns the newest ones, oldest first
// - when messages differ in sender, returns human, bot and session messages and leaves system messages out
// - when other sessions have messages, leaves them out
// - when the session has no messages, returns an empty list
func TestMessageRepoImplListNewestMessages(t *testing.T) {
	ctx := context.Background()
	ids := func(messages []*model.Message) []string {
		list := []string{}
		for _, m := range messages {
			list = append(list, m.ID)
		}
		return list
	}

	t.Run("when the session has more messages than the limit, returns the newest ones, oldest first", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "m1", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "m3", model.SenderSession, 3000, "t")
		storeMessage(t, db, "s1", "m2", model.SenderHuman, 2000, "t")

		messages, err := r.ListNewestMessages(ctx, "s1", 2)

		require.NoError(t, err)
		assert.Equal(t, []string{"m2", "m3"}, ids(messages))
		assert.True(t, messages[1].At.Equal(time.UnixMilli(3000)))
	})
	t.Run("when messages differ in sender, returns human, bot and session messages and leaves system messages out", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "ask", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "handover", model.SenderBot, 2000, "t")
		storeMessage(t, db, "s1", "schedule", dal.SystemSender, 3000, "t")
		storeMessage(t, db, "s1", "reply", model.SenderSession, 4000, "t")

		messages, err := r.ListNewestMessages(ctx, "s1", 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"ask", "handover", "reply"}, ids(messages))
		assert.Equal(t, []string{model.SenderHuman, model.SenderBot, model.SenderSession}, []string{messages[0].Sender, messages[1].Sender, messages[2].Sender})
	})
	t.Run("when other sessions have messages, leaves them out", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "mine", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s2", "other", model.SenderHuman, 2000, "t")

		messages, err := r.ListNewestMessages(ctx, "s1", 10)

		require.NoError(t, err)
		assert.Equal(t, []string{"mine"}, ids(messages))
	})
	t.Run("when the session has no messages, returns an empty list", func(t *testing.T) {
		r, _ := newTestMessageRepo(t)

		messages, err := r.ListNewestMessages(ctx, "s1", 10)

		require.NoError(t, err)
		assert.NotNil(t, messages)
		assert.Empty(t, messages)
	})
}

// TestMessageRepoImplLastFinalSessionMessage covers:
// - when the session sent final, unmarked and progress messages, returns the newest final or unmarked one
// - when the session sent only progress messages, or another session sent the final one, returns ErrNotFound
func TestMessageRepoImplLastFinalSessionMessage(t *testing.T) {
	ctx := context.Background()
	store := func(t *testing.T, db *gorm.DB, sessionID, id, kind string, at int64) {
		t.Helper()
		require.NoError(t, db.Create(&dal.Message{
			SessionID: sessionID, MessageID: id, Sender: model.SenderSession, SentAt: time.UnixMilli(at).UTC(), Text: id, MentionOpenIDs: []string{}, ResponseKind: kind,
		}).Error)
	}
	t.Run("when the session sent final, unmarked and progress messages, returns the newest final or unmarked one", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		store(t, db, "s1", "final", "final", 1000)
		store(t, db, "s1", "unmarked", "", 2000)
		store(t, db, "s1", "progress", "progress", 3000)
		storeMessage(t, db, "s1", "human", model.SenderHuman, 4000, "hi")

		message, err := r.LastFinalSessionMessage(ctx, "s1")

		require.NoError(t, err)
		assert.Equal(t, "unmarked", message.ID)
	})
	t.Run("when the session sent only progress messages, or another session sent the final one, returns ErrNotFound", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		store(t, db, "s1", "progress", "progress", 1000)
		store(t, db, "s2", "final", "final", 2000)

		_, err := r.LastFinalSessionMessage(ctx, "s1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestMessageRepoImplListLastFinalSessionMessages covers:
// - when the session sent more final and unmarked messages than the limit, returns the newest of them, oldest first, without progress messages or other sessions' messages
// - when the session sent no final message, returns none
func TestMessageRepoImplListLastFinalSessionMessages(t *testing.T) {
	ctx := context.Background()
	store := func(t *testing.T, db *gorm.DB, sessionID, id, kind string, at int64) {
		t.Helper()
		require.NoError(t, db.Create(&dal.Message{
			SessionID: sessionID, MessageID: id, Sender: model.SenderSession, SentAt: time.UnixMilli(at).UTC(), Text: id, MentionOpenIDs: []string{}, ResponseKind: kind,
		}).Error)
	}
	t.Run("when the session sent more final and unmarked messages than the limit, returns the newest of them, oldest first, without progress messages or other sessions' messages", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		store(t, db, "s1", "f1", "final", 1000)
		store(t, db, "s1", "u2", "", 2000)
		store(t, db, "s1", "p3", "progress", 3000)
		store(t, db, "s1", "f4", "final", 4000)
		store(t, db, "s2", "f5", "final", 5000)

		finals, err := r.ListLastFinalSessionMessages(ctx, "s1", 2)

		require.NoError(t, err)
		assert.Equal(t, []string{"u2", "f4"}, xslices.Map(finals, func(m *model.SessionMessage) string { return m.ID }))
	})
	t.Run("when the session sent no final message, returns none", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		store(t, db, "s1", "p1", "progress", 1000)

		finals, err := r.ListLastFinalSessionMessages(ctx, "s1", 4)

		require.NoError(t, err)
		assert.Empty(t, finals)
	})
}

// TestMessageRepoImplLastUserActionSessionMessage covers:
// - when the session sent messages that ask the user to act, as final or not, and ones that only inform, returns the newest that asks, with its needs and response kind
// - when the session sent only messages that inform or declare nothing, or another session asked, returns ErrNotFound
func TestMessageRepoImplLastUserActionSessionMessage(t *testing.T) {
	ctx := context.Background()
	store := func(t *testing.T, db *gorm.DB, sessionID, id, needs, kind string, at int64) {
		t.Helper()
		require.NoError(t, db.Create(&dal.Message{
			SessionID: sessionID, MessageID: id, Sender: model.SenderSession, SentAt: time.UnixMilli(at).UTC(), Text: id, MentionOpenIDs: []string{},
			ResponseKind: kind, Needs: needs,
		}).Error)
	}
	t.Run("when the session sent messages that ask the user to act, as final or not, and ones that only inform, returns the newest that asks, with its needs and response kind", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		store(t, db, "s1", "review", model.NeedsReview, "final", 1000)
		store(t, db, "s1", "decide", model.NeedsDecide, "progress", 2000)
		store(t, db, "s1", "info", model.NeedsInfo, "progress", 3000)
		store(t, db, "s1", "none", "", "final", 4000)

		message, err := r.LastUserActionSessionMessage(ctx, "s1")

		require.NoError(t, err)
		assert.Equal(t, "decide", message.ID)
		assert.Equal(t, model.NeedsDecide, message.Needs)
		assert.Equal(t, "progress", message.ResponseKind)
	})
	t.Run("when the session sent only messages that inform or declare nothing, or another session asked, returns ErrNotFound", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		store(t, db, "s1", "info", model.NeedsInfo, "progress", 1000)
		store(t, db, "s1", "none", "", "final", 2000)
		store(t, db, "s2", "decide", model.NeedsDecide, "progress", 3000)

		_, err := r.LastUserActionSessionMessage(ctx, "s1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}
