package dal

import "time"

// ManagedThread is a task Kowalski handed to a bot in a thread of the work chat.
type ManagedThread struct {
	ID                  int64  `gorm:"primaryKey"`
	DirectionID         int64  `gorm:"not null;index"`
	ChatID              string `gorm:"not null;default:''"`
	ThreadRootID        string `gorm:"not null;uniqueIndex"`
	ThreadID            string `gorm:"not null;default:''"`
	ThreadLink          string `gorm:"not null;default:''"`
	SessionID           string `gorm:"not null;default:'';index"`
	WorkerBotAppID      string `gorm:"not null;default:''"`
	WorkerBotName       string `gorm:"not null;default:''"`
	TaskTitle           string `gorm:"not null;default:''"`
	TaskGoal            string `gorm:"not null;default:''"`
	ExternalRef         string `gorm:"not null;default:''"`
	Status              string `gorm:"not null;index"`
	AutoRoundCount      int    `gorm:"not null;default:0"`
	LastTriageMessageID string `gorm:"not null;default:''"`
	CompletedAt         *time.Time
	ClosedAt            *time.Time
	CloseReason         string `gorm:"not null;default:''"`
	GmtCreated          time.Time
	GmtModified         time.Time
}

func (ManagedThread) TableName() string {
	return "managed_threads"
}

type ManagedThreadQuery struct {
	DirectionID int64
	Statuses    []string
	Unclaimed   bool
}
