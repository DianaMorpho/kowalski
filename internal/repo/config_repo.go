package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type ConfigRepo interface {
	// Get returns nil when no config is stored.
	Get(ctx context.Context) (*model.Config, error)

	Save(ctx context.Context, config *model.Config) error
}
