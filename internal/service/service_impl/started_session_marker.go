package service_impl

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// StartedSessionMarker lists botmux's sessions with the headless ones the user started from the dashboard marked, so
// every service tells them from the agent sub-sessions.
type StartedSessionMarker struct {
	Lister             SessionLister
	StartedSessionRepo repo.StartedSessionRepo
}

func (m *StartedSessionMarker) List(ctx context.Context) ([]*model.Session, []string, error) {
	sessions, unreachableBotAppIDs, err := m.Lister.List(ctx)
	if err != nil {
		return sessions, unreachableBotAppIDs, err
	}
	startedIDs, err := m.StartedSessionRepo.ListSessionIDs(ctx)
	if err != nil {
		return nil, unreachableBotAppIDs, err
	}
	return model.MarkStartedInKowalski(sessions, startedIDs), unreachableBotAppIDs, nil
}
