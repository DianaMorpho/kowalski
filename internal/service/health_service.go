package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type HealthService interface {
	// Health returns how the kow run this process runs is doing, never with the LLM API key.
	Health(ctx context.Context) *model.Health
}
