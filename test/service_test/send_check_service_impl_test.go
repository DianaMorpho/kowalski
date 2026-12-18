package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// TestSendCheckServiceImplCheckSend covers:
// - when Kowalski manages the session, checks the needs each send declares
// - when Kowalski does not manage the session, passes without reading the command
func TestSendCheckServiceImplCheckSend(t *testing.T) {
	ctx := context.Background()
	t.Run("when Kowalski manages the session, checks the needs each send declares", func(t *testing.T) {
		reader := &fakeSendCommandReader{values: []string{"info", ""}}
		impl := &service_impl.SendCheckServiceImpl{
			SendCommandReader: reader,
			HookSessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: "session-1"}},
		}

		check := impl.CheckSend(ctx, "botmux send hi")

		assert.Equal(t, &model.SendNeedsCheck{Values: []string{"info", ""}}, check)
		assert.Equal(t, "botmux send hi", reader.command)
	})
	t.Run("when Kowalski does not manage the session, passes without reading the command", func(t *testing.T) {
		reader := &fakeSendCommandReader{values: []string{""}}
		impl := &service_impl.SendCheckServiceImpl{SendCommandReader: reader, HookSessionReader: &fakeHookSessionReader{}}

		check := impl.CheckSend(ctx, "botmux send hi")

		assert.True(t, check.Passed())
		assert.Empty(t, reader.command)
	})
}

type mentionFixture struct {
	impl     *service_impl.SendCheckServiceImpl
	reader   *fakeSendCommandReader
	threads  *fakeManagedThreadRepo
	messages *fakeMessageRepo
	inbox    *fakeInboxRepo
	now      time.Time
}

// newMentionFixture runs the hook in the worker's session of task 1, whose thread the user last wrote in an hour ago.
func newMentionFixture(t *testing.T) *mentionFixture {
	t.Helper()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	f := &mentionFixture{
		reader:   &fakeSendCommandReader{values: []string{"info"}},
		threads:  &fakeManagedThreadRepo{},
		messages: newFakeMessageRepo(),
		inbox:    newFakeInboxRepo(),
		now:      now,
	}
	require.NoError(t, f.threads.Create(context.Background(), &model.ManagedThread{
		ThreadRootID: threadRoot, WorkerBotAppID: "cli_worker", SessionID: workerSessionID, Status: model.ManagedThreadActive,
	}))
	f.messages.humanMessages = []*model.HumanMessage{{Message: model.Message{SessionID: workerSessionID, ID: "h1", Sender: model.SenderHuman, At: now.Add(-time.Hour)}}}
	f.impl = &service_impl.SendCheckServiceImpl{
		SendCommandReader: f.reader,
		HookSessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: workerSessionID, RootMessageID: threadRoot, BotAppID: "cli_worker"}},
		ManagedThreadRepo: f.threads,
		MessageRepo:       f.messages,
		InboxRepo:         f.inbox,
		OpenIDReader: &fakeOpenIDReader{openIDs: &model.KnownOpenIDs{
			UserOpenIDs: []string{"ou_user_in_worker"},
			BotOpenIDs:  []string{"ou_kowalski_in_worker"},
		}},
		Config: &model.Config{
			UserOpenID:         "ou_user",
			KowalskiUserOpenID: "ou_user_in_kowalski",
			BotProfiles:        []*model.BotProfile{{BotAppID: "cli_reviewer", Name: "Reviewer", OpenID: "ou_reviewer"}},
		},
		Now: func() time.Time { return now },
	}
	return f
}

func (f *mentionFixture) check(sends ...*model.SessionMessage) *model.SendNeedsCheck {
	f.reader.sends = sends
	return f.impl.CheckSend(context.Background(), "botmux send hi")
}

func mentioning(openIDs ...string) *model.SessionMessage {
	return &model.SessionMessage{MentionOpenIDs: openIDs}
}

// TestSendCheckServiceImplCheckSendMentions covers:
// - when the session of a task sends with --mention-back while the user is away, blocks it
// - when the session of a task mentions the user by an open id of any app or of the config, blocks it
// - when the session of a task mentions an open id that is no known bot's, blocks it
// - when the session of a task sends without a mention or mentions only known bots, passes
// - when the user wrote in the thread within the quiet window, as stored or as the inbox has it, passes a mention of the user
// - when the user wrote before the quiet window, blocks the mention
// - when the session runs no task, or its task is closed, passes a mention back as before
// - when the session's task is not bound yet but the session is the task's bot in its thread, blocks the mention
// - when kow can not read the tasks, passes a mention back as before
// - when the Kowalski bot sends, passes its mention of the user, even as the bot of a task, and still checks its needs
func TestSendCheckServiceImplCheckSendMentions(t *testing.T) {
	t.Run("when the session of a task sends with --mention-back while the user is away, blocks it", func(t *testing.T) {
		check := newMentionFixture(t).check(&model.SessionMessage{MentionBack: true})

		assert.True(t, check.MentionsUser)
		assert.False(t, check.Passed())
		assert.True(t, check.NeedsPassed())
	})
	t.Run("when the session of a task mentions the user by an open id of any app or of the config, blocks it", func(t *testing.T) {
		for _, openID := range []string{"ou_user_in_worker", "ou_user", "ou_user_in_kowalski"} {
			assert.True(t, newMentionFixture(t).check(mentioning("ou_kowalski_in_worker", openID)).MentionsUser, openID)
		}
	})
	t.Run("when the session of a task mentions an open id that is no known bot's, blocks it", func(t *testing.T) {
		assert.True(t, newMentionFixture(t).check(mentioning("ou_stranger")).MentionsUser)
	})
	t.Run("when the session of a task sends without a mention or mentions only known bots, passes", func(t *testing.T) {
		f := newMentionFixture(t)

		assert.True(t, f.check(&model.SessionMessage{}).Passed())
		assert.True(t, f.check(mentioning("ou_kowalski_in_worker"), mentioning("ou_reviewer")).Passed())
	})
	t.Run("when the user wrote in the thread within the quiet window, as stored or as the inbox has it, passes a mention of the user", func(t *testing.T) {
		stored := newMentionFixture(t)
		stored.messages.humanMessages[0].At = stored.now.Add(-4 * time.Minute)
		inboxed := newMentionFixture(t)
		inboxed.inbox.receivedMap[workerSessionID] = []*model.ReceivedMessage{
			{Message: model.Message{SessionID: workerSessionID, ID: "h2", Sender: model.SenderHuman, At: inboxed.now.Add(-time.Minute)}},
		}

		assert.True(t, stored.check(&model.SessionMessage{MentionBack: true}).Passed())
		assert.True(t, inboxed.check(mentioning("ou_user_in_worker")).Passed())
	})
	t.Run("when the user wrote before the quiet window, blocks the mention", func(t *testing.T) {
		f := newMentionFixture(t)
		f.messages.humanMessages[0].At = f.now.Add(-6 * time.Minute)
		f.inbox.receivedMap[workerSessionID] = []*model.ReceivedMessage{
			{Message: model.Message{SessionID: workerSessionID, ID: "k1", Sender: model.SenderBot, At: f.now.Add(-time.Minute)}},
		}

		assert.True(t, f.check(&model.SessionMessage{MentionBack: true}).MentionsUser)
	})
	t.Run("when the session runs no task, or its task is closed, passes a mention back as before", func(t *testing.T) {
		other := newMentionFixture(t)
		other.impl.HookSessionReader = &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: "other-session", RootMessageID: "om_other", BotAppID: "cli_worker"}}
		closed := newMentionFixture(t)
		closed.threads.stored[0].Status = model.ManagedThreadClosed

		assert.True(t, other.check(&model.SessionMessage{MentionBack: true}).Passed())
		assert.True(t, closed.check(&model.SessionMessage{MentionBack: true}).Passed())
	})
	t.Run("when the session's task is not bound yet but the session is the task's bot in its thread, blocks the mention", func(t *testing.T) {
		f := newMentionFixture(t)
		f.threads.stored[0].SessionID = ""

		assert.True(t, f.check(&model.SessionMessage{MentionBack: true}).MentionsUser)
	})
	t.Run("when kow can not read the tasks, passes a mention back as before", func(t *testing.T) {
		f := newMentionFixture(t)
		f.impl.ManagedThreadRepo = nil

		assert.True(t, f.check(&model.SessionMessage{MentionBack: true}).Passed())
	})
	t.Run("when the Kowalski bot sends, passes its mention of the user, even as the bot of a task, and still checks its needs", func(t *testing.T) {
		f := newMentionFixture(t)
		f.impl.Config.KowalskiBotAppID = "cli_worker"

		assert.True(t, f.check(&model.SessionMessage{MentionBack: true}).Passed())
		assert.True(t, f.check(mentioning("ou_user_in_worker")).Passed())
		f.reader.values = []string{""}
		assert.False(t, f.check(&model.SessionMessage{MentionBack: true}).NeedsPassed())
	})
}

// TestSendCheckServiceImplSendNeedsRule covers:
// - returns the rule with an example and every USER_ACTION value
// - tells the session to raise its hand with --attention when the user must act now, and has no urgent value
// - tells the session to raise one thing at a time and to raise again what the user's reply left out
func TestSendCheckServiceImplSendNeedsRule(t *testing.T) {
	rule := (&service_impl.SendCheckServiceImpl{}).SendNeedsRule()

	t.Run("returns the rule with an example and every USER_ACTION value", func(t *testing.T) {
		assert.Contains(t, rule, "USER_ACTION=review botmux send")
		for _, value := range []string{"- decide：", "- review：", "- operate：", "- track：", "- info："} {
			assert.Contains(t, rule, value)
		}
	})
	t.Run("tells the session to raise its hand with --attention when the user must act now, and has no urgent value", func(t *testing.T) {
		assert.Contains(t, rule, "USER_ACTION=operate botmux send --mention-back --attention=authz")
		assert.NotContains(t, rule, "urgent")
	})
	t.Run("tells the session to raise one thing at a time and to raise again what the user's reply left out", func(t *testing.T) {
		assert.Contains(t, rule, "一次只向用户提一件要处理的事")
		assert.Contains(t, rule, "上一件用户还没回复，就不要再提新的，除非是要加 --attention 的紧急情况")
		assert.Contains(t, rule, "一条消息只提一件事")
		assert.Contains(t, rule, "没处理的那件不要改成 info 带过去")
	})
}

// TestSendCheckServiceImplAsksWithoutFinal covers:
// - when the worker of a task asks the user to act in a progress or auxiliary send, blocks it, as Kowalski takes up only final answers
// - when the worker of a task asks the user to act in a final send, or only informs in a progress send, passes it
// - when a session that runs no task asks the user to act in a progress send, passes it
// - when the Kowalski bot's session asks the user to act in a progress send, passes it
func TestSendCheckServiceImplAsksWithoutFinal(t *testing.T) {
	asking := func(needs, responseKind string) *model.SessionMessage {
		return &model.SessionMessage{Needs: needs, ResponseKind: responseKind}
	}
	t.Run("when the worker of a task asks the user to act in a progress or auxiliary send, blocks it, as Kowalski takes up only final answers", func(t *testing.T) {
		for _, send := range []*model.SessionMessage{asking(model.NeedsDecide, "progress"), asking(model.NeedsTrack, "auxiliary")} {
			f := newMentionFixture(t)

			check := f.check(send)

			assert.True(t, check.AsksUserWithoutFinal, send.Needs)
			assert.False(t, check.MentionsUser)
			assert.False(t, check.Passed())
		}
	})
	t.Run("when the worker of a task asks the user to act in a final send, or only informs in a progress send, passes it", func(t *testing.T) {
		f := newMentionFixture(t)

		check := f.check(asking(model.NeedsReview, "final"), asking(model.NeedsInfo, "progress"))

		assert.True(t, check.Passed())
	})
	t.Run("when a session that runs no task asks the user to act in a progress send, passes it", func(t *testing.T) {
		f := newMentionFixture(t)
		f.impl.HookSessionReader = &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: "33333333-2222-3333-4444-555555555555", BotAppID: "cli_worker"}}

		check := f.check(asking(model.NeedsDecide, "progress"))

		assert.True(t, check.Passed())
	})
	t.Run("when the Kowalski bot's session asks the user to act in a progress send, passes it", func(t *testing.T) {
		f := newMentionFixture(t)
		f.impl.Config.KowalskiBotAppID = "cli_worker"

		check := f.check(asking(model.NeedsDecide, "progress"))

		assert.True(t, check.Passed())
	})
}
