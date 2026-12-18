package dal

import "time"

// SystemSender is the sender column of system messages; rows written before they were called system messages say botmux.
const SystemSender = "botmux"

type Message struct {
	SessionID         string    `gorm:"primaryKey"`
	MessageID         string    `gorm:"primaryKey"`
	Sender            string    `gorm:"not null"`
	SentAt            time.Time `gorm:"not null"`
	Text              string    `gorm:"not null"`
	SenderOpenID      string    `gorm:"not null"`
	MentionOpenIDs    []string  `gorm:"serializer:json;not null"`
	MentionBack       bool      `gorm:"not null"`
	ResponseKind      string    `gorm:"not null"`
	ContentFile       string    `gorm:"not null"`
	ExternalMessageID string
	Needs             string `gorm:"not null;default:''"`
	RaisedHand        bool   `gorm:"not null;default:false"`
}

func (Message) TableName() string {
	return "messages"
}

type TranscriptCursor struct {
	SessionID   string `gorm:"primaryKey"`
	Offset      int64  `gorm:"not null"`
	InboxOffset int64  `gorm:"not null;default:0"`
	Title       string `gorm:"not null"`
	FinalSynced bool   `gorm:"not null;default:false"`
	GmtModified time.Time
}

func (TranscriptCursor) TableName() string {
	return "transcript_cursors"
}
