package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type CountRepo interface {
	CountHome(ctx context.Context) (*model.HomeCounts, error)
}
