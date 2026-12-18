package dal

import (
	"context"

	"gorm.io/gorm"
)

type NoteCommentDao struct{}

func (d *NoteCommentDao) Create(ctx context.Context, db *gorm.DB, data *NoteComment) error {
	return db.WithContext(ctx).Create(data).Error
}

// Update stores the status and the reply of the comment, and returns false when there is no such comment.
func (d *NoteCommentDao) Update(ctx context.Context, db *gorm.DB, data *NoteComment) (bool, error) {
	tx := db.WithContext(ctx).
		Where("id = ?", data.ID).
		Select("status", "reply", "gmt_resolved").
		Updates(data)
	return tx.RowsAffected > 0, tx.Error
}

// UpdateBody stores the body of the comment while it has the status, and returns false when no comment with the id has
// it.
func (d *NoteCommentDao) UpdateBody(ctx context.Context, db *gorm.DB, data *NoteComment, status string) (bool, error) {
	tx := db.WithContext(ctx).
		Model(&NoteComment{}).
		Where("id = ? AND status = ?", data.ID, status).
		Update("body", data.Body)
	return tx.RowsAffected > 0, tx.Error
}

// Delete deletes the comment while it has the status, and returns false when no comment with the id has it.
func (d *NoteCommentDao) Delete(ctx context.Context, db *gorm.DB, id int64, status string) (bool, error) {
	tx := db.WithContext(ctx).Where("id = ? AND status = ?", id, status).Delete(&NoteComment{})
	return tx.RowsAffected > 0, tx.Error
}

func (d *NoteCommentDao) Get(ctx context.Context, db *gorm.DB, id int64) (*NoteComment, error) {
	var list []*NoteComment
	if err := db.WithContext(ctx).Where("id = ?", id).Limit(1).Find(&list).Error; err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list[0], nil
}

// List returns the comments on the direction, oldest first; an empty status means every status.
func (d *NoteCommentDao) List(ctx context.Context, db *gorm.DB, directionID int64, status string) ([]*NoteComment, error) {
	query := db.WithContext(ctx).Where("direction_id = ?", directionID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var list []*NoteComment
	err := query.Order("id").Find(&list).Error
	return list, err
}
