package dal

import "time"

type ClassifyCursor struct {
	SessionID          string    `gorm:"primaryKey"`
	SeenUntilAt        time.Time `gorm:"not null"`
	SeenUntilMessageID string    `gorm:"not null"`
	GmtModified        time.Time
}

func (ClassifyCursor) TableName() string {
	return "classify_cursors"
}
