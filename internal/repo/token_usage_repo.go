package repo

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TokenUsageRepo keeps what the sessions botmux runs used and Kowalski's own LLM calls.
type TokenUsageRepo interface {
	// Transaction runs f with a repo whose writes are kept only when f returns nil.
	Transaction(ctx context.Context, f func(r TokenUsageRepo) error) error

	// ListSessionSnapshots returns the stored snapshots of each of the sessions.
	ListSessionSnapshots(ctx context.Context, sessionIDs []string) (map[string][]*model.SessionTokenSnapshot, error)

	// SessionTrackingSince returns when the first session's usage was stored, zero before.
	SessionTrackingSince(ctx context.Context) (time.Time, error)

	// CountingSince returns when the first usage of any kind was stored, zero before.
	CountingSince(ctx context.Context) (time.Time, error)

	// SaveSessionTokens makes snapshots the session's snapshots and records the deltas.
	SaveSessionTokens(ctx context.Context, sessionID string, snapshots []*model.SessionTokenSnapshot, deltas []*model.SessionTokenDelta) error

	SaveLLMCall(ctx context.Context, call *model.LLMCall) error

	// ListSessionUsage adds up the sessions' usage from fromDay on, by day, session and model; empty fromDay reads
	// every day.
	ListSessionUsage(ctx context.Context, fromDay string) ([]*model.SessionUsageRow, error)

	// ListLLMCallUsage adds up Kowalski's own calls from fromDay on, by day, purpose and model; empty fromDay reads
	// every day.
	ListLLMCallUsage(ctx context.Context, fromDay string) ([]*model.LLMCallUsageRow, error)

	// ListSessionTitles returns the last title stored of each session.
	ListSessionTitles(ctx context.Context) (map[string]string, error)
}

// ModelPriceRepo reads the prices the user gives models in model_pricing.json.
type ModelPriceRepo interface {
	// List returns no prices when the file does not exist, and an error for a price without a prefix or below zero.
	List(ctx context.Context) ([]*model.ModelPrice, error)
}
