package dal

import "time"

type DecisionItem struct {
	SessionID           string    `gorm:"primaryKey"`
	MessageID           string    `gorm:"primaryKey"`
	Needs               string    `gorm:"not null"`
	MessageAt           time.Time `gorm:"not null"`
	Status              string    `gorm:"not null;index"`
	MessageLink         string
	SessionLink         string `gorm:"not null;default:''"`
	Urgent              bool   `gorm:"not null;default:false"`
	UrgentMessageSentAt time.Time
	ReopenedAt          time.Time
	GmtModified         time.Time
}

func (DecisionItem) TableName() string {
	return "decision_items"
}

type GradedMessage struct {
	Message
	GradeNeeds string
}

type GradedMessageQuery struct {
	Needs               []string
	WithoutDecisionItem bool
}
