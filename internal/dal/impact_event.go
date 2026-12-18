package dal

import "time"

// TriageEvent is what Kowalski did with one final message of a task's bot.
type TriageEvent struct {
	ID          int64     `gorm:"primaryKey;autoIncrement"`
	ThreadID    int64     `gorm:"not null"`
	SessionID   string    `gorm:"not null"`
	DirectionID int64     `gorm:"not null;default:0"`
	MessageID   string    `gorm:"not null"`
	Decision    string    `gorm:"not null"`
	UserAction  string    `gorm:"not null;default:''"`
	Urgent      bool      `gorm:"not null;default:false"`
	Forced      bool      `gorm:"not null;default:false"`
	CreatedAt   time.Time `gorm:"not null;index"`
}

func (TriageEvent) TableName() string {
	return "triage_events"
}

// RouteEvent is where Kowalski routed one task.
type RouteEvent struct {
	ID          int64     `gorm:"primaryKey;autoIncrement"`
	DirectionID int64     `gorm:"not null;default:0"`
	Action      string    `gorm:"not null"`
	TaskID      int64     `gorm:"not null;default:0"`
	BotName     string    `gorm:"not null;default:''"`
	CacheWarm   bool      `gorm:"not null;default:false"`
	CreatedAt   time.Time `gorm:"not null;index"`
}

func (RouteEvent) TableName() string {
	return "route_events"
}
