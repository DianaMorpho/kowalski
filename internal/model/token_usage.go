package model

import (
	"errors"
	"slices"
	"time"
)

var (
	ErrUnknownUsageWindow = errors.New("unknown usage window, use today, 7d, month, 30d or all")
	ErrBadModelPrice      = errors.New("model price needs a prefix and no negative price")
)

// TokenCounts are an LLM's tokens by kind. Input counts only the input neither read from nor written to the prompt
// cache, so the four kinds add up to everything the model read and wrote.
type TokenCounts struct {
	Input       int64
	Output      int64
	CacheRead   int64
	CacheCreate int64
}

func (t TokenCounts) Add(other TokenCounts) TokenCounts {
	return TokenCounts{
		Input:       t.Input + other.Input,
		Output:      t.Output + other.Output,
		CacheRead:   t.CacheRead + other.CacheRead,
		CacheCreate: t.CacheCreate + other.CacheCreate,
	}
}

func (t TokenCounts) Sub(other TokenCounts) TokenCounts {
	return TokenCounts{
		Input:       t.Input - other.Input,
		Output:      t.Output - other.Output,
		CacheRead:   t.CacheRead - other.CacheRead,
		CacheCreate: t.CacheCreate - other.CacheCreate,
	}
}

func (t TokenCounts) Total() int64 {
	return t.Input + t.Output + t.CacheRead + t.CacheCreate
}

func (t TokenCounts) IsZero() bool {
	return t == TokenCounts{}
}

// ShrankFrom says whether any count is below the one before, which only a counter that started anew gives, as when
// /clear starts a session's counts from zero.
func (t TokenCounts) ShrankFrom(before TokenCounts) bool {
	return t.Input < before.Input || t.Output < before.Output || t.CacheRead < before.CacheRead || t.CacheCreate < before.CacheCreate
}

// CacheHitRate is the share of the input the prompt cache served: read / (input + read + create); 0 without input.
func (t TokenCounts) CacheHitRate() float64 {
	input := t.Input + t.CacheRead + t.CacheCreate
	if input == 0 {
		return 0
	}
	return float64(t.CacheRead) / float64(input)
}

// UsageDay is the local calendar day a usage counts for, as YYYY-MM-DD in the location of at.
func UsageDay(at time.Time) string {
	return at.Format(time.DateOnly)
}

// LLMPurpose is what Kowalski asked its own LLM for.
type LLMPurpose string

const (
	LLMPurposeTriage   LLMPurpose = "triage"
	LLMPurposeNotes    LLMPurpose = "notes"
	LLMPurposeSummary  LLMPurpose = "summary"
	LLMPurposeGrade    LLMPurpose = "grade"
	LLMPurposeClassify LLMPurpose = "classify"
	LLMPurposeRoute    LLMPurpose = "route"
	LLMPurposeHandoff  LLMPurpose = "handoff"
)

// LLMPurposes lists every purpose, in the order usage reports show them.
func LLMPurposes() []LLMPurpose {
	return []LLMPurpose{LLMPurposeTriage, LLMPurposeNotes, LLMPurposeSummary, LLMPurposeGrade, LLMPurposeClassify, LLMPurposeRoute, LLMPurposeHandoff}
}

// LLMCall is one call Kowalski made to its own LLM, failed calls included.
type LLMCall struct {
	CalledAt time.Time
	Purpose  LLMPurpose
	CLI      string
	// Model is the model that answered, empty when neither the answer nor the config named it.
	Model string
	// DirectionID and SessionID are what the call was about; 0 and empty when it was about none or several.
	DirectionID int64
	SessionID   string
	Tokens      TokenCounts
	Duration    time.Duration
	OK          bool
	// Estimated marks tokens Kowalski estimated from the text, because the LLM reported none.
	Estimated bool
	// ReportedCostUSD is the cost the CLI reported itself, 0 when it reported none.
	ReportedCostUSD float64
}

// UsageWindow is the stretch of days a usage report covers, each ending today.
type UsageWindow string

const (
	UsageWindowToday  UsageWindow = "today"
	UsageWindow7Days  UsageWindow = "7d"
	UsageWindowMonth  UsageWindow = "month"
	UsageWindow30Days UsageWindow = "30d"
	UsageWindowAll    UsageWindow = "all"

	DefaultUsageWindow = UsageWindow7Days
)

func UsageWindows() []UsageWindow {
	return []UsageWindow{UsageWindowToday, UsageWindow7Days, UsageWindowMonth, UsageWindow30Days, UsageWindowAll}
}

// ParseUsageWindow reads a usage window; empty means DefaultUsageWindow.
func ParseUsageWindow(text string) (UsageWindow, error) {
	if text == "" {
		return DefaultUsageWindow, nil
	}
	window := UsageWindow(text)
	if !slices.Contains(UsageWindows(), window) {
		return "", ErrUnknownUsageWindow
	}
	return window, nil
}

// FirstDay is the first day of the window ending on the day of now, empty for all days.
func (w UsageWindow) FirstDay(now time.Time) string {
	switch w {
	case UsageWindowToday:
		return UsageDay(now)
	case UsageWindow7Days:
		return UsageDay(now.AddDate(0, 0, -6))
	case UsageWindow30Days:
		return UsageDay(now.AddDate(0, 0, -29))
	case UsageWindowMonth:
		return monthFirstDay(now)
	default:
		return ""
	}
}

// QueryFirstDay is the first day of usage a report of the window reads: the window's days and, for the budget, the
// month's.
func (w UsageWindow) QueryFirstDay(now time.Time) string {
	first := w.FirstDay(now)
	if first == "" {
		return ""
	}
	return min(first, monthFirstDay(now))
}

func monthFirstDay(now time.Time) string {
	return UsageDay(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()))
}

// daysBetween lists the days from first to last, both included.
func daysBetween(first, last string) []string {
	start, err := time.Parse(time.DateOnly, first)
	if err != nil {
		return nil
	}
	end, err := time.Parse(time.DateOnly, last)
	if err != nil {
		return nil
	}
	var days []string
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		days = append(days, UsageDay(day))
	}
	return days
}
