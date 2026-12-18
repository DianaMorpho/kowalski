package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type SessionService interface {
	// Board returns the sessions with their state, direction and pending items. When botmux can not list the sessions,
	// it returns every session Kowalski knows, with the state unknown, and says why.
	Board(ctx context.Context) (*model.SessionBoard, error)

	// Messages returns the messages of the session the window picks, oldest first, or model.ErrNotFound when the window
	// is around a message the session does not have.
	Messages(ctx context.Context, window *model.MessageWindow) (*model.SessionMessages, error)

	// Bots returns the bots of the sessions botmux lists, to start a session with, each with its recent working directories.
	Bots(ctx context.Context) ([]*model.Bot, error)
}
