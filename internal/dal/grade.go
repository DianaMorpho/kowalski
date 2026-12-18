package dal

import "time"

type Grade struct {
	SessionID  string `gorm:"primaryKey"`
	MessageID  string `gorm:"primaryKey"`
	Needs      string `gorm:"not null;index"`
	Rule       string `gorm:"not null"`
	Reason     string `gorm:"not null"`
	GmtCreated time.Time
}

func (Grade) TableName() string {
	return "grades"
}
