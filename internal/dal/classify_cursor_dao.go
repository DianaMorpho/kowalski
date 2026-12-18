package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ClassifyCursorDao struct{}

func (d *ClassifyCursorDao) ListClassifyCursors(ctx context.Context, db *gorm.DB, sessionIDs []string) ([]*ClassifyCursor, error) {
	var list []*ClassifyCursor
	err := db.WithContext(ctx).Where("session_id IN ?", sessionIDs).Find(&list).Error
	return list, err
}

func (d *ClassifyCursorDao) SaveClassifyCursors(ctx context.Context, db *gorm.DB, list []*ClassifyCursor) error {
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(list).Error
}
