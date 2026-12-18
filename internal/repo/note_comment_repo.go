package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type NoteCommentRepo interface {
	// Create stores a new comment and sets its id.
	Create(ctx context.Context, comment *model.NoteComment) error

	// Update stores the status and the reply of the comment, or returns model.ErrNotFound.
	Update(ctx context.Context, comment *model.NoteComment) error

	// UpdateOpenBody stores the body of the comment while it is open; it returns model.ErrCommentResolved once the
	// comment is resolved, or model.ErrNotFound.
	UpdateOpenBody(ctx context.Context, comment *model.NoteComment) error

	// DeleteOpen deletes the comment while it is open; it returns model.ErrCommentResolved once the comment is
	// resolved, or model.ErrNotFound.
	DeleteOpen(ctx context.Context, id int64) error

	// Get returns the comment, or model.ErrNotFound.
	Get(ctx context.Context, id int64) (*model.NoteComment, error)

	// ListOpen returns the open comments on the direction, oldest first.
	ListOpen(ctx context.Context, directionID int64) ([]*model.NoteComment, error)

	// List returns every comment on the direction, oldest first.
	List(ctx context.Context, directionID int64) ([]*model.NoteComment, error)
}
