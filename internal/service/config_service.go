package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type ConfigService interface {
	// Resolve fills each field the flags leave empty from the KOWALSKI_ environment variables, then from config.json,
	// then from the defaults.
	Resolve(ctx context.Context, flags *model.Config) (*model.Config, error)
}
