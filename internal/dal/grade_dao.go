package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const gradeBatchSize = 100

const withoutGradeCondition = "NOT EXISTS (SELECT 1 FROM grades WHERE grades.session_id = messages.session_id AND grades.message_id = messages.message_id)"

type GradeDao struct{}

func (d *GradeDao) CreateGrades(ctx context.Context, db *gorm.DB, list []*Grade) (int64, error) {
	if len(list) == 0 {
		return 0, nil
	}
	tx := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		CreateInBatches(list, gradeBatchSize)
	return tx.RowsAffected, tx.Error
}

// ListMessagesWithoutGrade returns the newest messages of the sender first; limit <= 0 means all.
func (d *GradeDao) ListMessagesWithoutGrade(ctx context.Context, db *gorm.DB, sender string, limit int) ([]*Message, error) {
	var list []*Message
	tx := db.WithContext(ctx).
		Where("sender = ?", sender).
		Where(withoutGradeCondition).
		Order("sent_at DESC, rowid DESC")
	if limit > 0 {
		tx = tx.Limit(limit)
	}
	err := tx.Find(&list).Error
	return list, err
}

func (d *GradeDao) CountMessagesWithoutGrade(ctx context.Context, db *gorm.DB, sender string) (int64, error) {
	var count int64
	err := db.WithContext(ctx).
		Model(&Message{}).
		Where("sender = ?", sender).
		Where(withoutGradeCondition).
		Count(&count).Error
	return count, err
}
