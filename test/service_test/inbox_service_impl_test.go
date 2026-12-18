package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// TestInboxServiceImplRecordReceived covers:
// - when a session receives a message, adds it to the inbox
func TestInboxServiceImplRecordReceived(t *testing.T) {
	t.Run("when a session receives a message, adds it to the inbox", func(t *testing.T) {
		inbox := newFakeInboxRepo()
		service := &service_impl.InboxServiceImpl{InboxRepo: inbox}
		message := &model.ReceivedMessage{Message: model.Message{SessionID: "a1", ID: "om_1", Sender: model.SenderHuman}}

		err := service.RecordReceived(context.Background(), message)

		require.NoError(t, err)
		assert.Equal(t, map[string][]*model.ReceivedMessage{"a1": {message}}, inbox.receivedMap)
	})
}

type inboxFixture struct {
	inbox         *fakeInboxRepo
	sessionReader *fakeHookSessionReader
	commandReader *fakeSendCommandReader
	service       *service_impl.InboxServiceImpl
}

func newInboxFixture(botmuxSessionID string) *inboxFixture {
	f := &inboxFixture{
		inbox:         newFakeInboxRepo(),
		sessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: botmuxSessionID}},
		commandReader: &fakeSendCommandReader{},
	}
	f.service = &service_impl.InboxServiceImpl{InboxRepo: f.inbox, HookSessionReader: f.sessionReader, SendCommandReader: f.commandReader}
	return f
}

// TestInboxServiceImplRecordSent covers:
// - when a shell call of a session Kowalski manages sent messages, adds them to the inbox of its botmux session and returns how many
// - when the shell call sent no message, returns 0
// - when Kowalski does not manage the session, reads nothing, records nothing and returns 0
// - when adding to the inbox fails, returns the error
func TestInboxServiceImplRecordSent(t *testing.T) {
	ctx := context.Background()
	call := &model.ShellCall{ID: "exec-1", Command: "USER_ACTION=info botmux send hi", Output: "✓ 已发送 om_1\n", WorkingDirectory: "/w"}

	t.Run("when a shell call of a session Kowalski manages sent messages, adds them to the inbox of its botmux session and returns how many", func(t *testing.T) {
		f := newInboxFixture("a1")
		sent := []*model.SessionMessage{
			{Message: model.Message{ID: "exec-1:0", Text: "hi", ExternalMessageID: "om_1"}, Needs: model.NeedsInfo},
			{Message: model.Message{ID: "exec-1:1", Text: "bye", ExternalMessageID: "om_2"}, Needs: model.NeedsInfo},
		}
		f.commandReader.sent = sent

		count, err := f.service.RecordSent(ctx, call)

		require.NoError(t, err)
		assert.Equal(t, 2, count)
		assert.Same(t, call, f.commandReader.call)
		assert.Equal(t, map[string][]*model.SessionMessage{"a1": sent}, f.inbox.sentMap)
	})
	t.Run("when the shell call sent no message, returns 0", func(t *testing.T) {
		f := newInboxFixture("a1")

		count, err := f.service.RecordSent(ctx, call)

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Empty(t, f.inbox.sentMap["a1"])
	})
	t.Run("when Kowalski does not manage the session, reads nothing, records nothing and returns 0", func(t *testing.T) {
		f := newInboxFixture("")
		f.commandReader.sent = []*model.SessionMessage{{Message: model.Message{ID: "exec-1:0"}}}

		count, err := f.service.RecordSent(ctx, call)

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Nil(t, f.commandReader.call)
		assert.Empty(t, f.inbox.sentMap)
	})
	t.Run("when adding to the inbox fails, returns the error", func(t *testing.T) {
		f := newInboxFixture("a1")
		f.commandReader.sent = []*model.SessionMessage{{Message: model.Message{ID: "exec-1:0"}}}
		f.inbox.addErr = errors.New("disk full")

		count, err := f.service.RecordSent(ctx, call)

		assert.ErrorContains(t, err, "disk full")
		assert.Zero(t, count)
	})
}
