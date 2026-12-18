package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	directionUpdateFields  = []string{"name", "description", "external_ref", "gmt_modified"}
	notesStateUpdateFields = []string{
		"notes_file", "notes_covered_until", "notes_covered_session_id", "notes_covered_message_id", "gmt_modified",
	}
)

type DirectionDao struct{}

func (d *DirectionDao) CreateDirection(ctx context.Context, db *gorm.DB, data *Direction) (bool, error) {
	tx := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(data)
	return tx.RowsAffected > 0, tx.Error
}

func (d *DirectionDao) UpdateDirection(ctx context.Context, db *gorm.DB, data *Direction) (bool, error) {
	return d.updateFields(ctx, db, data, directionUpdateFields)
}

func (d *DirectionDao) UpdateNotesState(ctx context.Context, db *gorm.DB, data *Direction) (bool, error) {
	return d.updateFields(ctx, db, data, notesStateUpdateFields)
}

func (d *DirectionDao) updateFields(ctx context.Context, db *gorm.DB, data *Direction, fields []string) (bool, error) {
	tx := db.WithContext(ctx).
		Where("id = ?", data.ID).
		Select(fields).
		Updates(data)
	return tx.RowsAffected > 0, tx.Error
}

func (d *DirectionDao) DeleteDirection(ctx context.Context, db *gorm.DB, id int64) (bool, error) {
	tx := db.WithContext(ctx).Delete(&Direction{}, id)
	return tx.RowsAffected > 0, tx.Error
}

func (d *DirectionDao) GetDirectionByName(ctx context.Context, db *gorm.DB, name string) (*Direction, error) {
	var list []*Direction
	if err := db.WithContext(ctx).Where("name = ?", name).Limit(1).Find(&list).Error; err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list[0], nil
}

func (d *DirectionDao) ListDirections(ctx context.Context, db *gorm.DB) ([]*Direction, error) {
	var list []*Direction
	err := db.WithContext(ctx).Order("name").Find(&list).Error
	return list, err
}

func (d *DirectionDao) ListDirectionsBySessions(ctx context.Context, db *gorm.DB, sessionIDs []string) ([]*Direction, error) {
	var list []*Direction
	err := db.WithContext(ctx).
		Where("id IN (?)", db.Model(&DirectionSession{}).Select("direction_id").Where("session_id IN ?", sessionIDs)).
		Order("name").
		Find(&list).Error
	return list, err
}

func (d *DirectionDao) ListSessions(ctx context.Context, db *gorm.DB, directionIDs []int64) ([]*DirectionSession, error) {
	var list []*DirectionSession
	err := db.WithContext(ctx).
		Where("direction_id IN ?", directionIDs).
		Order("session_id").
		Find(&list).Error
	return list, err
}

func (d *DirectionDao) ReplaceSessions(ctx context.Context, db *gorm.DB, directionIDs []int64, list []*DirectionSession) error {
	if err := db.WithContext(ctx).Where("direction_id IN ?", directionIDs).Delete(&DirectionSession{}).Error; err != nil {
		return err
	}
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).Create(&list).Error
}
