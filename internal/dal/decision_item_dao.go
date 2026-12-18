package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const decisionItemBatchSize = 100

type DecisionItemDao struct{}

func (d *DecisionItemDao) SaveItems(ctx context.Context, db *gorm.DB, list []*DecisionItem) error {
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		CreateInBatches(list, decisionItemBatchSize).Error
}

// ListItemsByStatus returns the items with the status, newest message first.
func (d *DecisionItemDao) ListItemsByStatus(ctx context.Context, db *gorm.DB, status string) ([]*DecisionItem, error) {
	var list []*DecisionItem
	err := db.WithContext(ctx).
		Where("status = ?", status).
		Order("message_at DESC, message_id DESC").
		Find(&list).Error
	return list, err
}

func (d *DecisionItemDao) GetItem(ctx context.Context, db *gorm.DB, sessionID, messageID string) (*DecisionItem, error) {
	var list []*DecisionItem
	err := db.WithContext(ctx).
		Where("session_id = ? AND message_id = ?", sessionID, messageID).
		Limit(1).
		Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// GetFirstItemByMessageID returns the item of the oldest message with the id, of any session.
func (d *DecisionItemDao) GetFirstItemByMessageID(ctx context.Context, db *gorm.DB, messageID string) (*DecisionItem, error) {
	var list []*DecisionItem
	err := db.WithContext(ctx).
		Where("message_id = ?", messageID).
		Order("message_at, session_id").
		Limit(1).
		Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

func (d *DecisionItemDao) ListGradedMessages(ctx context.Context, db *gorm.DB, query *GradedMessageQuery) ([]*GradedMessage, error) {
	var list []*GradedMessage
	tx := db.WithContext(ctx).
		Table("messages").
		Select("messages.*, grades.needs AS grade_needs").
		Joins("JOIN grades ON grades.session_id = messages.session_id AND grades.message_id = messages.message_id").
		Where("grades.needs IN ?", query.Needs)
	if query.WithoutDecisionItem {
		tx = tx.Where("NOT EXISTS (SELECT 1 FROM decision_items WHERE decision_items.session_id = messages.session_id AND decision_items.message_id = messages.message_id)")
	}
	err := tx.Order("messages.sent_at, messages.rowid").Find(&list).Error
	return list, err
}
