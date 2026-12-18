package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type GradeRepo interface {
	// Save stores the grades; a message that already has a grade keeps it.
	Save(ctx context.Context, grades []*model.Grade) error

	// ListUngraded returns session messages without a grade, newest first; limit <= 0 returns all.
	ListUngraded(ctx context.Context, limit int) ([]*model.SessionMessage, error)

	CountUngraded(ctx context.Context) (int, error)
}
