package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type ClassifyCursorRepo interface {
	// ListBySessions returns the cursors of the sessions; a session kow never tried to put in a direction has none.
	ListBySessions(ctx context.Context, sessionIDs ...string) ([]*model.ClassifyCursor, error)

	// Save stores the cursors in one transaction, replacing the stored cursors of the same sessions.
	Save(ctx context.Context, cursors ...*model.ClassifyCursor) error
}
