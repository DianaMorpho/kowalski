package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type InboxService interface {
	RecordReceived(ctx context.Context, message *model.ReceivedMessage) error

	// RecordSent records the messages a finished shell call of a session Kowalski manages sent with botmux send, and returns
	// how many it recorded.
	RecordSent(ctx context.Context, call *model.ShellCall) (int, error)
}
