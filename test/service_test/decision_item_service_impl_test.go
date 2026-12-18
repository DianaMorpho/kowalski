package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type itemFixture struct {
	itemRepo    *fakeDecisionItemRepo
	messageRepo *fakeMessageRepo
	lister      *fakeSessionLister
	desktop     *fakeUrgentNotifier
	botmux      *fakeUrgentNotifier
	service     *service_impl.DecisionItemServiceImpl
}

func newItemFixture(gradedMessages ...*model.GradedMessage) *itemFixture {
	f := &itemFixture{
		itemRepo:    newFakeDecisionItemRepo(gradedMessages...),
		messageRepo: newFakeMessageRepo(),
		lister:      &fakeSessionLister{},
		desktop:     &fakeUrgentNotifier{},
		botmux:      &fakeUrgentNotifier{},
	}
	f.messageRepo.sessionMessages = xslices.Map(gradedMessages, func(graded *model.GradedMessage) *model.SessionMessage { return graded.Message })
	f.service = &service_impl.DecisionItemServiceImpl{
		DecisionItemRepo: f.itemRepo,
		MessageRepo:      f.messageRepo,
		SessionLister:    f.lister,
		UrgentNotifiers:  []service_impl.UrgentNotifier{f.desktop, f.botmux},
	}
	return f
}

func (f *itemFixture) addPendingItem(sessionID, messageID, needs string) {
	at := time.Unix(100, 0)
	f.messageRepo.sessionMessages = append(f.messageRepo.sessionMessages, &model.SessionMessage{
		Message: model.Message{SessionID: sessionID, ID: messageID, Sender: model.SenderSession, At: at, Text: "first line\nsecond line"},
	})
	f.itemRepo.items[sessionID+"/"+messageID] = &model.DecisionItem{
		SessionID: sessionID, MessageID: messageID, Needs: needs, MessageAt: at,
		Status: model.DecisionItemPending, MessageLink: "https://example.com/message/" + messageID,
	}
}

func (f *itemFixture) addUrgentPendingItem(sessionID, messageID, needs string) {
	f.addPendingItem(sessionID, messageID, needs)
	f.itemRepo.items[sessionID+"/"+messageID].Urgent = true
}

func (f *itemFixture) addUrgentItemSentAgo(sessionID, messageID string, ago time.Duration) {
	f.addUrgentPendingItem(sessionID, messageID, model.NeedsOperate)
	f.itemRepo.items[sessionID+"/"+messageID].MessageAt = time.Now().Add(-ago)
}

func newGradedSessionMessage(sessionID, id, needs string, second int) *model.GradedMessage {
	message := &model.SessionMessage{Message: model.Message{SessionID: sessionID, ID: id, Sender: model.SenderSession, At: time.Unix(int64(second), 0)}}
	return &model.GradedMessage{Message: message, Needs: needs}
}

func (f *itemFixture) addHumanReply(sessionID string, second int) {
	f.messageRepo.humanMessages = append(f.messageRepo.humanMessages,
		&model.HumanMessage{Message: model.Message{SessionID: sessionID, Sender: model.SenderHuman, At: time.Unix(int64(second), 0)}})
}

func (f *itemFixture) status(sessionID, messageID string) string {
	return f.itemRepo.items[sessionID+"/"+messageID].Status
}

// TestDecisionItemServiceImplUpdate covers:
// - when decide, review, operate and track messages have no item, creates pending items for them and counts them as created
// - when the session raised its hand with a message, marks its item urgent
// - when looking for new items, asks for decide, review, operate and track messages without a decision item
// - when a message already has an item, does not create another
// - when the user replied in the session after an item, marks it handled
// - when botmux reports a session raised its hand, marks urgent the newest pending item it sent shortly before
// - when botmux reports a session raised its hand after the user replied, leaves the handled item as it is
// - when the session of an item is closed, marks it closed
// - when another agent started the headless session of an item, marks the item closed and keeps the items of a headless session the user started
// - when run again after an item was handled, leaves the handled item out of the counts
// - when a pending item's session has a link, links the item to its session
// - when an item an older kow made has a message link, keeps it as the link to open
// - when botmux daemons could not be read, returns their bot app ids
// - when listing sessions fails, returns the error and saves nothing
// - when saving fails, returns the error
func TestDecisionItemServiceImplUpdate(t *testing.T) {
	ctx := context.Background()

	t.Run("when decide, review, operate and track messages have no item, creates pending items for them and counts them as created", func(t *testing.T) {
		f := newItemFixture(
			newGradedSessionMessage("s1", "a", "decide", 10),
			newGradedSessionMessage("s1", "b", "review", 20),
			newGradedSessionMessage("s1", "c", "operate", 30),
			newGradedSessionMessage("s1", "d", "track", 40),
		)

		report, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, 4, report.Created)
		assert.Equal(t, map[string]int{model.DecisionItemPending: 4}, report.StatusCounts)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "a"))
		assert.Equal(t, "review", f.itemRepo.items["s1/b"].Needs)
		assert.Equal(t, "operate", f.itemRepo.items["s1/c"].Needs)
		assert.Equal(t, "track", f.itemRepo.items["s1/d"].Needs)
	})
	t.Run("when the session raised its hand with a message, marks its item urgent", func(t *testing.T) {
		raised := newGradedSessionMessage("s1", "a", "operate", 10)
		raised.Message.RaisedHand = true
		f := newItemFixture(raised, newGradedSessionMessage("s1", "b", "operate", 20))

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.True(t, f.itemRepo.items["s1/a"].Urgent)
		assert.False(t, f.itemRepo.items["s1/b"].Urgent)
	})
	t.Run("when looking for new items, asks for decide, review, operate and track messages without a decision item", func(t *testing.T) {
		f := newItemFixture()

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, &model.GradedMessageQuery{Needs: []string{"decide", "review", "operate", "track"}, WithoutDecisionItem: true}, f.itemRepo.gradedQuery)
	})
	t.Run("when a message already has an item, does not create another", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10))
		_, err := f.service.Update(ctx)
		require.NoError(t, err)

		report, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Zero(t, report.Created)
		assert.Len(t, f.itemRepo.items, 1)
	})
	t.Run("when the user replied in the session after an item, marks it handled", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10), newGradedSessionMessage("s1", "b", "decide", 30), newGradedSessionMessage("s2", "c", "decide", 10))
		f.addHumanReply("s1", 20)

		report, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemHandled, f.status("s1", "a"))
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "b"))
		assert.Equal(t, model.DecisionItemPending, f.status("s2", "c"))
		assert.Equal(t, map[string]int{model.DecisionItemHandled: 1, model.DecisionItemPending: 2}, report.StatusCounts)
	})
	t.Run("when botmux reports a session raised its hand, marks urgent the newest pending item it sent shortly before", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("a1", "om_1", "decide", 10), newGradedSessionMessage("a1", "om_2", "review", 30), newGradedSessionMessage("a2", "om_3", "decide", 30))
		f.lister.sessions = []*model.Session{
			{ID: "a1", Task: model.Task{Kind: model.TaskNeedsYou, Reason: model.TaskReasonAttention, At: time.Unix(33, 0)}},
			{ID: "a2"},
		}

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.False(t, f.itemRepo.items["a1/om_1"].Urgent)
		assert.True(t, f.itemRepo.items["a1/om_2"].Urgent)
		assert.False(t, f.itemRepo.items["a2/om_3"].Urgent)
	})
	t.Run("when botmux reports a session raised its hand after the user replied, leaves the handled item as it is", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("a1", "om_1", "decide", 10))
		f.lister.sessions = []*model.Session{{ID: "a1", Task: model.Task{Kind: model.TaskNeedsYou, Reason: model.TaskReasonAttention, At: time.Unix(13, 0)}}}
		f.addHumanReply("a1", 20)

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemHandled, f.status("a1", "om_1"))
		assert.False(t, f.itemRepo.items["a1/om_1"].Urgent)
	})
	t.Run("when the session of an item is closed, marks it closed", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10), newGradedSessionMessage("s2", "b", "decide", 10))
		f.lister.sessions = []*model.Session{{ID: "s1", Closed: true}, {ID: "s2"}}

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemClosed, f.status("s1", "a"))
		assert.Equal(t, model.DecisionItemPending, f.status("s2", "b"))
	})
	t.Run("when another agent started the headless session of an item, marks the item closed and keeps the items of a headless session the user started", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("agent", "a", "review", 10), newGradedSessionMessage("mine", "b", "review", 10))
		f.addPendingItem("agent", "old", model.NeedsReview)
		f.lister.sessions = []*model.Session{{ID: "agent", HeadlessID: "hl_1"}, {ID: "mine", HeadlessID: "hl_2", StartedInKowalski: true}}

		report, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemClosed, f.status("agent", "a"))
		assert.Equal(t, model.DecisionItemClosed, f.status("agent", "old"))
		assert.Equal(t, model.DecisionItemPending, f.status("mine", "b"))
		assert.Equal(t, map[string]int{model.DecisionItemClosed: 2, model.DecisionItemPending: 1}, report.StatusCounts)
	})
	t.Run("when run again after an item was handled, leaves the handled item out of the counts", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10), newGradedSessionMessage("s2", "b", "decide", 10))
		f.addHumanReply("s1", 20)
		_, err := f.service.Update(ctx)
		require.NoError(t, err)

		report, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, map[string]int{model.DecisionItemPending: 1}, report.StatusCounts)
		assert.Equal(t, model.DecisionItemHandled, f.status("s1", "a"))
	})
	t.Run("when a pending item's session has a link, links the item to its session", func(t *testing.T) {
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10))
		f.lister.sessions = []*model.Session{{ID: "s1", Link: "https://example.com/thread/s1"}}

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Empty(t, f.itemRepo.items["s1/a"].MessageLink)
		assert.Equal(t, "https://example.com/thread/s1", f.itemRepo.items["s1/a"].SessionLink)
	})
	t.Run("when an item an older kow made has a message link, keeps it as the link to open", func(t *testing.T) {
		f := newItemFixture()
		f.addPendingItem("s1", "a", model.NeedsDecide)
		f.lister.sessions = []*model.Session{{ID: "s1", Link: "https://example.com/thread/s1"}}

		_, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, "https://example.com/message/a", f.itemRepo.items["s1/a"].SourceLink())
	})
	t.Run("when botmux daemons could not be read, returns their bot app ids", func(t *testing.T) {
		f := newItemFixture()
		f.lister.unreachable = []string{"cli_bot1"}

		report, err := f.service.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_bot1"}, report.UnreachableBotAppIDs)
	})
	t.Run("when listing sessions fails, returns the error and saves nothing", func(t *testing.T) {
		errList := errors.New("botmux down")
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10))
		f.lister.err = errList

		_, err := f.service.Update(ctx)

		assert.ErrorIs(t, err, errList)
		assert.Empty(t, f.itemRepo.items)
	})
	t.Run("when saving fails, returns the error", func(t *testing.T) {
		errSave := errors.New("disk full")
		f := newItemFixture(newGradedSessionMessage("s1", "a", "decide", 10))
		f.itemRepo.saveErr = errSave

		_, err := f.service.Update(ctx)

		assert.ErrorIs(t, err, errSave)
	})
}

// TestDecisionItemServiceImplSendUrgentMessages covers:
// - when a pending urgent item came in the last 30 minutes, tells every channel the headline, the session title and the link once, and records it as sent
// - when run again, sends nothing
// - when the urgent item came more than 30 minutes ago, sends nothing and keeps it pending
// - when the item is not urgent, sends nothing
// - when one channel fails, still records the item as sent through the other and returns the failure
// - when every channel fails, returns the errors and does not record the item as sent
func TestDecisionItemServiceImplSendUrgentMessages(t *testing.T) {
	ctx := context.Background()

	t.Run("when a pending urgent item came in the last 30 minutes, tells every channel the headline, the session title and the link once, and records it as sent", func(t *testing.T) {
		f := newItemFixture()
		f.addUrgentItemSentAgo("s1", "a", 5*time.Minute)
		f.messageRepo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Title: "proj"}

		sent, err := f.service.SendUrgentMessages(ctx)

		require.NoError(t, err)
		assert.Equal(t, 1, sent)
		for _, notifier := range []*fakeUrgentNotifier{f.desktop, f.botmux} {
			require.Len(t, notifier.notices, 1)
			notice := notifier.notices[0]
			assert.Equal(t, "first line\n会话：proj\n\n会话消息：https://example.com/message/a", notice.Text())
			assert.Equal(t, "first line", notice.Headline)
			assert.True(t, strings.HasPrefix(notice.RequestID, "kow-urgent-"))
		}
		assert.False(t, f.itemRepo.items["s1/a"].UrgentMessageSentAt.IsZero())
	})
	t.Run("when run again, sends nothing", func(t *testing.T) {
		f := newItemFixture()
		f.addUrgentItemSentAgo("s1", "a", 5*time.Minute)
		_, err := f.service.SendUrgentMessages(ctx)
		require.NoError(t, err)

		sent, err := f.service.SendUrgentMessages(ctx)

		require.NoError(t, err)
		assert.Zero(t, sent)
		assert.Len(t, f.desktop.notices, 1)
	})
	t.Run("when the urgent item came more than 30 minutes ago, sends nothing and keeps it pending", func(t *testing.T) {
		f := newItemFixture()
		f.addUrgentItemSentAgo("s1", "a", time.Hour)

		sent, err := f.service.SendUrgentMessages(ctx)

		require.NoError(t, err)
		assert.Zero(t, sent)
		assert.Empty(t, f.desktop.notices)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "a"))
	})
	t.Run("when the item is not urgent, sends nothing", func(t *testing.T) {
		f := newItemFixture()
		f.addUrgentItemSentAgo("s1", "a", 5*time.Minute)
		f.itemRepo.items["s1/a"].Urgent = false

		sent, err := f.service.SendUrgentMessages(ctx)

		require.NoError(t, err)
		assert.Zero(t, sent)
		assert.Empty(t, f.desktop.notices)
	})
	t.Run("when one channel fails, still records the item as sent through the other and returns the failure", func(t *testing.T) {
		errSend := errors.New("botmux down")
		f := newItemFixture()
		f.addUrgentItemSentAgo("s1", "a", 5*time.Minute)
		f.botmux.err = errSend

		sent, err := f.service.SendUrgentMessages(ctx)

		assert.ErrorIs(t, err, errSend)
		assert.Equal(t, 1, sent)
		assert.Len(t, f.desktop.notices, 1)
		assert.False(t, f.itemRepo.items["s1/a"].UrgentMessageSentAt.IsZero())
	})
	t.Run("when every channel fails, returns the errors and does not record the item as sent", func(t *testing.T) {
		errDesktop, errBotmux := errors.New("no display"), errors.New("botmux down")
		f := newItemFixture()
		f.addUrgentItemSentAgo("s1", "a", 5*time.Minute)
		f.desktop.err, f.botmux.err = errDesktop, errBotmux

		sent, err := f.service.SendUrgentMessages(ctx)

		assert.ErrorIs(t, err, errDesktop)
		assert.ErrorIs(t, err, errBotmux)
		assert.Zero(t, sent)
		assert.True(t, f.itemRepo.items["s1/a"].UrgentMessageSentAt.IsZero())
	})
}
