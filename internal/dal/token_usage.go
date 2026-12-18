package dal

import "time"

// SessionTokenSnapshot is the last usage Kowalski stored for one model of a session, counted since the session began.
type SessionTokenSnapshot struct {
	SessionID         string `gorm:"primaryKey"`
	Model             string `gorm:"primaryKey"`
	InputTokens       int64  `gorm:"not null;default:0"`
	OutputTokens      int64  `gorm:"not null;default:0"`
	CacheReadTokens   int64  `gorm:"not null;default:0"`
	CacheCreateTokens int64  `gorm:"not null;default:0"`
	Turns             int64  `gorm:"not null;default:0"`
	BotAppID          string `gorm:"not null;default:''"`
	BotName           string `gorm:"not null;default:''"`
	CLI               string `gorm:"not null;default:''"`
	Title             string `gorm:"not null;default:''"`
	// LastActivityAt and ReadWhileWorking are the read of the session the row was stored at; LastActivityAt is null on
	// the rows a kow before them stored, which read as zero.
	LastActivityAt   time.Time
	ReadWhileWorking bool `gorm:"not null;default:false"`
	GmtCreated       time.Time
	GmtModified      time.Time
}

func (SessionTokenSnapshot) TableName() string {
	return "session_token_snapshots"
}

// SessionTokenDelta is what one model of a session used between two observations; Day is the local day it counts for.
type SessionTokenDelta struct {
	ID                int64     `gorm:"primaryKey"`
	RecordedAt        time.Time `gorm:"not null"`
	Day               string    `gorm:"not null;index"`
	SessionID         string    `gorm:"not null;index"`
	BotAppID          string    `gorm:"not null;default:''"`
	BotName           string    `gorm:"not null;default:''"`
	CLI               string    `gorm:"not null;default:''"`
	Model             string    `gorm:"not null;default:''"`
	DirectionID       int64     `gorm:"not null;default:0"`
	IsKowalskiBot     bool      `gorm:"not null;default:false"`
	IsManagedTask     bool      `gorm:"not null;default:false"`
	IsBaseline        bool      `gorm:"not null;default:false"`
	InputTokens       int64     `gorm:"not null;default:0"`
	OutputTokens      int64     `gorm:"not null;default:0"`
	CacheReadTokens   int64     `gorm:"not null;default:0"`
	CacheCreateTokens int64     `gorm:"not null;default:0"`
	TurnsDelta        int64     `gorm:"not null;default:0"`
}

func (SessionTokenDelta) TableName() string {
	return "session_token_deltas"
}

// KowalskiLLMCall is one call Kowalski made to its own LLM; Day is the local day it counts for.
type KowalskiLLMCall struct {
	ID                int64     `gorm:"primaryKey"`
	CalledAt          time.Time `gorm:"not null"`
	Day               string    `gorm:"not null;index"`
	Purpose           string    `gorm:"not null"`
	CLI               string    `gorm:"not null;default:''"`
	Model             string    `gorm:"not null;default:''"`
	DirectionID       int64     `gorm:"not null;default:0"`
	SessionID         string    `gorm:"not null;default:''"`
	InputTokens       int64     `gorm:"not null;default:0"`
	OutputTokens      int64     `gorm:"not null;default:0"`
	CacheReadTokens   int64     `gorm:"not null;default:0"`
	CacheCreateTokens int64     `gorm:"not null;default:0"`
	DurationMs        int64     `gorm:"not null;default:0"`
	OK                bool      `gorm:"not null;default:false"`
	Estimated         bool      `gorm:"not null;default:false"`
	ReportedCostUSD   float64   `gorm:"not null;default:0"`
}

func (KowalskiLLMCall) TableName() string {
	return "kowalski_llm_calls"
}

// SessionTokenSum is what one model of one session used on one day, added up from its deltas.
type SessionTokenSum struct {
	Day               string
	SessionID         string
	Model             string
	BotAppID          string
	BotName           string
	CLI               string
	DirectionID       int64
	IsKowalskiBot     bool
	IsManagedTask     bool
	IsBaseline        bool
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheCreateTokens int64
	Turns             int64
}

// LLMCallSum is what Kowalski's calls of one purpose, model and scope used on one day.
type LLMCallSum struct {
	Day               string
	Purpose           string
	CLI               string
	Model             string
	DirectionID       int64
	SessionID         string
	Estimated         bool
	Calls             int64
	FailedCalls       int64
	DurationMs        int64
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheCreateTokens int64
	ReportedCostUSD   float64
}
