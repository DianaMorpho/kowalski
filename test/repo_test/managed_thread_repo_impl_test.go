package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newManagedThreadRepo(t *testing.T) *repo_impl.ManagedThreadRepoImpl {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}}
}

func storeThread(t *testing.T, r *repo_impl.ManagedThreadRepoImpl, directionID int64, root string) *model.ManagedThread {
	t.Helper()
	thread := model.NewManagedThread(
		&model.Direction{ID: directionID},
		&model.TaskStart{Title: "补单测 " + root, Goal: "覆盖关闭路径"},
		&model.BotProfile{BotAppID: "cli_worker", Name: "Claude"},
		"oc_work",
		&model.ThreadStart{RootMessageID: root},
	)
	require.NoError(t, r.Create(context.Background(), thread))
	return thread
}

// TestManagedThreadRepoImpl covers:
// - when a task is created, sets its id, and Get, GetByThreadRootID return it as stored
// - when a task already has the thread, Create returns ErrExists
// - when the task changes, SaveClaim stores the session and the link, SaveState the status, the rounds and the closing, and both leave the task itself as created
// - when the task already has a session, SaveClaim keeps it and returns false
// - when the stored task is closed, SaveState keeps it closed and returns ErrTaskClosed, so a stale write does not open it again
// - when the task does not exist, Get, GetByThreadRootID, GetBySessionID, SaveClaim and SaveState return ErrNotFound
// - when tasks share a session, GetBySessionID returns the newest
// - when the query names a direction, statuses or unclaimed tasks, List returns those, newest first
func TestManagedThreadRepoImpl(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	t.Run("when a task is created, sets its id, and Get, GetByThreadRootID return it as stored", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := storeThread(t, r, 3, "om_root")

		byID, err := r.Get(ctx, thread.ID)
		require.NoError(t, err)
		byRoot, err := r.GetByThreadRootID(ctx, "om_root")
		require.NoError(t, err)

		assert.Equal(t, int64(1), thread.ID)
		for _, stored := range []*model.ManagedThread{byID, byRoot} {
			assert.Equal(t, int64(3), stored.DirectionID)
			assert.Equal(t, "oc_work", stored.ChatID)
			assert.Equal(t, "cli_worker", stored.WorkerBotAppID)
			assert.Equal(t, "Claude", stored.WorkerBotName)
			assert.Equal(t, "补单测 om_root", stored.TaskTitle)
			assert.Equal(t, "覆盖关闭路径", stored.TaskGoal)
			assert.Equal(t, model.ManagedThreadActive, stored.Status)
			assert.True(t, stored.CompletedAt.IsZero())
			assert.True(t, stored.ClosedAt.IsZero())
		}
	})
	t.Run("when a task already has the thread, Create returns ErrExists", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		storeThread(t, r, 3, "om_root")

		err := r.Create(ctx, &model.ManagedThread{ThreadRootID: "om_root", Status: model.ManagedThreadActive})

		assert.ErrorIs(t, err, model.ErrExists)
	})
	t.Run("when the task changes, SaveClaim stores the session and the link, SaveState the status, the rounds and the closing, and both leave the task itself as created", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := storeThread(t, r, 3, "om_root")
		thread.SessionID, thread.ThreadID, thread.ThreadLink = "s1", "omt_1", "https://chat.example.com/t"
		_, err := thread.RecordAutoRound("m1")
		require.NoError(t, err)
		require.NoError(t, thread.Complete("", now))
		thread.Close("done", now.Add(time.Hour))
		thread.TaskTitle, thread.DirectionID = "changed", 9

		claimed, err := r.SaveClaim(ctx, thread)
		require.NoError(t, err)
		require.True(t, claimed)
		require.NoError(t, r.SaveState(ctx, thread))

		stored, err := r.Get(ctx, thread.ID)
		require.NoError(t, err)
		assert.Equal(t, "s1", stored.SessionID)
		assert.Equal(t, "omt_1", stored.ThreadID)
		assert.Equal(t, "https://chat.example.com/t", stored.ThreadLink)
		assert.Equal(t, 1, stored.AutoRoundCount)
		assert.Equal(t, "m1", stored.LastTriageMessageID)
		assert.Equal(t, model.ManagedThreadClosed, stored.Status)
		assert.True(t, stored.CompletedAt.Equal(now))
		assert.True(t, stored.ClosedAt.Equal(now.Add(time.Hour)))
		assert.Equal(t, "done", stored.CloseReason)
		assert.Equal(t, "补单测 om_root", stored.TaskTitle)
		assert.Equal(t, int64(3), stored.DirectionID)
	})
	t.Run("when the task already has a session, SaveClaim keeps it and returns false", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := storeThread(t, r, 3, "om_root")
		thread.SessionID = "s1"
		_, err := r.SaveClaim(ctx, thread)
		require.NoError(t, err)

		thread.SessionID = "s2"
		claimed, err := r.SaveClaim(ctx, thread)

		require.NoError(t, err)
		assert.False(t, claimed)
		stored, err := r.Get(ctx, thread.ID)
		require.NoError(t, err)
		assert.Equal(t, "s1", stored.SessionID)
	})
	t.Run("when the stored task is closed, SaveState keeps it closed and returns ErrTaskClosed, so a stale write does not open it again", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := storeThread(t, r, 3, "om_root")
		stale := *thread
		thread.Close("done", now)
		require.NoError(t, r.SaveState(ctx, thread))

		stale.AutoRoundCount = 5
		err := r.SaveState(ctx, &stale)

		assert.ErrorIs(t, err, model.ErrTaskClosed)
		stored, err := r.Get(ctx, thread.ID)
		require.NoError(t, err)
		assert.Equal(t, model.ManagedThreadClosed, stored.Status)
		assert.Zero(t, stored.AutoRoundCount)
	})
	t.Run("when the task does not exist, Get, GetByThreadRootID, GetBySessionID, SaveClaim and SaveState return ErrNotFound", func(t *testing.T) {
		r := newManagedThreadRepo(t)

		_, err := r.Get(ctx, 7)
		assert.ErrorIs(t, err, model.ErrNotFound)
		_, err = r.GetByThreadRootID(ctx, "om_none")
		assert.ErrorIs(t, err, model.ErrNotFound)
		_, err = r.GetBySessionID(ctx, "s-none")
		assert.ErrorIs(t, err, model.ErrNotFound)
		_, err = r.SaveClaim(ctx, &model.ManagedThread{ID: 7})
		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.ErrorIs(t, r.SaveState(ctx, &model.ManagedThread{ID: 7}), model.ErrNotFound)
	})
	t.Run("when tasks share a session, GetBySessionID returns the newest", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		for _, root := range []string{"om_a", "om_b"} {
			thread := storeThread(t, r, 3, root)
			thread.SessionID = "s1"
			_, err := r.SaveClaim(ctx, thread)
			require.NoError(t, err)
		}

		stored, err := r.GetBySessionID(ctx, "s1")

		require.NoError(t, err)
		assert.Equal(t, "om_b", stored.ThreadRootID)
	})
	t.Run("when the query names a direction, statuses or unclaimed tasks, List returns those, newest first", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		storeThread(t, r, 1, "om_a")
		claimed := storeThread(t, r, 1, "om_b")
		claimed.SessionID = "s1"
		_, err := r.SaveClaim(ctx, claimed)
		require.NoError(t, err)
		closed := storeThread(t, r, 1, "om_c")
		closed.Close("", now)
		require.NoError(t, r.SaveState(ctx, closed))
		storeThread(t, r, 2, "om_d")
		roots := func(query *model.ManagedThreadQuery) []string {
			threads, err := r.List(ctx, query)
			require.NoError(t, err)
			var list []string
			for _, thread := range threads {
				list = append(list, thread.ThreadRootID)
			}
			return list
		}

		assert.Equal(t, []string{"om_d", "om_c", "om_b", "om_a"}, roots(&model.ManagedThreadQuery{}))
		assert.Equal(t, []string{"om_b", "om_a"}, roots(&model.ManagedThreadQuery{DirectionID: 1, Statuses: model.OpenManagedThreadStatuses()}))
		assert.Equal(t, []string{"om_d", "om_a"}, roots(&model.ManagedThreadQuery{Statuses: model.OpenManagedThreadStatuses(), Unclaimed: true}))
		assert.Equal(t, []string{"om_c"}, roots(&model.ManagedThreadQuery{Statuses: []model.ManagedThreadStatus{model.ManagedThreadClosed}}))
	})
}

// TestManagedThreadRepoImplSaveReopened covers:
// - when a closed task is reopened, stores it as active without its closing and its delivery, and leaves the task itself and its session as they were
// - when the stored task no longer has the status it was read with, as when another kow reopened or closed it, stores nothing and returns ErrTaskChanged
// - when the task does not exist, returns ErrNotFound
func TestManagedThreadRepoImplSaveReopened(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	closedTask := func(t *testing.T, r *repo_impl.ManagedThreadRepoImpl) *model.ManagedThread {
		t.Helper()
		thread := storeThread(t, r, 3, "om_root")
		thread.SessionID = "11111111-2222-3333-4444-555555555555"
		_, err := r.SaveClaim(ctx, thread)
		require.NoError(t, err)
		require.NoError(t, thread.Complete("m1", now.Add(-2*time.Hour)))
		require.True(t, thread.Close(model.AutoRecycleReason, now.Add(-time.Hour)))
		require.NoError(t, r.SaveState(ctx, thread))
		return thread
	}
	t.Run("when a closed task is reopened, stores it as active without its closing and its delivery, and leaves the task itself and its session as they were", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := closedTask(t, r)
		require.True(t, thread.Reopen(now))

		require.NoError(t, r.SaveReopened(ctx, thread, model.ManagedThreadClosed))

		stored, err := r.Get(ctx, thread.ID)
		require.NoError(t, err)
		assert.Equal(t, model.ManagedThreadActive, stored.Status)
		assert.Zero(t, stored.ClosedAt)
		assert.Zero(t, stored.CompletedAt)
		assert.Empty(t, stored.CloseReason)
		assert.Equal(t, "m1", stored.LastTriageMessageID)
		assert.Equal(t, "11111111-2222-3333-4444-555555555555", stored.SessionID)
		assert.Equal(t, "补单测 om_root", stored.TaskTitle)
		assert.True(t, now.Equal(stored.UpdatedAt))
	})
	t.Run("when the stored task no longer has the status it was read with, as when another kow reopened or closed it, stores nothing and returns ErrTaskChanged", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := closedTask(t, r)
		stale := *thread
		require.True(t, thread.Reopen(now))
		require.NoError(t, r.SaveReopened(ctx, thread, model.ManagedThreadClosed))
		require.True(t, stale.Reopen(now.Add(time.Minute)))
		stale.AutoRoundCount = 5

		err := r.SaveReopened(ctx, &stale, model.ManagedThreadClosed)

		assert.ErrorIs(t, err, model.ErrTaskChanged)
		stored, getErr := r.Get(ctx, thread.ID)
		require.NoError(t, getErr)
		assert.Zero(t, stored.AutoRoundCount)
	})
	t.Run("when the task does not exist, returns ErrNotFound", func(t *testing.T) {
		r := newManagedThreadRepo(t)

		err := r.SaveReopened(ctx, &model.ManagedThread{ID: 9, Status: model.ManagedThreadActive}, model.ManagedThreadClosed)

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestBotProfileRepoImpl covers:
// - when bot_profiles.json lists bots, List returns them with the spaces around their values trimmed
// - when bot_profiles.json does not exist, List returns no profiles
func TestBotProfileRepoImpl(t *testing.T) {
	ctx := context.Background()
	t.Run("when bot_profiles.json lists bots, List returns them with the spaces around their values trimmed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "bot_profiles.json")
		require.NoError(t, os.WriteFile(path, []byte(`[{"bot_app_id":" cli_a ","name":" Claude ","strengths":["coding"]}]`), 0o600))
		r := &repo_impl.BotProfileRepoImpl{BotProfilesDao: &dal.BotProfilesDao{Path: path}}

		profiles, err := r.List(ctx)

		require.NoError(t, err)
		assert.Equal(t, []*model.BotProfile{{BotAppID: "cli_a", Name: "Claude", Strengths: []string{"coding"}}}, profiles)
	})
	t.Run("when bot_profiles.json does not exist, List returns no profiles", func(t *testing.T) {
		r := &repo_impl.BotProfileRepoImpl{BotProfilesDao: &dal.BotProfilesDao{Path: filepath.Join(t.TempDir(), "bot_profiles.json")}}

		profiles, err := r.List(ctx)

		require.NoError(t, err)
		assert.Empty(t, profiles)
	})
}
