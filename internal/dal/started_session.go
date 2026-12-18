package dal

import "time"

// StartedSession is a headless session the user started from the dashboard.
type StartedSession struct {
	SessionID  string `gorm:"primaryKey"`
	HeadlessID string `gorm:"not null;default:''"`
	GmtCreated time.Time
}

func (StartedSession) TableName() string {
	return "started_sessions"
}
