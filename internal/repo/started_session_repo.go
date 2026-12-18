package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// StartedSessionRepo keeps the headless sessions the user started from the dashboard, which tells them from the ones
// other agents start for their own work.
type StartedSessionRepo interface {
	// Save records the session; saving it again keeps the first record.
	Save(ctx context.Context, session *model.StartedSession) error

	ListSessionIDs(ctx context.Context) ([]string, error)
}
