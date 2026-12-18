package repo

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newStartedSessionRepo(t *testing.T) *repo_impl.StartedSessionRepoImpl {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.StartedSessionRepoImpl{DB: db, StartedSessionDao: &dal.StartedSessionDao{}}
}

// TestStartedSessionRepoImpl covers:
// - when sessions were saved, lists their ids in order
// - when a session is saved again, keeps the first record
// - when nothing was saved, lists no id
func TestStartedSessionRepoImpl(t *testing.T) {
	ctx := context.Background()
	startedAt := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)

	t.Run("when sessions were saved, lists their ids in order", func(t *testing.T) {
		r := newStartedSessionRepo(t)
		require.NoError(t, r.Save(ctx, &model.StartedSession{SessionID: "s-2", HeadlessID: "hl_2", StartedAt: startedAt}))
		require.NoError(t, r.Save(ctx, &model.StartedSession{SessionID: "s-1", HeadlessID: "hl_1", StartedAt: startedAt}))

		ids, err := r.ListSessionIDs(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"s-1", "s-2"}, ids)
	})
	t.Run("when a session is saved again, keeps the first record", func(t *testing.T) {
		r := newStartedSessionRepo(t)
		require.NoError(t, r.Save(ctx, &model.StartedSession{SessionID: "s-1", HeadlessID: "hl_1", StartedAt: startedAt}))

		require.NoError(t, r.Save(ctx, &model.StartedSession{SessionID: "s-1", HeadlessID: "hl_other", StartedAt: startedAt.Add(time.Hour)}))

		var rows []*dal.StartedSession
		require.NoError(t, r.DB.Find(&rows).Error)
		require.Len(t, rows, 1)
		assert.Equal(t, "hl_1", rows[0].HeadlessID)
		assert.True(t, rows[0].GmtCreated.Equal(startedAt))
	})
	t.Run("when nothing was saved, lists no id", func(t *testing.T) {
		ids, err := newStartedSessionRepo(t).ListSessionIDs(ctx)

		require.NoError(t, err)
		assert.Empty(t, ids)
	})
}
