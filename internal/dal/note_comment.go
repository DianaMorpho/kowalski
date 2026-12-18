package dal

import "time"

type NoteComment struct {
	ID          int64  `gorm:"primaryKey"`
	DirectionID int64  `gorm:"not null;index"`
	Source      string `gorm:"not null"`
	Quote       string `gorm:"not null;default:''"`
	QuotePrefix string `gorm:"not null;default:''"`
	QuoteSuffix string `gorm:"not null;default:''"`
	Body        string `gorm:"not null"`
	Status      string `gorm:"not null;index"`
	Reply       string `gorm:"not null;default:''"`
	GmtCreated  time.Time
	GmtResolved time.Time
}

func (NoteComment) TableName() string {
	return "note_comments"
}
