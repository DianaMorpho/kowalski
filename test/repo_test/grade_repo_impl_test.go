package repo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newTestGradeRepo(t *testing.T) (*repo_impl.GradeRepoImpl, *gorm.DB) {
	t.Helper()
	_, db := newTestMessageRepo(t)
	return &repo_impl.GradeRepoImpl{DB: db, GradeDao: &dal.GradeDao{}}, db
}

func storeMessage(t *testing.T, db *gorm.DB, sessionID, id, sender string, at int64, text string) {
	t.Helper()
	require.NoError(t, db.Create(&dal.Message{
		SessionID: sessionID, MessageID: id, Sender: sender, SentAt: time.UnixMilli(at).UTC(), Text: text, MentionOpenIDs: []string{},
	}).Error)
}

func newGrade(sessionID, messageID, needs string) *model.Grade {
	return &model.Grade{SessionID: sessionID, MessageID: messageID, Needs: needs, Rule: "r", Reason: "because", GradedAt: time.UnixMilli(5000)}
}

// TestGradeRepoImplSave covers:
// - when the grades are new, stores them with needs, rule and reason
// - when a message already has a grade, keeps the stored grade
// - when two sessions use the same message id, stores both grades
// - when there are no grades, stores nothing
func TestGradeRepoImplSave(t *testing.T) {
	ctx := context.Background()
	readGrade := func(t *testing.T, db *gorm.DB, sessionID, messageID string) dal.Grade {
		t.Helper()
		var data dal.Grade
		require.NoError(t, db.Where("session_id = ? AND message_id = ?", sessionID, messageID).First(&data).Error)
		return data
	}

	t.Run("when the grades are new, stores them with needs, rule and reason", func(t *testing.T) {
		r, db := newTestGradeRepo(t)

		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s1", "m1", "operate")}))

		data := readGrade(t, db, "s1", "m1")
		assert.Equal(t, "operate", data.Needs)
		assert.Equal(t, "r", data.Rule)
		assert.Equal(t, "because", data.Reason)
		assert.True(t, data.GmtCreated.Equal(time.UnixMilli(5000)))
	})
	t.Run("when a message already has a grade, keeps the stored grade", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s1", "m1", "info")}))

		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s1", "m1", "operate")}))

		assert.Equal(t, "info", readGrade(t, db, "s1", "m1").Needs)
	})
	t.Run("when two sessions use the same message id, stores both grades", func(t *testing.T) {
		r, db := newTestGradeRepo(t)

		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s1", "m1", "operate"), newGrade("s2", "m1", "decide")}))

		assert.Equal(t, "operate", readGrade(t, db, "s1", "m1").Needs)
		assert.Equal(t, "decide", readGrade(t, db, "s2", "m1").Needs)
	})
	t.Run("when there are no grades, stores nothing", func(t *testing.T) {
		r, db := newTestGradeRepo(t)

		require.NoError(t, r.Save(ctx, nil))

		var count int64
		require.NoError(t, db.Model(&dal.Grade{}).Count(&count).Error)
		assert.Zero(t, count)
	})
}

// TestGradeRepoImplListUngraded covers:
// - when there are session and human messages, returns session messages only, newest first
// - when a message has a grade, leaves it out
// - when another session has a graded message with the same id, still returns this one
// - when the limit is positive, returns that many of the newest
// - when the limit is 0, returns all
// - when a message is stored with all its fields, returns them unchanged
func TestGradeRepoImplListUngraded(t *testing.T) {
	ctx := context.Background()
	ids := func(messages []*model.SessionMessage) []string {
		list := []string{}
		for _, m := range messages {
			list = append(list, m.ID)
		}
		return list
	}

	t.Run("when there are session and human messages, returns session messages only, newest first", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "h", model.SenderHuman, 2000, "t")
		storeMessage(t, db, "s1", "b", model.SenderSession, 3000, "t")

		messages, err := r.ListUngraded(ctx, 0)

		require.NoError(t, err)
		assert.Equal(t, []string{"b", "a"}, ids(messages))
	})
	t.Run("when a message has a grade, leaves it out", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "b", model.SenderSession, 2000, "t")
		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s1", "b", "info")}))

		messages, err := r.ListUngraded(ctx, 0)

		require.NoError(t, err)
		assert.Equal(t, []string{"a"}, ids(messages))
	})
	t.Run("when another session has a graded message with the same id, still returns this one", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s2", "a", model.SenderSession, 2000, "t")
		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s2", "a", "info")}))

		messages, err := r.ListUngraded(ctx, 0)

		require.NoError(t, err)
		require.Len(t, messages, 1)
		assert.Equal(t, "s1", messages[0].SessionID)
	})
	t.Run("when the limit is positive, returns that many of the newest", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		for i, id := range []string{"a", "b", "c", "d"} {
			storeMessage(t, db, "s1", id, model.SenderSession, int64(i+1)*1000, "t")
		}

		messages, err := r.ListUngraded(ctx, 2)

		require.NoError(t, err)
		assert.Equal(t, []string{"d", "c"}, ids(messages))
	})
	t.Run("when the limit is 0, returns all", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		for i, id := range []string{"a", "b", "c"} {
			storeMessage(t, db, "s1", id, model.SenderSession, int64(i+1)*1000, "t")
		}

		messages, err := r.ListUngraded(ctx, 0)

		require.NoError(t, err)
		assert.Len(t, messages, 3)
	})
	t.Run("when a message is stored with all its fields, returns them unchanged", func(t *testing.T) {
		r, db := newTestGradeRepo(t)
		require.NoError(t, db.Create(&dal.Message{
			SessionID: "s1", MessageID: "m1", Sender: model.SenderSession, SentAt: time.UnixMilli(2000).UTC(), Text: "ok",
			MentionOpenIDs: []string{"ou_user1"}, MentionBack: true, ResponseKind: "final", ContentFile: "/tmp/a.md",
		}).Error)

		messages, err := r.ListUngraded(ctx, 0)

		require.NoError(t, err)
		require.Len(t, messages, 1)
		m := messages[0]
		assert.Equal(t, "s1", m.SessionID)
		assert.Equal(t, "m1", m.ID)
		assert.Equal(t, model.SenderSession, m.Sender)
		assert.True(t, m.At.Equal(time.UnixMilli(2000)))
		assert.Equal(t, "ok", m.Text)
		assert.Equal(t, []string{"ou_user1"}, m.MentionOpenIDs)
		assert.True(t, m.MentionBack)
		assert.Equal(t, "final", m.ResponseKind)
		assert.Equal(t, "/tmp/a.md", m.ContentFile)
	})
}

// TestGradeRepoImplCountUngraded covers:
// - when there are graded, ungraded and human messages, counts the ungraded session messages
func TestGradeRepoImplCountUngraded(t *testing.T) {
	t.Run("when there are graded, ungraded and human messages, counts the ungraded session messages", func(t *testing.T) {
		ctx := context.Background()
		r, db := newTestGradeRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "b", model.SenderSession, 2000, "t")
		storeMessage(t, db, "s1", "c", model.SenderSession, 3000, "t")
		storeMessage(t, db, "s1", "h", model.SenderHuman, 4000, "t")
		require.NoError(t, r.Save(ctx, []*model.Grade{newGrade("s1", "a", "decide")}))

		count, err := r.CountUngraded(ctx)

		require.NoError(t, err)
		assert.Equal(t, 2, count)
	})
}

// TestMessageRepoImplLastHumanMessageBefore covers:
// - when the session has human messages, returns the last one before the time
// - when another session has a human message in between, ignores it
// - when a session message is in between, ignores it
// - when a bot message is in between, ignores it
// - when the time has another zone, still compares by instant
// - when no human message is before the time, returns ErrNotFound
func TestMessageRepoImplLastHumanMessageBefore(t *testing.T) {
	ctx := context.Background()

	t.Run("when the session has human messages, returns the last one before the time", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "first")
		storeMessage(t, db, "s1", "h2", model.SenderHuman, 5000, "second")
		storeMessage(t, db, "s1", "h3", model.SenderHuman, 20000, "third")

		message, err := r.LastHumanMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "h2", message.ID)
		assert.Equal(t, "second", message.Text)
	})
	t.Run("when another session has a human message in between, ignores it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "mine")
		storeMessage(t, db, "s2", "h2", model.SenderHuman, 8000, "other")

		message, err := r.LastHumanMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "h1", message.ID)
	})
	t.Run("when a session message is in between, ignores it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "human")
		storeMessage(t, db, "s1", "a1", model.SenderSession, 8000, "session")

		message, err := r.LastHumanMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "h1", message.ID)
	})
	t.Run("when a bot message is in between, ignores it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "human")
		storeMessage(t, db, "s1", "b1", model.SenderBot, 8000, "[来自 Antigravity 的 @mention]\nplease check")

		message, err := r.LastHumanMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "h1", message.ID)
	})
	t.Run("when the time has another zone, still compares by instant", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "early")
		storeMessage(t, db, "s1", "h2", model.SenderHuman, 9000, "late")

		message, err := r.LastHumanMessageBefore(ctx, "s1", time.UnixMilli(10000).In(time.FixedZone("far", 8*3600)))

		require.NoError(t, err)
		assert.Equal(t, "h2", message.ID)
	})
	t.Run("when no human message is before the time, returns ErrNotFound", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 20000, "later")

		_, err := r.LastHumanMessageBefore(ctx, "s1", time.UnixMilli(10000))

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestMessageRepoImplLastReceivedMessageBefore covers:
// - when the session last received a bot message, returns it with the bot sender
// - when the session last received a human message, returns it with the human sender
// - when session and system messages are in between, ignores them
// - when no human or bot message is before the time, returns ErrNotFound
func TestMessageRepoImplLastReceivedMessageBefore(t *testing.T) {
	ctx := context.Background()

	t.Run("when the session last received a bot message, returns it with the bot sender", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "human")
		storeMessage(t, db, "s1", "b1", model.SenderBot, 5000, "bot")

		message, err := r.LastReceivedMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "b1", message.ID)
		assert.Equal(t, model.SenderBot, message.Sender)
	})
	t.Run("when the session last received a human message, returns it with the human sender", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "b1", model.SenderBot, 1000, "bot")
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 5000, "human")

		message, err := r.LastReceivedMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "h1", message.ID)
		assert.Equal(t, model.SenderHuman, message.Sender)
	})
	t.Run("when session and system messages are in between, ignores them", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "b1", model.SenderBot, 1000, "bot")
		storeMessage(t, db, "s1", "a1", model.SenderSession, 6000, "session")
		storeMessage(t, db, "s1", "x1", dal.SystemSender, 7000, "botmux")
		storeMessage(t, db, "s2", "h1", model.SenderHuman, 8000, "other session")

		message, err := r.LastReceivedMessageBefore(ctx, "s1", time.UnixMilli(10000))

		require.NoError(t, err)
		assert.Equal(t, "b1", message.ID)
	})
	t.Run("when no human or bot message is before the time, returns ErrNotFound", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "a1", model.SenderSession, 1000, "session")
		storeMessage(t, db, "s1", "b1", model.SenderBot, 20000, "later")

		_, err := r.LastReceivedMessageBefore(ctx, "s1", time.UnixMilli(10000))

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}
