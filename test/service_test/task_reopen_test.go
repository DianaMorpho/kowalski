package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// closedTask is task 1, whose session botmux ran, closed by the auto recycling after its delivery.
func closedTask(t *testing.T, f *taskFixture) *model.ManagedThread {
	t.Helper()
	ctx := context.Background()
	f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
	thread := startedTask(t, f)
	thread.SessionID = workerSessionID
	require.NoError(t, thread.Complete("m1", f.service.Now()))
	require.NoError(t, f.threads.SaveState(ctx, thread))
	_, err := f.service.Close(ctx, "1", model.AutoRecycleReason)
	require.NoError(t, err)
	f.events.events, f.recycler.closed = nil, nil
	return thread
}

// TestTaskServiceImplReopen covers:
// - when the task is closed, resumes its session with botmux, then takes it back to active without its closing, its delivery or its rounds, and tells the dashboard
// - when botmux has no closed session with the task's id, still takes the task back to work and says the session was not resumed
// - when the task was delivered, takes it back to work without calling botmux
// - when the task is at work, leaves it as it is and calls no botmux
// - when botmux fails to resume the session, returns its error and leaves the task closed
// - when another kow reopened the task meanwhile, returns ErrTaskChanged
// - when no task matches, returns ErrNotFound
func TestTaskServiceImplReopen(t *testing.T) {
	ctx := context.Background()
	t.Run("when the task is closed, resumes its session with botmux, then takes it back to active without its closing, its delivery or its rounds, and tells the dashboard", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)

		reopening, err := f.service.Reopen(ctx, workerSessionID)

		require.NoError(t, err)
		assert.Equal(t, []string{workerSessionID}, f.recycler.resumed)
		assert.True(t, reopening.Reopened())
		assert.True(t, reopening.SessionResumed)
		assert.Equal(t, model.ManagedThreadClosed, reopening.From)
		stored := f.threads.stored[0]
		assert.Equal(t, model.ManagedThreadActive, stored.Status)
		assert.Zero(t, stored.ClosedAt)
		assert.Zero(t, stored.CompletedAt)
		assert.Empty(t, stored.CloseReason)
		assert.Equal(t, []model.EventType{model.EventTasksUpdated}, f.events.types())
		assert.Empty(t, f.messenger.posts, "reopening posts nothing; the next message wakes the bot")
	})
	t.Run("when botmux has no closed session with the task's id, still takes the task back to work and says the session was not resumed", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)
		f.recycler.resumable = false

		reopening, err := f.service.Reopen(ctx, "1")

		require.NoError(t, err)
		assert.True(t, reopening.Reopened())
		assert.False(t, reopening.SessionResumed)
		assert.Equal(t, model.ManagedThreadActive, f.threads.stored[0].Status)
	})
	t.Run("when the task was delivered, takes it back to work without calling botmux", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		thread := startedTask(t, f)
		require.NoError(t, thread.Complete("m1", f.service.Now()))
		require.NoError(t, f.threads.SaveState(ctx, thread))

		reopening, err := f.service.Reopen(ctx, threadRoot)

		require.NoError(t, err)
		assert.True(t, reopening.Reopened())
		assert.Empty(t, f.recycler.resumed)
		assert.Equal(t, model.ManagedThreadActive, f.threads.stored[0].Status)
		assert.Zero(t, f.threads.stored[0].CompletedAt)
	})
	t.Run("when the task is at work, leaves it as it is and calls no botmux", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		thread := startedTask(t, f)
		require.NoError(t, thread.WaitForUser("m1"))
		require.NoError(t, f.threads.SaveState(ctx, thread))

		reopening, err := f.service.Reopen(ctx, "1")

		require.NoError(t, err)
		assert.False(t, reopening.Reopened())
		assert.Equal(t, model.ManagedThreadWaitingUser, reopening.Thread.Status)
		assert.Empty(t, f.recycler.resumed)
		assert.Empty(t, f.events.types())
	})
	t.Run("when botmux fails to resume the session, returns its error and leaves the task closed", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)
		f.recycler.resumeErr = fmt.Errorf("%w: a new session holds the thread", model.ErrBotmuxCallFailed)

		_, err := f.service.Reopen(ctx, "1")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.Equal(t, model.ManagedThreadClosed, f.threads.stored[0].Status)
		assert.Empty(t, f.events.types())
	})
	t.Run("when another kow reopened the task meanwhile, returns ErrTaskChanged", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)
		f.service.ManagedThreadRepo = &reopeningRepo{fakeManagedThreadRepo: f.threads}

		_, err := f.service.Reopen(ctx, "1")

		assert.ErrorIs(t, err, model.ErrTaskChanged)
	})
	t.Run("when no task matches, returns ErrNotFound", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())

		_, err := f.service.Reopen(ctx, "om_unknown")

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.Empty(t, f.recycler.resumed)
	})
}

// reopeningRepo reopens the stored task after it was read, as another kow would.
type reopeningRepo struct {
	*fakeManagedThreadRepo
}

func (r *reopeningRepo) Get(ctx context.Context, id int64) (*model.ManagedThread, error) {
	thread, err := r.fakeManagedThreadRepo.Get(ctx, id)
	r.stored[0].Status = model.ManagedThreadActive
	return thread, err
}

// TestTaskServiceImplSendReopen covers:
// - when a message to a closed task asks to reopen it, resumes its session and takes it back to work, then posts the message and says what it reopened
// - when a message to an open task asks to reopen it, posts it without calling botmux and says nothing was reopened
// - when a message to a closed task does not ask to reopen it, returns ErrTaskClosed and neither resumes nor posts
// - when botmux fails to resume the session, posts nothing and leaves the task closed
func TestTaskServiceImplSendReopen(t *testing.T) {
	ctx := context.Background()
	t.Run("when a message to a closed task asks to reopen it, resumes its session and takes it back to work, then posts the message and says what it reopened", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)

		sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "接着把 US 也刷一遍", Reopen: true})

		require.NoError(t, err)
		assert.Equal(t, []string{workerSessionID}, f.recycler.resumed)
		require.NotNil(t, sent.Reopening)
		assert.True(t, sent.Reopening.Reopened())
		assert.True(t, sent.Reopening.SessionResumed)
		require.Len(t, f.messenger.posts, 1)
		assert.Equal(t, "【用户回复】\n接着把 US 也刷一遍", f.messenger.posts[0].Text)
		assert.Equal(t, threadRoot, f.messenger.posts[0].RootMessageID)
		assert.Equal(t, model.ManagedThreadActive, sent.Thread.Status)
		assert.Equal(t, model.ManagedThreadActive, f.threads.stored[0].Status)
	})
	t.Run("when a message to an open task asks to reopen it, posts it without calling botmux and says nothing was reopened", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)

		sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendContext, Text: "背景", Reopen: true})

		require.NoError(t, err)
		assert.False(t, sent.Reopening.Reopened())
		assert.Empty(t, f.recycler.resumed)
		assert.Len(t, f.messenger.posts, 1)
	})
	t.Run("when a message to a closed task does not ask to reopen it, returns ErrTaskClosed and neither resumes nor posts", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)

		_, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "还有一件事"})

		assert.ErrorIs(t, err, model.ErrTaskClosed)
		assert.Empty(t, f.recycler.resumed)
		assert.Empty(t, f.messenger.posts)
	})
	t.Run("when botmux fails to resume the session, posts nothing and leaves the task closed", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		closedTask(t, f)
		f.recycler.resumeErr = fmt.Errorf("%w: daemon offline", model.ErrBotmuxCallFailed)

		_, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "接着做", Reopen: true})

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.Empty(t, f.messenger.posts)
		assert.Equal(t, model.ManagedThreadClosed, f.threads.stored[0].Status)
	})
}
