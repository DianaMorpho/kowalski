package service

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeDirectionRepo struct {
	stored    []*model.Direction
	nextID    int64
	changed   int
	updateErr error
}

func (r *fakeDirectionRepo) Create(ctx context.Context, direction *model.Direction) error {
	if _, err := r.GetByName(ctx, direction.Name); err == nil {
		return fmt.Errorf("direction %q: %w", direction.Name, model.ErrExists)
	}
	r.nextID++
	direction.ID = r.nextID
	r.stored = append(r.stored, cloneDirection(direction))
	r.changed++
	return nil
}

func (r *fakeDirectionRepo) Update(ctx context.Context, directions ...*model.Direction) error {
	for _, direction := range directions {
		err := r.updateStored(direction, func(stored *model.Direction) {
			stored.Name, stored.Description, stored.SessionIDs = direction.Name, direction.Description, slices.Clone(direction.SessionIDs)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *fakeDirectionRepo) UpdateNotesState(ctx context.Context, direction *model.Direction) error {
	return r.updateStored(direction, func(stored *model.Direction) {
		stored.NotesFile, stored.NotesCoveredUntil = direction.NotesFile, direction.NotesCoveredUntil
	})
}

func (r *fakeDirectionRepo) updateStored(direction *model.Direction, copyFields func(stored *model.Direction)) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	i := slices.IndexFunc(r.stored, func(d *model.Direction) bool { return d.ID == direction.ID })
	if i < 0 {
		return model.ErrNotFound
	}
	copyFields(r.stored[i])
	r.stored[i].UpdatedAt = direction.UpdatedAt
	r.changed++
	return nil
}

func (r *fakeDirectionRepo) Transaction(ctx context.Context, f func(r repo.DirectionRepo) error) error {
	stored, nextID, changed := xslices.Map(r.stored, cloneDirection), r.nextID, r.changed
	if err := f(r); err != nil {
		r.stored, r.nextID, r.changed = stored, nextID, changed
		return err
	}
	return nil
}

func (r *fakeDirectionRepo) Delete(ctx context.Context, direction *model.Direction) error {
	r.stored = slices.DeleteFunc(r.stored, func(d *model.Direction) bool { return d.ID == direction.ID })
	r.changed++
	return nil
}

func (r *fakeDirectionRepo) GetByName(ctx context.Context, name string) (*model.Direction, error) {
	for _, d := range r.stored {
		if d.Name == name {
			return cloneDirection(d), nil
		}
	}
	return nil, fmt.Errorf("direction %q: %w", name, model.ErrNotFound)
}

func (r *fakeDirectionRepo) List(ctx context.Context) ([]*model.Direction, error) {
	return xslices.Map(r.stored, cloneDirection), nil
}

func (r *fakeDirectionRepo) ListBySessions(ctx context.Context, sessionIDs ...string) ([]*model.Direction, error) {
	holders := xslices.Filter(r.stored, func(d *model.Direction) bool { return len(xslices.Intersect(d.SessionIDs, sessionIDs)) > 0 })
	return xslices.Map(holders, cloneDirection), nil
}

func cloneDirection(d *model.Direction) *model.Direction {
	clone := *d
	clone.SessionIDs = slices.Clone(d.SessionIDs)
	return &clone
}

func newTestService(t *testing.T, names ...string) (*service_impl.DirectionServiceImpl, *fakeDirectionRepo) {
	t.Helper()
	repo := &fakeDirectionRepo{}
	service := &service_impl.DirectionServiceImpl{DirectionRepo: repo, NotesStore: newFakeNotesStore(), NoteCommentRepo: &fakeNoteCommentRepo{}}
	for _, name := range names {
		_, err := service.Add(context.Background(), name, "")
		require.NoError(t, err)
	}
	repo.changed = 0
	return service, repo
}

// TestDirectionServiceImplAdd covers:
// - when the name is new, stores the direction and returns it
// - when the name is empty, returns ErrEmptyName and stores nothing
// - when the name already exists, returns ErrExists
func TestDirectionServiceImplAdd(t *testing.T) {
	ctx := context.Background()

	t.Run("when the name is new, stores the direction and returns it", func(t *testing.T) {
		service, repo := newTestService(t)

		got, err := service.Add(ctx, "billing", "money")

		require.NoError(t, err)
		assert.Equal(t, "billing", got.Name)
		require.Len(t, repo.stored, 1)
		assert.Equal(t, "money", repo.stored[0].Description)
	})
	t.Run("when the name is empty, returns ErrEmptyName and stores nothing", func(t *testing.T) {
		service, repo := newTestService(t)

		_, err := service.Add(ctx, "", "")

		assert.ErrorIs(t, err, model.ErrEmptyName)
		assert.Empty(t, repo.stored)
	})
	t.Run("when the name already exists, returns ErrExists", func(t *testing.T) {
		service, _ := newTestService(t, "billing")

		_, err := service.Add(ctx, "billing", "")

		assert.ErrorIs(t, err, model.ErrExists)
	})
}

// TestDirectionServiceImplRename covers:
// - when the direction exists, stores the new name and returns it
// - when the direction does not exist, returns ErrNotFound
// - when the new name is empty, returns ErrEmptyName and stores nothing
func TestDirectionServiceImplRename(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, stores the new name and returns it", func(t *testing.T) {
		service, repo := newTestService(t, "billing")

		got, err := service.Rename(ctx, "billing", "payments")

		require.NoError(t, err)
		assert.Equal(t, "payments", got.Name)
		assert.Equal(t, "payments", repo.stored[0].Name)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		service, _ := newTestService(t)

		_, err := service.Rename(ctx, "billing", "payments")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when the new name is empty, returns ErrEmptyName and stores nothing", func(t *testing.T) {
		service, repo := newTestService(t, "billing")

		_, err := service.Rename(ctx, "billing", "")

		assert.ErrorIs(t, err, model.ErrEmptyName)
		assert.Zero(t, repo.changed)
	})
}

// TestDirectionServiceImplDescribe covers:
// - when the direction exists, stores the description and returns it
// - when the direction does not exist, returns ErrNotFound
func TestDirectionServiceImplDescribe(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, stores the description and returns it", func(t *testing.T) {
		service, repo := newTestService(t, "billing")

		got, err := service.Describe(ctx, "billing", "money")

		require.NoError(t, err)
		assert.Equal(t, "money", got.Description)
		assert.Equal(t, "money", repo.stored[0].Description)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		service, _ := newTestService(t)

		_, err := service.Describe(ctx, "billing", "money")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionServiceImplRemove covers:
// - when the direction exists, deletes it
// - when the direction does not exist, returns ErrNotFound and deletes nothing
func TestDirectionServiceImplRemove(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, deletes it", func(t *testing.T) {
		service, repo := newTestService(t, "billing", "payments")

		require.NoError(t, service.Remove(ctx, "billing"))

		require.Len(t, repo.stored, 1)
		assert.Equal(t, "payments", repo.stored[0].Name)
	})
	t.Run("when the direction does not exist, returns ErrNotFound and deletes nothing", func(t *testing.T) {
		service, repo := newTestService(t)

		err := service.Remove(ctx, "billing")

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.Zero(t, repo.changed)
	})
}

// TestDirectionServiceImplAssign covers:
// - when the direction exists, stores the session ids and returns them
// - when a session is in another direction, moves it out of there and returns the move
// - when the direction does not exist, returns ErrNotFound
func TestDirectionServiceImplAssign(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, stores the session ids and returns them", func(t *testing.T) {
		service, repo := newTestService(t, "billing")

		got, err := service.Assign(ctx, "billing", "sess-2", "sess-1")

		require.NoError(t, err)
		assert.Equal(t, []string{"sess-1", "sess-2"}, got.Direction.SessionIDs)
		assert.Equal(t, []string{"sess-1", "sess-2"}, repo.stored[0].SessionIDs)
	})
	t.Run("when a session is in another direction, moves it out of there and returns the move", func(t *testing.T) {
		service, repo := newTestService(t, "billing", "infra")
		_, err := service.Assign(ctx, "infra", "sess-1", "sess-2")
		require.NoError(t, err)

		got, err := service.Assign(ctx, "billing", "sess-1")

		require.NoError(t, err)
		assert.Equal(t, []*model.SessionMove{{SessionID: "sess-1", FromDirection: "infra"}}, got.MovedSessions)
		assert.Equal(t, []string{"sess-1"}, repo.stored[0].SessionIDs)
		assert.Equal(t, []string{"sess-2"}, repo.stored[1].SessionIDs)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		service, _ := newTestService(t)

		_, err := service.Assign(ctx, "billing", "sess-1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionServiceImplUnassign covers:
// - when the direction exists, stores the remaining session ids and returns them
// - when the direction does not exist, returns ErrNotFound
func TestDirectionServiceImplUnassign(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, stores the remaining session ids and returns them", func(t *testing.T) {
		service, repo := newTestService(t, "billing")
		_, err := service.Assign(ctx, "billing", "sess-1", "sess-2")
		require.NoError(t, err)

		got, err := service.Unassign(ctx, "billing", "sess-1")

		require.NoError(t, err)
		assert.Equal(t, []string{"sess-2"}, got.SessionIDs)
		assert.Equal(t, []string{"sess-2"}, repo.stored[0].SessionIDs)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		service, _ := newTestService(t)

		_, err := service.Unassign(ctx, "billing", "sess-1")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionServiceImplGet covers:
// - when the direction exists, returns it
// - when the direction does not exist, returns ErrNotFound
func TestDirectionServiceImplGet(t *testing.T) {
	ctx := context.Background()

	t.Run("when the direction exists, returns it", func(t *testing.T) {
		service, _ := newTestService(t, "billing")

		got, err := service.Get(ctx, "billing")

		require.NoError(t, err)
		assert.Equal(t, "billing", got.Name)
	})
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		service, _ := newTestService(t)

		_, err := service.Get(ctx, "billing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionServiceImplList covers:
// - when directions exist, returns all of them
func TestDirectionServiceImplList(t *testing.T) {
	t.Run("when directions exist, returns all of them", func(t *testing.T) {
		service, _ := newTestService(t, "billing", "payments")

		got, err := service.List(context.Background())

		require.NoError(t, err)
		assert.Len(t, got, 2)
	})
}
