package dal

import "time"

type Direction struct {
	ID                    int64  `gorm:"primaryKey"`
	Name                  string `gorm:"not null;uniqueIndex"`
	Description           string `gorm:"not null"`
	NotesFile             string `gorm:"not null;default:''"`
	NotesCoveredUntil     time.Time
	NotesCoveredSessionID string `gorm:"not null;default:''"`
	NotesCoveredMessageID string `gorm:"not null;default:''"`
	ExternalRef           string `gorm:"not null;default:''"`
	GmtCreated            time.Time
	GmtModified           time.Time
}

func (Direction) TableName() string {
	return "directions"
}

type DirectionSession struct {
	DirectionID int64      `gorm:"primaryKey"`
	SessionID   string     `gorm:"primaryKey;uniqueIndex:uni_direction_sessions_session_id"`
	Direction   *Direction `gorm:"foreignKey:DirectionID;constraint:OnDelete:CASCADE"`
}

func (DirectionSession) TableName() string {
	return "direction_sessions"
}
