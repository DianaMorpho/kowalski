package dal

import "time"

type DecisionOption struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type DecisionSummary struct {
	SessionID            string           `gorm:"primaryKey"`
	MessageID            string           `gorm:"primaryKey"`
	AwayMs               int64            `gorm:"not null"`
	Title                string           `gorm:"not null"`
	Background           string           `gorm:"not null"`
	Stuck                string           `gorm:"not null"`
	Ask                  string           `gorm:"not null"`
	Options              []DecisionOption `gorm:"serializer:json;not null"`
	Recommendation       string           `gorm:"not null"`
	RecommendationReason string           `gorm:"not null"`
	GmtCreated           time.Time
}

func (DecisionSummary) TableName() string {
	return "decision_summaries"
}
