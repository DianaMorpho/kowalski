package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type SendCheckService interface {
	// CheckSend checks the botmux sends of a shell command of the session the hook runs in: each must say what it
	// needs from the user, and the session of a task Kowalski handed to its bot must not mention the user while the
	// user is away from the task's thread.
	CheckSend(ctx context.Context, command string) *model.SendNeedsCheck
	SendNeedsRule() string
}
