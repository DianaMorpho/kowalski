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

func newTestClassifyCursorRepo(t *testing.T) *repo_impl.ClassifyCursorRepoImpl {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.ClassifyCursorRepoImpl{DB: db, ClassifyCursorDao: &dal.ClassifyCursorDao{}}
}

func newClassifyCursor(sessionID, messageID string, second int64) *model.ClassifyCursor {
	at := time.Unix(second, 0).In(time.FixedZone("PST", -8*3600))
	return &model.ClassifyCursor{
		SessionID: sessionID,
		SeenUntil: model.MessagePosition{At: at, SessionID: sessionID, MessageID: messageID},
		TriedAt:   at,
	}
}

// TestClassifyCursorRepoImpl covers:
// - when cursors are saved, lists them back in UTC for the asked sessions only
// - when a session's cursor is saved again, replaces it
// - when a cursor points before every message, lists it back with a zero time
// - when no session or no cursor is asked for, returns an empty list
func TestClassifyCursorRepoImpl(t *testing.T) {
	ctx := context.Background()

	t.Run("when cursors are saved, lists them back in UTC for the asked sessions only", func(t *testing.T) {
		r := newTestClassifyCursorRepo(t)
		require.NoError(t, r.Save(ctx, newClassifyCursor("s1", "m1", 100), newClassifyCursor("s2", "m2", 200)))

		cursors, err := r.ListBySessions(ctx, "s1", "s9")

		require.NoError(t, err)
		require.Len(t, cursors, 1)
		assert.Equal(t, model.MessagePosition{At: time.Unix(100, 0).UTC(), SessionID: "s1", MessageID: "m1"}, cursors[0].SeenUntil)
		assert.Equal(t, time.Unix(100, 0).UTC(), cursors[0].TriedAt)
	})
	t.Run("when a session's cursor is saved again, replaces it", func(t *testing.T) {
		r := newTestClassifyCursorRepo(t)
		require.NoError(t, r.Save(ctx, newClassifyCursor("s1", "m1", 100)))
		require.NoError(t, r.Save(ctx, newClassifyCursor("s1", "m5", 500)))

		cursors, err := r.ListBySessions(ctx, "s1")

		require.NoError(t, err)
		require.Len(t, cursors, 1)
		assert.Equal(t, "m5", cursors[0].SeenUntil.MessageID)
	})
	t.Run("when a cursor points before every message, lists it back with a zero time", func(t *testing.T) {
		r := newTestClassifyCursorRepo(t)
		require.NoError(t, r.Save(ctx, &model.ClassifyCursor{SessionID: "s1", TriedAt: time.Unix(100, 0)}))

		cursors, err := r.ListBySessions(ctx, "s1")

		require.NoError(t, err)
		require.Len(t, cursors, 1)
		assert.True(t, cursors[0].SeenUntil.At.IsZero())
		assert.Empty(t, cursors[0].SeenUntil.MessageID)
	})
	t.Run("when no session or no cursor is asked for, returns an empty list", func(t *testing.T) {
		r := newTestClassifyCursorRepo(t)
		require.NoError(t, r.Save(ctx))

		cursors, err := r.ListBySessions(ctx)

		require.NoError(t, err)
		assert.NotNil(t, cursors)
		assert.Empty(t, cursors)
	})
}
