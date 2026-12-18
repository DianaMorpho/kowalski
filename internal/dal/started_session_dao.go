package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type StartedSessionDao struct{}

// Create stores the session, and keeps the stored row when the session is already there.
func (d *StartedSessionDao) Create(ctx context.Context, db *gorm.DB, data *StartedSession) error {
	return db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(data).Error
}

func (d *StartedSessionDao) ListSessionIDs(ctx context.Context, db *gorm.DB) ([]string, error) {
	var ids []string
	err := db.WithContext(ctx).Model(&StartedSession{}).Order("session_id").Pluck("session_id", &ids).Error
	return ids, err
}
