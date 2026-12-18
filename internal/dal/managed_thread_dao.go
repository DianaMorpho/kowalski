package dal

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const closedStatus = "closed"

// The fields that change over a task's life, in sets that two processes may write at once: kow run binds the session
// while a kow task command closes the task, and the user ties the task to an outside item at any time. The direction,
// the chat, the thread's root and the task itself stay as created.
var (
	managedThreadClaimFields = []string{"session_id", "thread_id", "thread_link", "gmt_modified"}
	managedThreadRefFields   = []string{"external_ref", "gmt_modified"}
	managedThreadStateFields = []string{
		"status", "auto_round_count", "last_triage_message_id", "completed_at", "closed_at", "close_reason", "gmt_modified",
	}
)

type ManagedThreadDao struct{}

// Create stores the task and returns false, storing nothing, when a task already has the thread.
func (d *ManagedThreadDao) Create(ctx context.Context, db *gorm.DB, data *ManagedThread) (bool, error) {
	tx := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(data)
	return tx.RowsAffected > 0, tx.Error
}

// UpdateClaim stores the session and the thread's id and link of a task that has no session yet, and returns false when
// the task has one or does not exist.
func (d *ManagedThreadDao) UpdateClaim(ctx context.Context, db *gorm.DB, data *ManagedThread) (bool, error) {
	tx := db.WithContext(ctx).Where("id = ? AND session_id = ''", data.ID).Select(managedThreadClaimFields).Updates(data)
	return tx.RowsAffected > 0, tx.Error
}

// UpdateState stores the status, the rounds and the closing of a task that is not closed, and returns false when the
// task is closed or does not exist, so a closed task never opens again.
func (d *ManagedThreadDao) UpdateState(ctx context.Context, db *gorm.DB, data *ManagedThread) (bool, error) {
	tx := db.WithContext(ctx).Where("id = ? AND status != ?", data.ID, closedStatus).Select(managedThreadStateFields).Updates(data)
	return tx.RowsAffected > 0, tx.Error
}

// UpdateReopened stores the status, the rounds and the closing of a task taken back to work, also a closed one, when its
// stored status is still from, and returns false when it is not or the task does not exist.
func (d *ManagedThreadDao) UpdateReopened(ctx context.Context, db *gorm.DB, data *ManagedThread, from string) (bool, error) {
	tx := db.WithContext(ctx).Where("id = ? AND status = ?", data.ID, from).Select(managedThreadStateFields).Updates(data)
	return tx.RowsAffected > 0, tx.Error
}

// UpdateExternalRef stores the task's external ref, whatever its status, and returns false when the task does not exist.
func (d *ManagedThreadDao) UpdateExternalRef(ctx context.Context, db *gorm.DB, data *ManagedThread) (bool, error) {
	tx := db.WithContext(ctx).Where("id = ?", data.ID).Select(managedThreadRefFields).Updates(data)
	return tx.RowsAffected > 0, tx.Error
}

func (d *ManagedThreadDao) Get(ctx context.Context, db *gorm.DB, id int64) (*ManagedThread, error) {
	return d.first(db.WithContext(ctx).Where("id = ?", id))
}

func (d *ManagedThreadDao) GetByThreadRootID(ctx context.Context, db *gorm.DB, threadRootID string) (*ManagedThread, error) {
	return d.first(db.WithContext(ctx).Where("thread_root_id = ?", threadRootID))
}

// GetBySessionID returns the newest task bound to the session.
func (d *ManagedThreadDao) GetBySessionID(ctx context.Context, db *gorm.DB, sessionID string) (*ManagedThread, error) {
	return d.first(db.WithContext(ctx).Where("session_id = ?", sessionID).Order("id DESC"))
}

// List returns the tasks the query selects, newest first.
func (d *ManagedThreadDao) List(ctx context.Context, db *gorm.DB, query *ManagedThreadQuery) ([]*ManagedThread, error) {
	tx := db.WithContext(ctx).Order("id DESC")
	if query.DirectionID != 0 {
		tx = tx.Where("direction_id = ?", query.DirectionID)
	}
	if len(query.Statuses) > 0 {
		tx = tx.Where("status IN ?", query.Statuses)
	}
	if query.Unclaimed {
		tx = tx.Where("session_id = ''")
	}
	var list []*ManagedThread
	err := tx.Find(&list).Error
	return list, err
}

func (d *ManagedThreadDao) first(tx *gorm.DB) (*ManagedThread, error) {
	var list []*ManagedThread
	if err := tx.Limit(1).Find(&list).Error; err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list[0], nil
}
