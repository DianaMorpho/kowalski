package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DecisionSummaryDao struct{}

func (d *DecisionSummaryDao) SaveSummaries(ctx context.Context, db *gorm.DB, list []*DecisionSummary) error {
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(list).Error
}

// ListSummariesByItemStatus returns the summaries of the decision items that have the status.
func (d *DecisionSummaryDao) ListSummariesByItemStatus(ctx context.Context, db *gorm.DB, status string) ([]*DecisionSummary, error) {
	var list []*DecisionSummary
	err := db.WithContext(ctx).
		Joins("JOIN decision_items ON decision_items.session_id = decision_summaries.session_id AND decision_items.message_id = decision_summaries.message_id").
		Where("decision_items.status = ?", status).
		Find(&list).Error
	return list, err
}

func (d *DecisionSummaryDao) GetSummary(ctx context.Context, db *gorm.DB, sessionID, messageID string) (*DecisionSummary, error) {
	var list []*DecisionSummary
	err := db.WithContext(ctx).
		Where("session_id = ? AND message_id = ?", sessionID, messageID).
		Limit(1).
		Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}
