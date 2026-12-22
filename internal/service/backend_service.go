package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type BackendService interface {
	Status(ctx context.Context) (*model.BackendStatus, error)
	Switch(ctx context.Context, profile string) (*model.BackendSwitchResult, error)
}
