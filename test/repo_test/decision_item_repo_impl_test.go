package repo

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newTestDecisionItemRepo(t *testing.T) (*repo_impl.DecisionItemRepoImpl, *repo_impl.GradeRepoImpl, *gorm.DB) {
	t.Helper()
	_, db := newTestMessageRepo(t)
	r := &repo_impl.DecisionItemRepoImpl{DB: db, DecisionItemDao: &dal.DecisionItemDao{}, DecisionSummaryDao: &dal.DecisionSummaryDao{}}
	return r, &repo_impl.GradeRepoImpl{DB: db, GradeDao: &dal.GradeDao{}}, db
}

func newTestDecisionItem(sessionID, messageID, status string, at int64) *model.DecisionItem {
	return &model.DecisionItem{
		SessionID: sessionID, MessageID: messageID, Needs: model.NeedsReview,
		MessageAt: time.UnixMilli(at), Status: status, MessageLink: "https://example.com/message/" + messageID,
		SessionLink: "https://example.com/thread/" + sessionID,
		Urgent:      true, UrgentMessageSentAt: time.UnixMilli(8000), UpdatedAt: time.UnixMilli(9000),
	}
}

func newTestDecisionSummary(sessionID, messageID, ask string) *model.DecisionSummary {
	message := &model.SessionMessage{Message: model.Message{SessionID: sessionID, ID: messageID}}
	return model.NewDecisionSummary(message, 2*time.Hour, model.DecisionSummaryContent{
		Title: "t", Background: "b", Stuck: "s", Ask: ask,
		Options:        []model.DecisionOption{{Key: "A", Text: "go"}, {Key: "B", Text: "stop"}},
		Recommendation: "A", RecommendationReason: "safer",
	})
}

func newTestSummarizedItem(sessionID, messageID, ask string) *model.DecisionItem {
	item := newTestDecisionItem(sessionID, messageID, model.DecisionItemPending, 1000)
	item.SetSummary(newTestDecisionSummary(sessionID, messageID, ask))
	return item
}

func decisionItemIDs(items []*model.DecisionItem) []string {
	ids := []string{}
	for _, item := range items {
		ids = append(ids, item.MessageID)
	}
	return ids
}

// TestDecisionItemRepoImplSave covers:
// - when the items are new, stores all their fields
// - when an item is saved again, replaces its status
// - when an item has a summary, stores the summary with all its fields and reads it back with the item
// - when the item is saved again with a new summary, replaces the summary
// - when two sessions use the same message id, stores both summaries
func TestDecisionItemRepoImplSave(t *testing.T) {
	ctx := context.Background()

	t.Run("when the items are new, stores all their fields", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)

		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemPending, 1000)}))

		items, err := r.ListByStatus(ctx, model.DecisionItemPending)
		require.NoError(t, err)
		require.Len(t, items, 1)
		item := items[0]
		assert.Equal(t, "s1", item.SessionID)
		assert.Equal(t, "m1", item.MessageID)
		assert.Equal(t, model.NeedsReview, item.Needs)
		assert.True(t, item.MessageAt.Equal(time.UnixMilli(1000)))
		assert.Equal(t, "https://example.com/message/m1", item.MessageLink)
		assert.Equal(t, "https://example.com/thread/s1", item.SessionLink)
		assert.True(t, item.Urgent)
		assert.True(t, item.UrgentMessageSentAt.Equal(time.UnixMilli(8000)))
		assert.True(t, item.UpdatedAt.Equal(time.UnixMilli(9000)))
	})
	t.Run("when an item is saved again, replaces its status", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemPending, 1000)}))

		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemHandled, 1000)}))

		pending, err := r.ListByStatus(ctx, model.DecisionItemPending)
		require.NoError(t, err)
		handled, err := r.ListByStatus(ctx, model.DecisionItemHandled)
		require.NoError(t, err)
		assert.Empty(t, pending)
		assert.Equal(t, []string{"m1"}, decisionItemIDs(handled))
	})
	t.Run("when an item has a summary, stores the summary with all its fields and reads it back with the item", func(t *testing.T) {
		r, _, db := newTestDecisionItemRepo(t)

		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestSummarizedItem("s1", "m1", "q")}))

		var data dal.DecisionSummary
		require.NoError(t, db.First(&data).Error)
		assert.Equal(t, (2 * time.Hour).Milliseconds(), data.AwayMs)
		assert.Equal(t, []dal.DecisionOption{{Key: "A", Text: "go"}, {Key: "B", Text: "stop"}}, data.Options)
		items, err := r.ListByStatus(ctx, model.DecisionItemPending)
		require.NoError(t, err)
		require.Len(t, items, 1)
		summary := items[0].Summary
		require.NotNil(t, summary)
		assert.Equal(t, "s1", summary.SessionID)
		assert.Equal(t, "m1", summary.MessageID)
		assert.Equal(t, 2*time.Hour, summary.Away)
		assert.Equal(t, "t", summary.Title)
		assert.Equal(t, "b", summary.Background)
		assert.Equal(t, "s", summary.Stuck)
		assert.Equal(t, "q", summary.Ask)
		assert.Equal(t, []model.DecisionOption{{Key: "A", Text: "go"}, {Key: "B", Text: "stop"}}, summary.Options)
		assert.Equal(t, "A", summary.Recommendation)
		assert.Equal(t, "safer", summary.RecommendationReason)
	})
	t.Run("when the item is saved again with a new summary, replaces the summary", func(t *testing.T) {
		r, _, db := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestSummarizedItem("s1", "m1", "old question")}))

		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestSummarizedItem("s1", "m1", "new question")}))

		var list []dal.DecisionSummary
		require.NoError(t, db.Find(&list).Error)
		require.Len(t, list, 1)
		assert.Equal(t, "new question", list[0].Ask)
	})
	t.Run("when two sessions use the same message id, stores both summaries", func(t *testing.T) {
		r, _, db := newTestDecisionItemRepo(t)

		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestSummarizedItem("s1", "m1", "q"), newTestSummarizedItem("s2", "m1", "q")}))

		var count int64
		require.NoError(t, db.Model(&dal.DecisionSummary{}).Count(&count).Error)
		assert.Equal(t, int64(2), count)
	})
}

// TestDecisionItemRepoImplSaveSummary covers:
// - when the item has no summary, stores the summary and reads it back with the item
// - when the item has a summary, replaces it
// - when the item changed after it was read, keeps the change
func TestDecisionItemRepoImplSaveSummary(t *testing.T) {
	ctx := context.Background()

	t.Run("when the item has no summary, stores the summary and reads it back with the item", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemPending, 1000)}))

		require.NoError(t, r.SaveSummary(ctx, newTestDecisionSummary("s1", "m1", "Which one?")))

		item, err := r.FindByMessageID(ctx, "m1")
		require.NoError(t, err)
		require.NotNil(t, item.Summary)
		assert.Equal(t, "Which one?", item.Summary.Ask)
	})
	t.Run("when the item has a summary, replaces it", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestSummarizedItem("s1", "m1", "old ask")}))

		require.NoError(t, r.SaveSummary(ctx, newTestDecisionSummary("s1", "m1", "new ask")))

		item, err := r.FindByMessageID(ctx, "m1")
		require.NoError(t, err)
		assert.Equal(t, "new ask", item.Summary.Ask)
	})
	t.Run("when the item changed after it was read, keeps the change", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemPending, 1000)}))
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "m1", model.DecisionItemHandled, 1000)}))

		require.NoError(t, r.SaveSummary(ctx, newTestDecisionSummary("s1", "m1", "Which one?")))

		item, err := r.FindByMessageID(ctx, "m1")
		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemHandled, item.Status)
		assert.Equal(t, "Which one?", item.Summary.Ask)
	})
}

// TestDecisionItemRepoImplListByStatus covers:
// - when items have several statuses, returns the items with the asked status, newest message first
// - when only some items have a summary, returns the others without one
func TestDecisionItemRepoImplListByStatus(t *testing.T) {
	t.Run("when items have several statuses, returns the items with the asked status, newest message first", func(t *testing.T) {
		ctx := context.Background()
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{
			newTestDecisionItem("s1", "old", model.DecisionItemPending, 1000),
			newTestDecisionItem("s1", "done", model.DecisionItemHandled, 2000),
			newTestDecisionItem("s2", "new", model.DecisionItemPending, 3000),
		}))

		items, err := r.ListByStatus(ctx, model.DecisionItemPending)

		require.NoError(t, err)
		assert.Equal(t, []string{"new", "old"}, decisionItemIDs(items))
	})
	t.Run("when only some items have a summary, returns the others without one", func(t *testing.T) {
		ctx := context.Background()
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{
			newTestSummarizedItem("s1", "m1", "q"),
			newTestDecisionItem("s1", "m2", model.DecisionItemPending, 2000),
		}))

		items, err := r.ListByStatus(ctx, model.DecisionItemPending)

		require.NoError(t, err)
		require.Equal(t, []string{"m2", "m1"}, decisionItemIDs(items))
		assert.Nil(t, items[0].Summary)
		assert.Equal(t, "q", items[1].Summary.Ask)
	})
}

// TestDecisionItemRepoImplFindByMessageID covers:
// - when the message has an item with a summary, returns the item with its summary
// - when sessions share the message id, returns the item of the oldest message
// - when the message has no item, returns ErrNotFound
func TestDecisionItemRepoImplFindByMessageID(t *testing.T) {
	ctx := context.Background()

	t.Run("when the message has an item with a summary, returns the item with its summary", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestSummarizedItem("s1", "m1", "q")}))

		item, err := r.FindByMessageID(ctx, "m1")

		require.NoError(t, err)
		assert.Equal(t, "s1", item.SessionID)
		assert.Equal(t, "q", item.Summary.Ask)
	})
	t.Run("when sessions share the message id, returns the item of the oldest message", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{
			newTestDecisionItem("s2", "m1", model.DecisionItemPending, 5000),
			newTestDecisionItem("s1", "m1", model.DecisionItemPending, 1000),
		}))

		item, err := r.FindByMessageID(ctx, "m1")

		require.NoError(t, err)
		assert.Equal(t, "s1", item.SessionID)
		assert.Nil(t, item.Summary)
	})
	t.Run("when the message has no item, returns ErrNotFound", func(t *testing.T) {
		r, _, _ := newTestDecisionItemRepo(t)

		_, err := r.FindByMessageID(ctx, "missing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDecisionItemRepoImplListGradedMessages covers:
// - when messages are graded with several needs, returns those with the query needs, oldest first, with their grade needs
// - when the grade needs differ from the needs the message declared, returns the grade needs and keeps the declared needs on the message
// - when the query asks for messages without a decision item, leaves out the ones that have one
// - when a message is stored with all its fields, returns them unchanged
func TestDecisionItemRepoImplListGradedMessages(t *testing.T) {
	ctx := context.Background()
	decisionNeeds := []string{model.NeedsDecide, model.NeedsReview, model.NeedsOperate}

	t.Run("when messages are graded with several needs, returns those with the query needs, oldest first, with their grade needs", func(t *testing.T) {
		r, grades, db := newTestDecisionItemRepo(t)
		storeMessage(t, db, "s1", "operate", model.SenderSession, 2000, "t")
		storeMessage(t, db, "s1", "decide", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "review", model.SenderSession, 2500, "t")
		storeMessage(t, db, "s1", "info", model.SenderSession, 3000, "t")
		storeMessage(t, db, "s1", "none", model.SenderSession, 4000, "t")
		require.NoError(t, grades.Save(ctx, []*model.Grade{
			newGrade("s1", "operate", "operate"), newGrade("s1", "decide", "decide"), newGrade("s1", "review", "review"), newGrade("s1", "info", "info"),
		}))

		graded, err := r.ListGradedMessages(ctx, &model.GradedMessageQuery{Needs: decisionNeeds})

		require.NoError(t, err)
		assert.Equal(t, []string{"decide", "operate", "review"}, xslices.Map(graded, func(g *model.GradedMessage) string { return g.Message.ID }))
		assert.Equal(t, []string{"decide", "operate", "review"}, xslices.Map(graded, func(g *model.GradedMessage) string { return g.Needs }))
	})
	t.Run("when the grade needs differ from the needs the message declared, returns the grade needs and keeps the declared needs on the message", func(t *testing.T) {
		r, grades, db := newTestDecisionItemRepo(t)
		require.NoError(t, db.Create(&dal.Message{
			SessionID: "s1", MessageID: "m1", Sender: model.SenderSession, SentAt: time.UnixMilli(1000).UTC(), Text: "t", MentionOpenIDs: []string{}, Needs: "info",
		}).Error)
		require.NoError(t, grades.Save(ctx, []*model.Grade{newGrade("s1", "m1", "operate")}))

		graded, err := r.ListGradedMessages(ctx, &model.GradedMessageQuery{Needs: decisionNeeds})

		require.NoError(t, err)
		require.Len(t, graded, 1)
		assert.Equal(t, "operate", graded[0].Needs)
		assert.Equal(t, "info", graded[0].Message.Needs)
	})
	t.Run("when the query asks for messages without a decision item, leaves out the ones that have one", func(t *testing.T) {
		r, grades, db := newTestDecisionItemRepo(t)
		storeMessage(t, db, "s1", "a", model.SenderSession, 1000, "t")
		storeMessage(t, db, "s1", "b", model.SenderSession, 2000, "t")
		storeMessage(t, db, "s2", "a", model.SenderSession, 3000, "t")
		require.NoError(t, grades.Save(ctx, []*model.Grade{newGrade("s1", "a", "decide"), newGrade("s1", "b", "decide"), newGrade("s2", "a", "review")}))
		require.NoError(t, r.Save(ctx, []*model.DecisionItem{newTestDecisionItem("s1", "a", model.DecisionItemPending, 1000)}))

		graded, err := r.ListGradedMessages(ctx, &model.GradedMessageQuery{Needs: decisionNeeds, WithoutDecisionItem: true})

		require.NoError(t, err)
		require.Len(t, graded, 2)
		assert.Equal(t, "s1/b", graded[0].Message.SessionID+"/"+graded[0].Message.ID)
		assert.Equal(t, "s2/a", graded[1].Message.SessionID+"/"+graded[1].Message.ID)
	})
	t.Run("when a message is stored with all its fields, returns them unchanged", func(t *testing.T) {
		r, grades, db := newTestDecisionItemRepo(t)
		require.NoError(t, db.Create(&dal.Message{
			SessionID: "s1", MessageID: "m1", Sender: model.SenderSession, SentAt: time.UnixMilli(2000).UTC(), Text: "ok",
			MentionOpenIDs: []string{"ou_user1"}, MentionBack: true, ResponseKind: "final", ContentFile: "/tmp/a.md", RaisedHand: true,
		}).Error)
		require.NoError(t, grades.Save(ctx, []*model.Grade{newGrade("s1", "m1", "decide")}))

		graded, err := r.ListGradedMessages(ctx, &model.GradedMessageQuery{Needs: decisionNeeds})

		require.NoError(t, err)
		require.Len(t, graded, 1)
		m := graded[0].Message
		assert.Equal(t, model.SenderSession, m.Sender)
		assert.True(t, m.At.Equal(time.UnixMilli(2000)))
		assert.Equal(t, "ok", m.Text)
		assert.Equal(t, []string{"ou_user1"}, m.MentionOpenIDs)
		assert.True(t, m.MentionBack)
		assert.Equal(t, "final", m.ResponseKind)
		assert.True(t, m.RaisedHand)
	})
}

// TestMessageRepoImplLatestHumanMessageTimes covers:
// - when sessions have human messages, maps each session to the time of its newest one
// - when a session message is newer than the human messages, ignores it
// - when a bot message is newer than the human messages, ignores it
func TestMessageRepoImplLatestHumanMessageTimes(t *testing.T) {
	ctx := context.Background()

	t.Run("when sessions have human messages, maps each session to the time of its newest one", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "h2", model.SenderHuman, 3000, "t")
		storeMessage(t, db, "s2", "h3", model.SenderHuman, 2000, "t")

		timeMap, err := r.LatestHumanMessageTimes(ctx)

		require.NoError(t, err)
		require.Len(t, timeMap, 2)
		assert.True(t, timeMap["s1"].Equal(time.UnixMilli(3000)))
		assert.True(t, timeMap["s2"].Equal(time.UnixMilli(2000)))
	})
	t.Run("when a session message is newer than the human messages, ignores it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "a1", model.SenderSession, 5000, "t")

		timeMap, err := r.LatestHumanMessageTimes(ctx)

		require.NoError(t, err)
		assert.True(t, timeMap["s1"].Equal(time.UnixMilli(1000)))
	})
	t.Run("when a bot message is newer than the human messages, ignores it", func(t *testing.T) {
		r, db := newTestMessageRepo(t)
		storeMessage(t, db, "s1", "h1", model.SenderHuman, 1000, "t")
		storeMessage(t, db, "s1", "b1", model.SenderBot, 5000, "t")
		storeMessage(t, db, "s2", "b2", model.SenderBot, 5000, "t")

		timeMap, err := r.LatestHumanMessageTimes(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"s1"}, slices.Collect(maps.Keys(timeMap)))
		assert.True(t, timeMap["s1"].Equal(time.UnixMilli(1000)))
	})
}
