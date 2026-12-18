package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func newGradedMessage(needs string) *model.GradedMessage {
	message := &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m1", Sender: model.SenderSession, At: time.Unix(100, 0)}}
	return &model.GradedMessage{Message: message, Needs: needs}
}

func newPendingItem(t *testing.T) *model.DecisionItem {
	t.Helper()
	item, err := model.NewDecisionItem(newGradedMessage(model.NeedsDecide))
	require.NoError(t, err)
	return item
}

func newSummary(content model.DecisionSummaryContent) *model.DecisionSummary {
	return &model.DecisionSummary{DecisionSummaryContent: content}
}

// TestNewDecisionItem covers:
// - when the message needs the user to decide, review, operate or track, creates a pending item with the message ids, needs and time
// - when the session raised its hand with the message, marks the item urgent
// - when the message is only info, returns ErrNoDecisionNeeded
// - when the message is only info and the session raised its hand, returns ErrNoDecisionNeeded
func TestNewDecisionItem(t *testing.T) {
	t.Run("when the message needs the user to decide, review, operate or track, creates a pending item with the message ids, needs and time", func(t *testing.T) {
		for _, needs := range []string{model.NeedsDecide, model.NeedsReview, model.NeedsOperate, model.NeedsTrack} {
			item, err := model.NewDecisionItem(newGradedMessage(needs))

			require.NoError(t, err)
			assert.Equal(t, "s1", item.SessionID)
			assert.Equal(t, "m1", item.MessageID)
			assert.Equal(t, needs, item.Needs)
			assert.True(t, item.MessageAt.Equal(time.Unix(100, 0)))
			assert.Equal(t, model.DecisionItemPending, item.Status)
			assert.False(t, item.Urgent)
			assert.False(t, item.UpdatedAt.IsZero())
		}
	})
	t.Run("when the session raised its hand with the message, marks the item urgent", func(t *testing.T) {
		graded := newGradedMessage(model.NeedsOperate)
		graded.Message.RaisedHand = true

		item, err := model.NewDecisionItem(graded)

		require.NoError(t, err)
		assert.True(t, item.Urgent)
		assert.Equal(t, model.NeedsOperate, item.Needs)
	})
	t.Run("when the message is only info, returns ErrNoDecisionNeeded", func(t *testing.T) {
		_, err := model.NewDecisionItem(newGradedMessage(model.NeedsInfo))

		assert.ErrorIs(t, err, model.ErrNoDecisionNeeded)
	})
	t.Run("when the message is only info and the session raised its hand, returns ErrNoDecisionNeeded", func(t *testing.T) {
		graded := newGradedMessage(model.NeedsInfo)
		graded.Message.RaisedHand = true

		_, err := model.NewDecisionItem(graded)

		assert.ErrorIs(t, err, model.ErrNoDecisionNeeded)
	})
}

// TestDecisionItemUpdateStatus covers:
// - when the user replied in the session after the item, marks it handled
// - when the user last wrote before the item or at the same time, keeps it pending
// - when the session is closed, marks it closed
// - when the user replied after the item and the session is closed, marks it handled
// - when the item is handled, keeps it handled
// - when the item is closed, keeps it closed
// - when another agent started the session, marks it closed even after a later prompt from that agent
// - when another agent started the session and the user reopened the item, keeps it pending
func TestDecisionItemUpdateStatus(t *testing.T) {
	t.Run("when another agent started the session, marks it closed even after a later prompt from that agent", func(t *testing.T) {
		item := newPendingItem(t)

		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(101, 0), AgentSubSession: true})

		assert.Equal(t, model.DecisionItemClosed, item.Status)
	})
	t.Run("when another agent started the session and the user reopened the item, keeps it pending", func(t *testing.T) {
		item := newPendingItem(t)
		require.NoError(t, item.SetStatusByUser(model.DecisionItemClosed))
		require.NoError(t, item.SetStatusByUser(model.DecisionItemPending))

		item.UpdateStatus(model.SessionActivity{AgentSubSession: true})

		assert.Equal(t, model.DecisionItemPending, item.Status)
	})
	t.Run("when the user replied in the session after the item, marks it handled", func(t *testing.T) {
		item := newPendingItem(t)

		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(101, 0)})

		assert.Equal(t, model.DecisionItemHandled, item.Status)
	})
	t.Run("when the user last wrote before the item or at the same time, keeps it pending", func(t *testing.T) {
		before, same := newPendingItem(t), newPendingItem(t)

		before.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(99, 0)})
		same.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(100, 0)})

		assert.Equal(t, model.DecisionItemPending, before.Status)
		assert.Equal(t, model.DecisionItemPending, same.Status)
	})
	t.Run("when the session is closed, marks it closed", func(t *testing.T) {
		item := newPendingItem(t)

		item.UpdateStatus(model.SessionActivity{Closed: true})

		assert.Equal(t, model.DecisionItemClosed, item.Status)
	})
	t.Run("when the user replied after the item and the session is closed, marks it handled", func(t *testing.T) {
		item := newPendingItem(t)

		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(101, 0), Closed: true})

		assert.Equal(t, model.DecisionItemHandled, item.Status)
	})
	t.Run("when the item is handled, keeps it handled", func(t *testing.T) {
		item := newPendingItem(t)
		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(101, 0)})

		item.UpdateStatus(model.SessionActivity{Closed: true})

		assert.Equal(t, model.DecisionItemHandled, item.Status)
	})
	t.Run("when the item is closed, keeps it closed", func(t *testing.T) {
		item := newPendingItem(t)
		item.UpdateStatus(model.SessionActivity{Closed: true})

		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(101, 0)})

		assert.Equal(t, model.DecisionItemClosed, item.Status)
	})
}

// TestTakeRaisedHand covers:
// - when the session raised its hand a few seconds after a pending item, marks that item urgent
// - when several pending items came shortly before, marks only the newest urgent
// - when the item came more than a minute before the hand was raised, leaves it
// - when the item came a few seconds after botmux recorded the raised hand, still marks it urgent
// - when the item came more than five seconds after the hand was raised, leaves it
// - when the item before the hand was raised is no longer pending, leaves it
// - when no hand was raised, leaves every item
func TestTakeRaisedHand(t *testing.T) {
	raisedAt := time.Unix(1000, 0)
	newItem := func(secondsBefore int, status string) *model.DecisionItem {
		return &model.DecisionItem{MessageAt: raisedAt.Add(-time.Duration(secondsBefore) * time.Second), Status: status}
	}

	t.Run("when the session raised its hand a few seconds after a pending item, marks that item urgent", func(t *testing.T) {
		item := newItem(3, model.DecisionItemPending)

		model.TakeRaisedHand([]*model.DecisionItem{item}, raisedAt)

		assert.True(t, item.Urgent)
		assert.False(t, item.UpdatedAt.IsZero())
	})
	t.Run("when several pending items came shortly before, marks only the newest urgent", func(t *testing.T) {
		older, newer := newItem(30, model.DecisionItemPending), newItem(3, model.DecisionItemPending)

		model.TakeRaisedHand([]*model.DecisionItem{newer, older}, raisedAt)

		assert.True(t, newer.Urgent)
		assert.False(t, older.Urgent)
	})
	t.Run("when the item came more than a minute before the hand was raised, leaves it", func(t *testing.T) {
		item := newItem(61, model.DecisionItemPending)

		model.TakeRaisedHand([]*model.DecisionItem{item}, raisedAt)

		assert.False(t, item.Urgent)
	})
	t.Run("when the item came a few seconds after botmux recorded the raised hand, still marks it urgent", func(t *testing.T) {
		item := newItem(-3, model.DecisionItemPending)

		model.TakeRaisedHand([]*model.DecisionItem{item}, raisedAt)

		assert.True(t, item.Urgent)
	})
	t.Run("when the item came more than five seconds after the hand was raised, leaves it", func(t *testing.T) {
		item := newItem(-6, model.DecisionItemPending)

		model.TakeRaisedHand([]*model.DecisionItem{item}, raisedAt)

		assert.False(t, item.Urgent)
	})
	t.Run("when the item before the hand was raised is no longer pending, leaves it", func(t *testing.T) {
		item := newItem(3, model.DecisionItemHandled)

		model.TakeRaisedHand([]*model.DecisionItem{item}, raisedAt)

		assert.False(t, item.Urgent)
	})
	t.Run("when no hand was raised, leaves every item", func(t *testing.T) {
		item := newItem(3, model.DecisionItemPending)

		model.TakeRaisedHand([]*model.DecisionItem{item}, time.Time{})

		assert.False(t, item.Urgent)
	})
}

// TestDecisionItemIsPending covers:
// - when the item is new, returns true
// - when the item is handled or closed, returns false
func TestDecisionItemIsPending(t *testing.T) {
	t.Run("when the item is new, returns true", func(t *testing.T) {
		assert.True(t, newPendingItem(t).IsPending())
	})
	t.Run("when the item is handled or closed, returns false", func(t *testing.T) {
		assert.False(t, (&model.DecisionItem{Status: model.DecisionItemHandled}).IsPending())
		assert.False(t, (&model.DecisionItem{Status: model.DecisionItemClosed}).IsPending())
	})
}

// TestDecisionItemNeedsSummary covers:
// - when the item is pending and has no summary, returns true
// - when the item already has a summary, returns false
// - when the item is handled or closed, returns false
func TestDecisionItemNeedsSummary(t *testing.T) {
	t.Run("when the item is pending and has no summary, returns true", func(t *testing.T) {
		assert.True(t, newPendingItem(t).NeedsSummary())
	})
	t.Run("when the item already has a summary, returns false", func(t *testing.T) {
		item := newPendingItem(t)
		item.SetSummary(&model.DecisionSummary{})

		assert.False(t, item.NeedsSummary())
	})
	t.Run("when the item is handled or closed, returns false", func(t *testing.T) {
		assert.False(t, (&model.DecisionItem{Status: model.DecisionItemHandled}).NeedsSummary())
		assert.False(t, (&model.DecisionItem{Status: model.DecisionItemClosed}).NeedsSummary())
	})
}

// TestDecisionItemSetSummary covers:
// - when a summary is set, keeps it and changes the update time
func TestDecisionItemSetSummary(t *testing.T) {
	t.Run("when a summary is set, keeps it and changes the update time", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending}
		summary := &model.DecisionSummary{MessageID: "m1"}

		item.SetSummary(summary)

		assert.Same(t, summary, item.Summary)
		assert.False(t, item.UpdatedAt.IsZero())
	})
}

// TestDecisionItemSetSessionLink covers:
// - when a link is set, keeps it and changes the update time
// - when the same link is set again, keeps the update time
// - when the link is empty because the session is no longer listed, keeps the old link
func TestDecisionItemSetSessionLink(t *testing.T) {
	t.Run("when a link is set, keeps it and changes the update time", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending}

		item.SetSessionLink("https://example.com/thread/s1")

		assert.Equal(t, "https://example.com/thread/s1", item.SessionLink)
		assert.False(t, item.UpdatedAt.IsZero())
	})
	t.Run("when the same link is set again, keeps the update time", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending, SessionLink: "https://example.com/thread/s1"}

		item.SetSessionLink("https://example.com/thread/s1")

		assert.True(t, item.UpdatedAt.IsZero())
	})
	t.Run("when the link is empty because the session is no longer listed, keeps the old link", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending, SessionLink: "https://example.com/thread/s1"}

		item.SetSessionLink("")

		assert.Equal(t, "https://example.com/thread/s1", item.SessionLink)
		assert.True(t, item.UpdatedAt.IsZero())
	})
}

// TestDecisionItemSetMessageLink covers:
// - when a pending item has no message link, keeps the link, changes the update time and needs no link any more
// - when the item has a message link, left the queue, or the link is empty, keeps the item as it is
func TestDecisionItemSetMessageLink(t *testing.T) {
	t.Run("when a pending item has no message link, keeps the link, changes the update time and needs no link any more", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending, SessionLink: "https://example.com/thread/s1"}
		needed := item.NeedsMessageLink()

		set := item.SetMessageLink("https://example.com/m1")

		assert.True(t, needed)
		assert.True(t, set)
		assert.Equal(t, "https://example.com/m1", item.MessageLink)
		assert.False(t, item.UpdatedAt.IsZero())
		assert.False(t, item.NeedsMessageLink())
	})
	t.Run("when the item has a message link, left the queue, or the link is empty, keeps the item as it is", func(t *testing.T) {
		linked := &model.DecisionItem{Status: model.DecisionItemPending, MessageLink: "https://example.com/m1"}
		handled := &model.DecisionItem{Status: model.DecisionItemHandled}
		pending := &model.DecisionItem{Status: model.DecisionItemPending}

		assert.False(t, linked.SetMessageLink("https://example.com/m2"))
		assert.False(t, handled.SetMessageLink("https://example.com/m2"))
		assert.False(t, pending.SetMessageLink(""))
		assert.Equal(t, "https://example.com/m1", linked.MessageLink)
		assert.Empty(t, handled.MessageLink)
		assert.False(t, handled.NeedsMessageLink())
		for _, item := range []*model.DecisionItem{linked, handled, pending} {
			assert.True(t, item.UpdatedAt.IsZero())
		}
	})
}

// TestDecisionItemSourceLink covers:
// - when the item has a message link, returns it
// - when the item has only the link to its session, returns that link
func TestDecisionItemSourceLink(t *testing.T) {
	t.Run("when the item has a message link, returns it", func(t *testing.T) {
		item := &model.DecisionItem{MessageLink: "https://example.com/m1", SessionLink: "https://example.com/thread/s1"}

		assert.Equal(t, "https://example.com/m1", item.SourceLink())
	})
	t.Run("when the item has only the link to its session, returns that link", func(t *testing.T) {
		item := &model.DecisionItem{SessionLink: "https://example.com/thread/s1"}

		assert.Equal(t, "https://example.com/thread/s1", item.SourceLink())
	})
}

// TestDecisionItemHeadline covers:
// - when the item has a summary with a title, is the title
// - when the item has no summary, is the first line of the message that has text
// - when the first line is long, cuts it and adds an ellipsis
// - when the message has no text, is a placeholder
// - when the summary has no title, is the first line of the message
func TestDecisionItemHeadline(t *testing.T) {
	t.Run("when the item has a summary with a title, is the title", func(t *testing.T) {
		item := &model.DecisionItem{}
		item.SetSummary(newSummary(model.DecisionSummaryContent{Title: "Pick a store", Ask: "Which one?"}))

		assert.Equal(t, "Pick a store", item.Headline("first line"))
	})
	t.Run("when the item has no summary, is the first line of the message that has text", func(t *testing.T) {
		assert.Equal(t, "first line", (&model.DecisionItem{}).Headline("\n  \n  first line \nsecond line"))
	})
	t.Run("when the first line is long, cuts it and adds an ellipsis", func(t *testing.T) {
		assert.Equal(t, strings.Repeat("字", 80)+"...", (&model.DecisionItem{}).Headline(strings.Repeat("字", 100)))
	})
	t.Run("when the message has no text, is a placeholder", func(t *testing.T) {
		assert.Equal(t, "（消息没有文字，请打开会话查看）", (&model.DecisionItem{}).Headline(""))
	})
	t.Run("when the summary has no title, is the first line of the message", func(t *testing.T) {
		item := &model.DecisionItem{}
		item.SetSummary(newSummary(model.DecisionSummaryContent{Ask: "Which one?"}))

		assert.Equal(t, "first line", item.Headline("first line"))
	})
}

func newRecentUrgentItem(now time.Time) *model.DecisionItem {
	return &model.DecisionItem{Needs: model.NeedsOperate, Urgent: true, Status: model.DecisionItemPending, MessageAt: now.Add(-10 * time.Minute)}
}

// TestDecisionItemNeedsUrgentMessage covers:
// - when a pending urgent item's message came in the last 30 minutes and no urgent message was sent, returns true
// - when the message came exactly 30 minutes ago, returns true
// - when the message came more than 30 minutes ago, returns false
// - when the urgent message was already sent, returns false
// - when the item is not urgent, returns false
// - when the item is handled or closed, returns false
func TestDecisionItemNeedsUrgentMessage(t *testing.T) {
	now := time.Unix(10000, 0)

	t.Run("when a pending urgent item's message came in the last 30 minutes and no urgent message was sent, returns true", func(t *testing.T) {
		assert.True(t, newRecentUrgentItem(now).NeedsUrgentMessage(now))
	})
	t.Run("when the message came exactly 30 minutes ago, returns true", func(t *testing.T) {
		item := newRecentUrgentItem(now)
		item.MessageAt = now.Add(-30 * time.Minute)

		assert.True(t, item.NeedsUrgentMessage(now))
	})
	t.Run("when the message came more than 30 minutes ago, returns false", func(t *testing.T) {
		item := newRecentUrgentItem(now)
		item.MessageAt = now.Add(-31 * time.Minute)

		assert.False(t, item.NeedsUrgentMessage(now))
	})
	t.Run("when the urgent message was already sent, returns false", func(t *testing.T) {
		item := newRecentUrgentItem(now)
		item.RecordUrgentMessageSent()

		assert.False(t, item.NeedsUrgentMessage(now))
	})
	t.Run("when the item is not urgent, returns false", func(t *testing.T) {
		item := newRecentUrgentItem(now)
		item.Urgent = false

		assert.False(t, item.NeedsUrgentMessage(now))
	})
	t.Run("when the item is handled or closed, returns false", func(t *testing.T) {
		handled, closed := newRecentUrgentItem(now), newRecentUrgentItem(now)
		handled.Status, closed.Status = model.DecisionItemHandled, model.DecisionItemClosed

		assert.False(t, handled.NeedsUrgentMessage(now))
		assert.False(t, closed.NeedsUrgentMessage(now))
	})
}

// TestDecisionItemBuildUrgentNotice covers:
// - when the item has a summary, the text starts with the summary title and the session title, then the summary and the message link
// - when the item has no summary, the headline is the first line of the message
// - when the session has no title, the text leaves the session line out
// - when the item has only the link to its session, the text ends with that link
// - when built twice for the same item, the request id is the same, and another item gets another
// - when built, the request id is one botmux accepts
func TestDecisionItemBuildUrgentNotice(t *testing.T) {
	t.Run("when the item has a summary, the text starts with the summary title and the session title, then the summary and the message link", func(t *testing.T) {
		item := &model.DecisionItem{MessageLink: "https://example.com/m1"}
		item.SetSummary(newSummary(model.DecisionSummaryContent{Title: "Pick a store", Ask: "Which one?"}))

		notice := item.BuildUrgentNotice("proj", "first line")

		assert.Equal(t, "Pick a store", notice.Headline)
		assert.Equal(t, "Pick a store\n会话：proj\n\n问题：Which one?\n\n会话消息：https://example.com/m1", notice.Text())
	})
	t.Run("when the item has no summary, the headline is the first line of the message", func(t *testing.T) {
		item := &model.DecisionItem{MessageLink: "https://example.com/m1"}

		notice := item.BuildUrgentNotice("proj", "first line\nsecond line")

		assert.Equal(t, "first line\n会话：proj\n\n会话消息：https://example.com/m1", notice.Text())
	})
	t.Run("when the session has no title, the text leaves the session line out", func(t *testing.T) {
		assert.Equal(t, "first line", (&model.DecisionItem{}).BuildUrgentNotice("", "first line").Text())
	})
	t.Run("when the item has only the link to its session, the text ends with that link", func(t *testing.T) {
		item := &model.DecisionItem{SessionLink: "https://example.com/thread/s1"}

		assert.Equal(t, "first line\n\n会话消息：https://example.com/thread/s1", item.BuildUrgentNotice("", "first line").Text())
	})
	t.Run("when built twice for the same item, the request id is the same, and another item gets another", func(t *testing.T) {
		item, other := &model.DecisionItem{SessionID: "s1", MessageID: "a"}, &model.DecisionItem{SessionID: "s1", MessageID: "b"}

		assert.Equal(t, item.BuildUrgentNotice("", "x").RequestID, item.BuildUrgentNotice("", "y").RequestID)
		assert.NotEqual(t, item.BuildUrgentNotice("", "x").RequestID, other.BuildUrgentNotice("", "x").RequestID)
	})
	t.Run("when built, the request id is one botmux accepts", func(t *testing.T) {
		assert.Regexp(t, `^[A-Za-z0-9_-]{8,64}$`, (&model.DecisionItem{SessionID: "s1", MessageID: "a"}).BuildUrgentNotice("", "x").RequestID)
	})
}

// TestDecisionItemRecordUrgentMessageSent covers:
// - when recorded, keeps the send time and changes the update time
func TestDecisionItemRecordUrgentMessageSent(t *testing.T) {
	t.Run("when recorded, keeps the send time and changes the update time", func(t *testing.T) {
		item := &model.DecisionItem{}

		item.RecordUrgentMessageSent()

		assert.False(t, item.UrgentMessageSentAt.IsZero())
		assert.Equal(t, item.UrgentMessageSentAt, item.UpdatedAt)
	})
}
