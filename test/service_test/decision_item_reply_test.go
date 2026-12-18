package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestDecisionItemServiceImplReply covers:
// - when the user started the headless session from the dashboard, gives it the reply with the message it answers, marks the item handled and tells the dashboard the queue changed
// - when another agent started the headless session, returns ErrReplyUnsupported, sends nothing and leaves the item pending
// - when the session is a chat session, returns ErrReplyUnsupported with the reason, sends nothing and leaves the item pending
// - when botmux did not list the session, returns ErrReplyUnsupported and leaves the item pending
// - when botmux fails to take the reply, returns its error and leaves the item pending
// - when the reply is blank, returns ErrEmptyReply and sends nothing
// - when the message has no item, returns ErrNotFound and sends nothing
// - when listing sessions fails, returns the error and sends nothing
func TestDecisionItemServiceImplReply(t *testing.T) {
	ctx := context.Background()
	newFixture := func(session *model.Session) (*itemFixture, *fakeSessionController, *fakeEventPublisher) {
		f := newItemFixture()
		f.addPendingItem("s1", "m1", model.NeedsDecide)
		if session != nil {
			f.lister.sessions = []*model.Session{session}
		}
		controller := &fakeSessionController{}
		events := &fakeEventPublisher{}
		f.service.SessionController = controller
		f.service.Events = events
		return f, controller, events
	}

	t.Run("when the user started the headless session from the dashboard, gives it the reply with the message it answers, marks the item handled and tells the dashboard the queue changed", func(t *testing.T) {
		f, controller, events := newFixture(&model.Session{ID: "s1", HeadlessID: "hl_1", StartedInKowalski: true})

		item, receipt, err := f.service.Reply(ctx, "s1", "m1", "用 B")

		require.NoError(t, err)
		assert.Equal(t, [][]string{{"hl_1", "（用户在 Kowalski 看板上回复你的消息「first line」）\n\n用 B"}}, controller.replies)
		assert.Equal(t, "trg_reply", receipt.TriggerID)
		assert.Equal(t, model.DecisionItemHandled, item.Status)
		assert.Equal(t, model.DecisionItemHandled, f.status("s1", "m1"))
		assert.Equal(t, []model.EventType{model.EventQueueUpdated}, events.types())
	})
	t.Run("when another agent started the headless session, returns ErrReplyUnsupported, sends nothing and leaves the item pending", func(t *testing.T) {
		f, controller, _ := newFixture(&model.Session{ID: "s1", HeadlessID: "hl_1"})

		_, _, err := f.service.Reply(ctx, "s1", "m1", "用 B")

		assert.ErrorIs(t, err, model.ErrReplyUnsupported)
		assert.ErrorContains(t, err, "Agent 子会话")
		assert.Empty(t, controller.replies)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "m1"))
	})
	t.Run("when the session is a chat session, returns ErrReplyUnsupported with the reason, sends nothing and leaves the item pending", func(t *testing.T) {
		f, controller, events := newFixture(&model.Session{ID: "s1", ChatType: "group", ChatID: "oc_chat", RootMessageID: "om_root"})

		_, _, err := f.service.Reply(ctx, "s1", "m1", "用 B")

		assert.ErrorIs(t, err, model.ErrReplyUnsupported)
		assert.ErrorContains(t, err, "botmux post")
		assert.Empty(t, controller.replies)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "m1"))
		assert.Empty(t, events.events)
	})
	t.Run("when botmux did not list the session, returns ErrReplyUnsupported and leaves the item pending", func(t *testing.T) {
		f, controller, _ := newFixture(nil)

		_, _, err := f.service.Reply(ctx, "s1", "m1", "用 B")

		assert.ErrorIs(t, err, model.ErrReplyUnsupported)
		assert.Empty(t, controller.replies)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "m1"))
	})
	t.Run("when botmux fails to take the reply, returns its error and leaves the item pending", func(t *testing.T) {
		f, controller, events := newFixture(&model.Session{ID: "s1", HeadlessID: "hl_1", StartedInKowalski: true})
		controller.replyErr = model.ErrBotmuxCallFailed

		_, _, err := f.service.Reply(ctx, "s1", "m1", "用 B")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "m1"))
		assert.Empty(t, events.events)
	})
	t.Run("when the reply is blank, returns ErrEmptyReply and sends nothing", func(t *testing.T) {
		f, controller, _ := newFixture(&model.Session{ID: "s1", HeadlessID: "hl_1", StartedInKowalski: true})

		_, _, err := f.service.Reply(ctx, "s1", "m1", " \n ")

		assert.ErrorIs(t, err, model.ErrEmptyReply)
		assert.Empty(t, controller.replies)
	})
	t.Run("when the message has no item, returns ErrNotFound and sends nothing", func(t *testing.T) {
		f, controller, _ := newFixture(&model.Session{ID: "s1", HeadlessID: "hl_1", StartedInKowalski: true})

		_, _, err := f.service.Reply(ctx, "s1", "ghost", "用 B")

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.Empty(t, controller.replies)
	})
	t.Run("when listing sessions fails, returns the error and sends nothing", func(t *testing.T) {
		f, controller, _ := newFixture(&model.Session{ID: "s1", HeadlessID: "hl_1", StartedInKowalski: true})
		f.lister.err = model.ErrBotmuxCallFailed

		_, _, err := f.service.Reply(ctx, "s1", "m1", "用 B")

		assert.Error(t, err)
		assert.Empty(t, controller.replies)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "m1"))
	})
}
