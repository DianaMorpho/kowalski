package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type MessageSyncService interface {
	Sync(ctx context.Context, excludedBotAppIDs []string) (*model.SyncReport, error)
	// SyncSession reads what one session wrote since the last sync, for a check that can not wait for the next round,
	// without reading the other sessions; a session botmux does not list, or one Sync leaves out, has nothing to read.
	SyncSession(ctx context.Context, sessionID string) error
}
