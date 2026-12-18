package repo

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newTestRepo(t *testing.T) (*repo_impl.DirectionRepoImpl, *gorm.DB) {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.DirectionRepoImpl{DB: db, DirectionDao: &dal.DirectionDao{}}, db
}

func createDirection(t *testing.T, r *repo_impl.DirectionRepoImpl, name string, sessionIDs ...string) *model.Direction {
	t.Helper()
	d, err := model.NewDirection(name, "about "+name)
	require.NoError(t, err)
	d.Assign(sessionIDs...)
	require.NoError(t, r.Create(context.Background(), d))
	return d
}

// TestDirectionRepoImplCreate covers:
// - when the name is new, stores the direction with its sessions and sets the id
// - when the name already exists, returns ErrExists and keeps the stored sessions
func TestDirectionRepoImplCreate(t *testing.T) {
	ctx := context.Background()

	t.Run("when the name is new, stores the direction with its sessions and sets the id", func(t *testing.T) {
		r, _ := newTestRepo(t)

		d := createDirection(t, r, "billing", "sess-2", "sess-1")

		assert.NotZero(t, d.ID)
		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		assert.Equal(t, d.ID, got.ID)
		assert.Equal(t, "about billing", got.Description)
		assert.Equal(t, []string{"sess-1", "sess-2"}, got.SessionIDs)
		assert.True(t, d.CreatedAt.Equal(got.CreatedAt))
		assert.True(t, d.UpdatedAt.Equal(got.UpdatedAt))
	})
	t.Run("when the name already exists, returns ErrExists and keeps the stored sessions", func(t *testing.T) {
		r, _ := newTestRepo(t)
		createDirection(t, r, "billing", "sess-1")
		duplicate, err := model.NewDirection("billing", "")
		require.NoError(t, err)
		duplicate.Assign("sess-9")

		err = r.Create(ctx, duplicate)

		assert.ErrorIs(t, err, model.ErrExists)
		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		assert.Equal(t, []string{"sess-1"}, got.SessionIDs)
	})
}

// TestDirectionRepoImplTransaction covers:
// - when f succeeds, keeps what f stored
// - when f returns an error, returns it and keeps nothing f stored
func TestDirectionRepoImplTransaction(t *testing.T) {
	ctx := context.Background()

	t.Run("when f succeeds, keeps what f stored", func(t *testing.T) {
		r, _ := newTestRepo(t)

		err := r.Transaction(ctx, func(tx repo.DirectionRepo) error {
			d, err := model.NewDirection("billing", "")
			require.NoError(t, err)
			return tx.Create(ctx, d)
		})

		require.NoError(t, err)
		_, err = r.GetByName(ctx, "billing")
		assert.NoError(t, err)
	})
	t.Run("when f returns an error, returns it and keeps nothing f stored", func(t *testing.T) {
		r, _ := newTestRepo(t)
		existing := createDirection(t, r, "infra", "sess-1")
		errLater := errors.New("later step failed")

		err := r.Transaction(ctx, func(tx repo.DirectionRepo) error {
			d, err := model.NewDirection("billing", "")
			require.NoError(t, err)
			require.NoError(t, tx.Create(ctx, d))
			existing.Unassign("sess-1")
			require.NoError(t, tx.Update(ctx, existing))
			return errLater
		})

		assert.ErrorIs(t, err, errLater)
		_, err = r.GetByName(ctx, "billing")
		assert.ErrorIs(t, err, model.ErrNotFound)
		got, err := r.GetByName(ctx, "infra")
		require.NoError(t, err)
		assert.Equal(t, []string{"sess-1"}, got.SessionIDs)
	})
}

// TestDirectionRepoImplUpdate covers:
// - when name, description and sessions changed, stores all of them
// - when the new name belongs to another direction, returns ErrExists and keeps the stored data
// - when the direction does not exist, returns ErrNotFound
// - when the notes were stored meanwhile, keeps them
// - when several directions are given, stores the sessions moved between them
// - when a session would be in two directions, returns an error and stores none of the directions
func TestDirectionRepoImplUpdate(t *testing.T) {
	ctx := context.Background()

	t.Run("when name, description and sessions changed, stores all of them", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing", "sess-1", "sess-2")
		require.NoError(t, d.Rename("payments"))
		d.Describe("new text")
		d.Unassign("sess-1")
		d.Assign("sess-3")

		require.NoError(t, r.Update(ctx, d))

		got, err := r.GetByName(ctx, "payments")
		require.NoError(t, err)
		assert.Equal(t, "new text", got.Description)
		assert.Equal(t, []string{"sess-2", "sess-3"}, got.SessionIDs)
		assert.True(t, d.UpdatedAt.Equal(got.UpdatedAt))
		_, err = r.GetByName(ctx, "billing")
		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when the new name belongs to another direction, returns ErrExists and keeps the stored data", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing", "sess-1")
		createDirection(t, r, "payments")
		require.NoError(t, d.Rename("payments"))
		d.Assign("sess-2")

		err := r.Update(ctx, d)

		assert.ErrorIs(t, err, model.ErrExists)
		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		assert.Equal(t, []string{"sess-1"}, got.SessionIDs)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d, err := model.NewDirection("billing", "")
		require.NoError(t, err)
		d.ID = 99

		err = r.Update(ctx, d)

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when the notes were stored meanwhile, keeps them", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing", "sess-1")
		meanwhile, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		meanwhile.AssignNotesFile("billing")
		meanwhile.RecordNotesWritten([]*model.Message{{SessionID: "sess-1", ID: "m1", At: time.UnixMilli(5000)}})
		require.NoError(t, r.UpdateNotesState(ctx, meanwhile))
		d.Describe("new text")

		require.NoError(t, r.Update(ctx, d))

		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		assert.Equal(t, "new text", got.Description)
		assert.Equal(t, "billing", got.NotesFile)
		assert.True(t, got.NotesCoveredUntil.At.Equal(time.UnixMilli(5000)))
		assert.Equal(t, []string{"sess-1", "m1"}, []string{got.NotesCoveredUntil.SessionID, got.NotesCoveredUntil.MessageID})
	})
	t.Run("when several directions are given, stores the sessions moved between them", func(t *testing.T) {
		r, _ := newTestRepo(t)
		billing := createDirection(t, r, "billing", "sess-1", "sess-2")
		payments := createDirection(t, r, "payments")
		billing.Unassign("sess-1")
		payments.Assign("sess-1")

		require.NoError(t, r.Update(ctx, payments, billing))

		got, err := r.List(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{"sess-2"}, got[0].SessionIDs)
		assert.Equal(t, []string{"sess-1"}, got[1].SessionIDs)
	})
	t.Run("when a session would be in two directions, returns an error and stores none of the directions", func(t *testing.T) {
		r, _ := newTestRepo(t)
		billing := createDirection(t, r, "billing", "sess-1")
		payments := createDirection(t, r, "payments")
		billing.Describe("new text")
		payments.Assign("sess-1")

		err := r.Update(ctx, billing, payments)

		assert.ErrorContains(t, err, "UNIQUE constraint failed")
		got, err := r.List(ctx)
		require.NoError(t, err)
		assert.Equal(t, "about billing", got[0].Description)
		assert.Equal(t, []string{"sess-1"}, got[0].SessionIDs)
		assert.Equal(t, []string{}, got[1].SessionIDs)
	})
}

// TestDirectionRepoImplUpdateNotesState covers:
// - when the notes were written, stores the notes file and the covered position
// - when the name, description or sessions changed meanwhile, keeps them
// - when the direction does not exist, returns ErrNotFound
func TestDirectionRepoImplUpdateNotesState(t *testing.T) {
	ctx := context.Background()

	t.Run("when the notes were written, stores the notes file and the covered position", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing")
		d.AssignNotesFile("billing")
		d.RecordNotesWritten([]*model.Message{{SessionID: "sess-1", ID: "m1", At: time.UnixMilli(5000)}})

		require.NoError(t, r.UpdateNotesState(ctx, d))

		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		assert.Equal(t, "billing", got.NotesFile)
		assert.True(t, got.NotesCoveredUntil.At.Equal(time.UnixMilli(5000)))
		assert.Equal(t, []string{"sess-1", "m1"}, []string{got.NotesCoveredUntil.SessionID, got.NotesCoveredUntil.MessageID})
	})
	t.Run("when the name, description or sessions changed meanwhile, keeps them", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing", "sess-1")
		meanwhile, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		require.NoError(t, meanwhile.Rename("payments"))
		meanwhile.Describe("new text")
		meanwhile.Assign("sess-2")
		require.NoError(t, r.Update(ctx, meanwhile))
		d.AssignNotesFile("billing")
		d.RecordNotesWritten([]*model.Message{{SessionID: "sess-1", ID: "m1", At: time.UnixMilli(5000)}})

		require.NoError(t, r.UpdateNotesState(ctx, d))

		got, err := r.GetByName(ctx, "payments")
		require.NoError(t, err)
		assert.Equal(t, "new text", got.Description)
		assert.Equal(t, []string{"sess-1", "sess-2"}, got.SessionIDs)
		assert.Equal(t, "billing", got.NotesFile)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d, err := model.NewDirection("billing", "")
		require.NoError(t, err)
		d.ID = 99

		err = r.UpdateNotesState(ctx, d)

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionRepoImplDelete covers:
// - when the direction exists, removes it and its session rows
// - when the direction does not exist, returns ErrNotFound
func TestDirectionRepoImplDelete(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, removes it and its session rows", func(t *testing.T) {
		r, db := newTestRepo(t)
		d := createDirection(t, r, "billing", "sess-1")
		other := createDirection(t, r, "payments", "sess-2")

		require.NoError(t, r.Delete(ctx, d))

		_, err := r.GetByName(ctx, "billing")
		assert.ErrorIs(t, err, model.ErrNotFound)
		var rows []*dal.DirectionSession
		require.NoError(t, db.Find(&rows).Error)
		require.Len(t, rows, 1)
		assert.Equal(t, other.ID, rows[0].DirectionID)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestRepo(t)

		err := r.Delete(ctx, &model.Direction{ID: 99, Name: "billing"})

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionRepoImplGetByName covers:
// - when the direction exists, returns it with sorted session ids
// - when the direction does not exist, returns ErrNotFound
func TestDirectionRepoImplGetByName(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, returns it with sorted session ids", func(t *testing.T) {
		r, _ := newTestRepo(t)
		createDirection(t, r, "billing", "sess-3", "sess-1")

		got, err := r.GetByName(ctx, "billing")

		require.NoError(t, err)
		assert.Equal(t, []string{"sess-1", "sess-3"}, got.SessionIDs)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		r, _ := newTestRepo(t)

		_, err := r.GetByName(ctx, "billing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionRepoImplList covers:
// - when directions exist, returns them ordered by name with their sessions
// - when there is no direction, returns an empty list
func TestDirectionRepoImplList(t *testing.T) {
	ctx := context.Background()

	t.Run("when directions exist, returns them ordered by name with their sessions", func(t *testing.T) {
		r, _ := newTestRepo(t)
		createDirection(t, r, "payments", "sess-3")
		createDirection(t, r, "billing", "sess-1", "sess-2")
		createDirection(t, r, "audit")

		got, err := r.List(ctx)

		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, "audit", got[0].Name)
		assert.Equal(t, []string{}, got[0].SessionIDs)
		assert.Equal(t, []string{"sess-1", "sess-2"}, got[1].SessionIDs)
		assert.Equal(t, []string{"sess-3"}, got[2].SessionIDs)
	})
	t.Run("when there is no direction, returns an empty list", func(t *testing.T) {
		r, _ := newTestRepo(t)

		got, err := r.List(ctx)

		require.NoError(t, err)
		assert.Equal(t, []*model.Direction{}, got)
	})
}

// TestDirectionRepoImplListBySessions covers:
// - when the sessions are in several directions, returns those directions ordered by name
// - when no direction has the sessions, returns an empty list
func TestDirectionRepoImplListBySessions(t *testing.T) {
	ctx := context.Background()

	t.Run("when the sessions are in several directions, returns those directions ordered by name", func(t *testing.T) {
		r, _ := newTestRepo(t)
		createDirection(t, r, "payments", "sess-1")
		createDirection(t, r, "billing", "sess-2", "sess-3")
		createDirection(t, r, "audit", "sess-4")

		got, err := r.ListBySessions(ctx, "sess-1", "sess-2")

		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "billing", got[0].Name)
		assert.Equal(t, []string{"sess-2", "sess-3"}, got[0].SessionIDs)
		assert.Equal(t, "payments", got[1].Name)
	})
	t.Run("when no direction has the sessions, returns an empty list", func(t *testing.T) {
		r, _ := newTestRepo(t)
		createDirection(t, r, "billing", "sess-1")

		got, err := r.ListBySessions(ctx, "sess-9")

		require.NoError(t, err)
		assert.Equal(t, []*model.Direction{}, got)
	})
}
