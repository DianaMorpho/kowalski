package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func newThread() *model.ManagedThread {
	direction := &model.Direction{ID: 3, Name: "proj"}
	start := &model.TaskStart{Direction: "proj", Title: "补单测", Goal: "覆盖关闭路径"}
	worker := &model.BotProfile{BotAppID: "cli_worker", Name: "Claude"}
	return model.NewManagedThread(direction, start, worker, "oc_work", &model.ThreadStart{RootMessageID: "om_root"})
}

// TestParseManagedThreadStatuses covers:
// - when the filter is empty, returns every status but closed
// - when the filter is all, returns every status
// - when the filter is one status, returns it
// - when the filter is unknown, returns ErrUnknownTaskStatus
func TestParseManagedThreadStatuses(t *testing.T) {
	t.Run("when the filter is empty, returns every status but closed", func(t *testing.T) {
		statuses, err := model.ParseManagedThreadStatuses("")

		require.NoError(t, err)
		assert.Equal(t, []model.ManagedThreadStatus{model.ManagedThreadActive, model.ManagedThreadWaitingUser, model.ManagedThreadCompleted}, statuses)
	})
	t.Run("when the filter is all, returns every status", func(t *testing.T) {
		statuses, err := model.ParseManagedThreadStatuses("all")

		require.NoError(t, err)
		assert.Contains(t, statuses, model.ManagedThreadClosed)
		assert.Len(t, statuses, 4)
	})
	t.Run("when the filter is one status, returns it", func(t *testing.T) {
		statuses, err := model.ParseManagedThreadStatuses("waiting_user")

		require.NoError(t, err)
		assert.Equal(t, []model.ManagedThreadStatus{model.ManagedThreadWaitingUser}, statuses)
	})
	t.Run("when the filter is unknown, returns ErrUnknownTaskStatus", func(t *testing.T) {
		_, err := model.ParseManagedThreadStatuses("done")

		assert.ErrorIs(t, err, model.ErrUnknownTaskStatus)
	})
}

// TestManagedThread covers:
// - when the thread opens, the task is active in its direction with the worker, the chat, the root message and no session
// - when the worker's sessions are listed, Claim binds the open one before a closed one, then the newest, with its thread id and link
// - when no session is the worker's in the thread, or the task is bound or closed, Claim binds nothing
// - when the user replies, RecordSend ends the rounds Kowalski answered alone and takes the task from waiting back to active
// - when another kind is sent, RecordSend keeps the status and the rounds
// - when the task is closed, RecordSend, RecordAutoRound, WaitForUser and Complete return ErrTaskClosed
// - when Kowalski takes up the bot's messages, RecordAutoRound counts each message once
// - when the task is delivered, Complete keeps the first delivery time and RecycleAt is that time plus the delay
// - when the task closes twice, Close keeps the first reason and time
func TestManagedThread(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	t.Run("when the thread opens, the task is active in its direction with the worker, the chat, the root message and no session", func(t *testing.T) {
		thread := newThread()

		assert.Equal(t, int64(3), thread.DirectionID)
		assert.Equal(t, "oc_work", thread.ChatID)
		assert.Equal(t, "om_root", thread.ThreadRootID)
		assert.Equal(t, "cli_worker", thread.WorkerBotAppID)
		assert.Equal(t, "Claude", thread.WorkerBotName)
		assert.Equal(t, "补单测", thread.TaskTitle)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
		assert.Empty(t, thread.SessionID)
	})
	t.Run("when the worker's sessions are listed, Claim binds the open one before a closed one, then the newest, with its thread id and link", func(t *testing.T) {
		thread := newThread()
		sessions := []*model.Session{
			{ID: "closed-newest", BotAppID: "cli_worker", RootMessageID: "om_root", Closed: true, LastActivityAt: now},
			{ID: "open-old", BotAppID: "cli_worker", RootMessageID: "om_root", LastActivityAt: now.Add(-2 * time.Hour)},
			{ID: "open-new", BotAppID: "cli_worker", RootMessageID: "om_root", LastActivityAt: now.Add(-time.Hour), ThreadID: "omt_1", Link: "https://chat.example.com/t"},
		}

		session, claimed := thread.Claim(sessions)

		require.True(t, claimed)
		assert.Equal(t, "open-new", session.ID)
		assert.Equal(t, "open-new", thread.SessionID)
		assert.Equal(t, "omt_1", thread.ThreadID)
		assert.Equal(t, "https://chat.example.com/t", thread.ThreadLink)
	})
	t.Run("when no session is the worker's in the thread, or the task is bound or closed, Claim binds nothing", func(t *testing.T) {
		other := []*model.Session{{ID: "s", BotAppID: "cli_other", RootMessageID: "om_root"}, {ID: "s", BotAppID: "cli_worker", RootMessageID: "om_other"}}
		_, claimed := newThread().Claim(other)
		assert.False(t, claimed)

		mine := []*model.Session{{ID: "s2", BotAppID: "cli_worker", RootMessageID: "om_root"}}
		bound := newThread()
		bound.SessionID = "s1"
		_, claimed = bound.Claim(mine)
		assert.False(t, claimed)
		assert.Equal(t, "s1", bound.SessionID)

		closed := newThread()
		closed.Close("", now)
		_, claimed = closed.Claim(mine)
		assert.False(t, claimed)
	})
	t.Run("when the user replies, RecordSend ends the rounds Kowalski answered alone and takes the task from waiting back to active", func(t *testing.T) {
		thread := newThread()
		thread.AutoRoundCount = 4
		require.NoError(t, thread.WaitForUser(""))

		require.NoError(t, thread.RecordSend(model.SendUserReply))

		assert.Zero(t, thread.AutoRoundCount)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
	})
	t.Run("when another kind is sent, RecordSend keeps the status and the rounds", func(t *testing.T) {
		thread := newThread()
		thread.AutoRoundCount = 2
		require.NoError(t, thread.WaitForUser(""))

		require.NoError(t, thread.RecordSend(model.SendAnswer))

		assert.Equal(t, 2, thread.AutoRoundCount)
		assert.Equal(t, model.ManagedThreadWaitingUser, thread.Status)
	})
	t.Run("when the task is closed, RecordSend, RecordAutoRound, WaitForUser and Complete return ErrTaskClosed", func(t *testing.T) {
		thread := newThread()
		thread.Close("", now)

		assert.ErrorIs(t, thread.RecordSend(model.SendContext), model.ErrTaskClosed)
		_, err := thread.RecordAutoRound("m1")
		assert.ErrorIs(t, err, model.ErrTaskClosed)
		assert.ErrorIs(t, thread.WaitForUser(""), model.ErrTaskClosed)
		assert.ErrorIs(t, thread.Complete("", now), model.ErrTaskClosed)
	})
	t.Run("when Kowalski takes up the bot's messages, RecordAutoRound counts each message once", func(t *testing.T) {
		thread := newThread()

		first, err := thread.RecordAutoRound("m1")
		require.NoError(t, err)
		again, err := thread.RecordAutoRound("m1")
		require.NoError(t, err)
		next, err := thread.RecordAutoRound("m2")
		require.NoError(t, err)

		assert.True(t, first)
		assert.False(t, again)
		assert.True(t, next)
		assert.Equal(t, 2, thread.AutoRoundCount)
		assert.Equal(t, "m2", thread.LastTriageMessageID)
	})
	t.Run("when the task is delivered, Complete keeps the first delivery time and RecycleAt is that time plus the delay", func(t *testing.T) {
		thread := newThread()
		assert.True(t, thread.RecycleAt(time.Minute).IsZero())

		require.NoError(t, thread.Complete("", now))
		require.NoError(t, thread.Complete("", now.Add(time.Hour)))

		assert.Equal(t, model.ManagedThreadCompleted, thread.Status)
		assert.Equal(t, now, thread.CompletedAt)
		assert.Equal(t, now.Add(30*time.Minute), thread.RecycleAt(30*time.Minute))
		assert.True(t, thread.IsOpen())
	})
	t.Run("when the task closes twice, Close keeps the first reason and time", func(t *testing.T) {
		thread := newThread()

		assert.True(t, thread.Close(" done ", now))
		assert.False(t, thread.Close("again", now.Add(time.Hour)))

		assert.Equal(t, model.ManagedThreadClosed, thread.Status)
		assert.Equal(t, "done", thread.CloseReason)
		assert.Equal(t, now, thread.ClosedAt)
	})
}

// TestHookSessionRunsTask covers:
// - when the task is bound to a session, only that session runs it
// - when the task is not bound yet, the task's bot in the task's thread runs it
// - when the task is closed or missing, no session runs it
func TestHookSessionRunsTask(t *testing.T) {
	t.Run("when the task is bound to a session, only that session runs it", func(t *testing.T) {
		thread := newThread()
		thread.SessionID = "s1"

		assert.True(t, model.HookSession{BotmuxSessionID: "s1"}.RunsTask(thread))
		assert.False(t, model.HookSession{BotmuxSessionID: "s2", RootMessageID: "om_root", BotAppID: "cli_worker"}.RunsTask(thread))
	})
	t.Run("when the task is not bound yet, the task's bot in the task's thread runs it", func(t *testing.T) {
		thread := newThread()

		assert.True(t, model.HookSession{BotmuxSessionID: "s1", RootMessageID: "om_root", BotAppID: "cli_worker"}.RunsTask(thread))
		assert.False(t, model.HookSession{BotmuxSessionID: "s1", RootMessageID: "om_root", BotAppID: "cli_other"}.RunsTask(thread))
		assert.False(t, model.HookSession{BotmuxSessionID: "s1", BotAppID: "cli_worker"}.RunsTask(thread))
	})
	t.Run("when the task is closed or missing, no session runs it", func(t *testing.T) {
		thread := newThread()
		thread.SessionID = "s1"
		thread.Close("", time.Now())

		assert.False(t, model.HookSession{BotmuxSessionID: "s1"}.RunsTask(thread))
		assert.False(t, model.HookSession{BotmuxSessionID: "s1"}.RunsTask(nil))
	})
}

// TestIsFullSessionID covers:
// - when the id is a whole UUID, it is a full session id
// - when the id is a prefix, all, stopped or empty, it is not
func TestIsFullSessionID(t *testing.T) {
	t.Run("when the id is a whole UUID, it is a full session id", func(t *testing.T) {
		assert.True(t, model.IsFullSessionID("11111111-2222-3333-4444-555555555555"))
	})
	t.Run("when the id is a prefix, all, stopped or empty, it is not", func(t *testing.T) {
		for _, id := range []string{"11111111", "all", "stopped", "", "11111111-2222-3333-4444-555555555555 "} {
			assert.False(t, model.IsFullSessionID(id), id)
		}
	})
}

// TestManagedThreadTriageTransitions covers:
// - when the user answered the bot in the thread, TakeHumanReply records the message, ends the rounds and takes the task back to active
// - when Kowalski needs nothing, MarkTriaged records the message and keeps the status
// - when Kowalski asks the user or the task is delivered, the task records the message it took up
// - when a delivered task is resumed, it is active and keeps when it was delivered, and a task that was not delivered stays as it is
// - when anything is sent to a delivered task, it goes back to work
// - when the session wrote after the delivery, HasMessageSince says so, and not for a message before it
// - when the user wrote in the thread, TakeUserWrote ends the rounds and the wait for the user, and says whether it changed anything
// - when two copies have the same status, rounds and message taken up, SameState says so, and not when one of them differs
// - when the task is closed, TakeHumanReply, MarkTriaged and Resume return ErrTaskClosed
func TestManagedThreadTriageTransitions(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	t.Run("when the user answered the bot in the thread, TakeHumanReply records the message, ends the rounds and takes the task back to active", func(t *testing.T) {
		for _, thread := range []*model.ManagedThread{
			{Status: model.ManagedThreadWaitingUser, AutoRoundCount: 2},
			{Status: model.ManagedThreadCompleted, AutoRoundCount: 2, CompletedAt: now},
		} {
			require.NoError(t, thread.TakeHumanReply("m1"))

			assert.Equal(t, model.ManagedThreadActive, thread.Status)
			assert.Zero(t, thread.AutoRoundCount)
			assert.Equal(t, "m1", thread.LastTriageMessageID)
		}
	})
	t.Run("when Kowalski needs nothing, MarkTriaged records the message and keeps the status", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadWaitingUser, AutoRoundCount: 1}

		require.NoError(t, thread.MarkTriaged("m1"))

		assert.Equal(t, model.ManagedThreadWaitingUser, thread.Status)
		assert.Equal(t, 1, thread.AutoRoundCount)
		assert.Equal(t, "m1", thread.LastTriageMessageID)
	})
	t.Run("when Kowalski asks the user or the task is delivered, the task records the message it took up", func(t *testing.T) {
		waiting := &model.ManagedThread{Status: model.ManagedThreadCompleted, CompletedAt: now}
		delivered := &model.ManagedThread{Status: model.ManagedThreadActive}

		require.NoError(t, waiting.WaitForUser("m1"))
		require.NoError(t, delivered.Complete("m2", now))

		assert.Equal(t, model.ManagedThreadWaitingUser, waiting.Status)
		assert.Equal(t, now, waiting.CompletedAt)
		assert.Equal(t, "m1", waiting.LastTriageMessageID)
		assert.Equal(t, "m2", delivered.LastTriageMessageID)
		assert.Equal(t, now, delivered.CompletedAt)
	})
	t.Run("when a delivered task is resumed, it is active and keeps when it was delivered, and a task that was not delivered stays as it is", func(t *testing.T) {
		delivered := &model.ManagedThread{Status: model.ManagedThreadCompleted, CompletedAt: now}
		waiting := &model.ManagedThread{Status: model.ManagedThreadWaitingUser}

		resumed, err := delivered.Resume()
		require.NoError(t, err)
		notResumed, err := waiting.Resume()
		require.NoError(t, err)

		assert.True(t, resumed)
		assert.Equal(t, model.ManagedThreadActive, delivered.Status)
		assert.Equal(t, now, delivered.CompletedAt)
		assert.False(t, notResumed)
		assert.Equal(t, model.ManagedThreadWaitingUser, waiting.Status)
	})
	t.Run("when anything is sent to a delivered task, it goes back to work", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadCompleted, CompletedAt: now}

		require.NoError(t, thread.RecordSend(model.SendContext))

		assert.Equal(t, model.ManagedThreadActive, thread.Status)
	})
	t.Run("when the session wrote after the delivery, HasMessageSince says so, and not for a message before it", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadCompleted, CompletedAt: now}

		assert.True(t, thread.HasMessageSince(&model.Message{At: now.Add(time.Second)}))
		assert.False(t, thread.HasMessageSince(&model.Message{At: now.Add(-time.Second)}))
		assert.False(t, thread.HasMessageSince(nil))
	})
	t.Run("when the user wrote in the thread, TakeUserWrote ends the rounds and the wait for the user, and says whether it changed anything", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadWaitingUser, AutoRoundCount: 2}

		assert.True(t, thread.TakeUserWrote())
		assert.Zero(t, thread.AutoRoundCount)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
		assert.False(t, thread.TakeUserWrote())
	})
	t.Run("when two copies have the same status, rounds and message taken up, SameState says so, and not when one of them differs", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadActive, AutoRoundCount: 1, LastTriageMessageID: "m1", UpdatedAt: now}
		same := *thread
		same.UpdatedAt = now.Add(time.Hour)

		assert.True(t, thread.SameState(&same))
		for _, change := range []func(*model.ManagedThread){
			func(t *model.ManagedThread) { t.Status = model.ManagedThreadWaitingUser },
			func(t *model.ManagedThread) { t.AutoRoundCount = 0 },
			func(t *model.ManagedThread) { t.LastTriageMessageID = "m2" },
		} {
			other := *thread
			change(&other)
			assert.False(t, thread.SameState(&other))
		}
	})
	t.Run("when the task is closed, TakeHumanReply, MarkTriaged and Resume return ErrTaskClosed", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadClosed}

		_, err := thread.Resume()

		assert.ErrorIs(t, thread.TakeHumanReply("m1"), model.ErrTaskClosed)
		assert.ErrorIs(t, thread.MarkTriaged("m1"), model.ErrTaskClosed)
		assert.ErrorIs(t, err, model.ErrTaskClosed)
	})
}

// TestManagedThreadReopen covers:
// - when a closed task is reopened, it is active again without its closing, its delivery or its rounds
// - when a delivered task is reopened, it is active again without its delivery, so neither the recycling nor the triage takes the old delivery for the new work
// - when the task is at work, Reopen leaves it as it is and returns false
// - when a reopening is read, Reopened says whether the task went back to work
func TestManagedThreadReopen(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	t.Run("when a closed task is reopened, it is active again without its closing, its delivery or its rounds", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadClosed, AutoRoundCount: 2, LastTriageMessageID: "m1",
			CompletedAt: now.Add(-2 * time.Hour), ClosedAt: now.Add(-time.Hour), CloseReason: model.AutoRecycleReason}

		reopened := thread.Reopen(now)

		assert.True(t, reopened)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
		assert.Zero(t, thread.AutoRoundCount)
		assert.Zero(t, thread.CompletedAt)
		assert.Zero(t, thread.ClosedAt)
		assert.Empty(t, thread.CloseReason)
		assert.Equal(t, now, thread.UpdatedAt)
		assert.Equal(t, "m1", thread.LastTriageMessageID, "the message taken up before stays taken up")
		assert.True(t, thread.RecycleAt(30*time.Minute).IsZero())
	})
	t.Run("when a delivered task is reopened, it is active again without its delivery, so neither the recycling nor the triage takes the old delivery for the new work", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadCompleted, AutoRoundCount: 1, CompletedAt: now.Add(-20 * time.Minute)}

		reopened := thread.Reopen(now)

		assert.True(t, reopened)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
		assert.Zero(t, thread.CompletedAt)
		assert.Zero(t, thread.AutoRoundCount)
		assert.False(t, thread.HasMessageSince(&model.Message{At: now}))
	})
	t.Run("when the task is at work, Reopen leaves it as it is and returns false", func(t *testing.T) {
		for _, status := range []model.ManagedThreadStatus{model.ManagedThreadActive, model.ManagedThreadWaitingUser} {
			thread := &model.ManagedThread{Status: status, AutoRoundCount: 2}

			reopened := thread.Reopen(now)

			assert.False(t, reopened, status)
			assert.Equal(t, status, thread.Status)
			assert.Equal(t, 2, thread.AutoRoundCount)
			assert.Zero(t, thread.UpdatedAt)
		}
	})
	t.Run("when a reopening is read, Reopened says whether the task went back to work", func(t *testing.T) {
		closed := &model.ManagedThread{Status: model.ManagedThreadClosed}
		active := &model.ManagedThread{Status: model.ManagedThreadActive}
		closedReopening := &model.TaskReopening{Thread: closed, From: closed.Status}
		activeReopening := &model.TaskReopening{Thread: active, From: active.Status}

		closed.Reopen(now)
		active.Reopen(now)

		assert.True(t, closedReopening.Reopened())
		assert.False(t, activeReopening.Reopened())
	})
}

// TestManagedThreadWorkerOf covers:
// - when the task's bot is among the profiles, returns its profile
// - when the task's bot left the profiles, returns the app id and the name the task stored
func TestManagedThreadWorkerOf(t *testing.T) {
	thread := &model.ManagedThread{WorkerBotAppID: "cli_claude", WorkerBotName: "Claude"}
	t.Run("when the task's bot is among the profiles, returns its profile", func(t *testing.T) {
		profile := &model.BotProfile{BotAppID: "cli_claude", Name: "Claude", OpenID: "ou_claude"}

		assert.Same(t, profile, thread.WorkerOf([]*model.BotProfile{{BotAppID: "cli_codex"}, profile}))
	})
	t.Run("when the task's bot left the profiles, returns the app id and the name the task stored", func(t *testing.T) {
		assert.Equal(t, &model.BotProfile{BotAppID: "cli_claude", Name: "Claude"}, thread.WorkerOf(nil))
	})
}
