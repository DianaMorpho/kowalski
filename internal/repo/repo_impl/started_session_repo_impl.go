package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type StartedSessionRepoImpl struct {
	DB                *gorm.DB
	StartedSessionDao *dal.StartedSessionDao
}

func (impl *StartedSessionRepoImpl) Save(ctx context.Context, session *model.StartedSession) error {
	data := &dal.StartedSession{SessionID: session.SessionID, HeadlessID: session.HeadlessID, GmtCreated: session.StartedAt}
	if err := impl.StartedSessionDao.Create(ctx, impl.DB, data); err != nil {
		return fmt.Errorf("record started session %s: %w", session.SessionID, err)
	}
	return nil
}

func (impl *StartedSessionRepoImpl) ListSessionIDs(ctx context.Context) ([]string, error) {
	ids, err := impl.StartedSessionDao.ListSessionIDs(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("list started sessions: %w", err)
	}
	return ids, nil
}
