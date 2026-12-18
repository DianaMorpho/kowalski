package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type DirectionRepo interface {
	// Transaction runs f with a repo whose writes are kept only when f returns nil.
	Transaction(ctx context.Context, f func(r DirectionRepo) error) error

	Create(ctx context.Context, direction *model.Direction) error

	// Update stores name, description and session ids of the directions in one transaction.
	Update(ctx context.Context, directions ...*model.Direction) error

	// UpdateNotesState stores the notes file and how far the notes cover, and leaves the other fields and the sessions as stored.
	UpdateNotesState(ctx context.Context, direction *model.Direction) error

	Delete(ctx context.Context, direction *model.Direction) error

	GetByName(ctx context.Context, name string) (*model.Direction, error)

	List(ctx context.Context) ([]*model.Direction, error)

	ListBySessions(ctx context.Context, sessionIDs ...string) ([]*model.Direction, error)
}
