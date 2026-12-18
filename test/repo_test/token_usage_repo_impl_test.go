package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newTokenUsageRepo(t *testing.T) *repo_impl.TokenUsageRepoImpl {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.TokenUsageRepoImpl{DB: db, TokenUsageDao: &dal.TokenUsageDao{}}
}

func usageSnapshot(sessionID, name string, input int64, at time.Time) *model.SessionTokenSnapshot {
	return &model.SessionTokenSnapshot{
		SessionID: sessionID, Model: name, Tokens: model.TokenCounts{Input: input, CacheRead: input * 2}, Turns: 3, BotAppID: "cli_claude", BotName: "Claude",
		CLI: "claude-code", Title: "title " + sessionID, LastRead: model.TokenRead{ActivityAt: at.Add(-time.Minute), Working: true}, CreatedAt: at, UpdatedAt: at,
	}
}

func usageDelta(sessionID string, input int64, at time.Time, baseline bool) *model.SessionTokenDelta {
	return &model.SessionTokenDelta{
		RecordedAt: at, SessionID: sessionID, BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", Model: "m", DirectionID: 2,
		IsManagedTask: true, IsBaseline: baseline, Tokens: model.TokenCounts{Input: input, Output: 1, CacheRead: 10, CacheCreate: 5}, TurnsDelta: 1,
	}
}

// TestTokenUsageRepoImpl covers:
// - when snapshots are saved, ListSessionSnapshots returns them by session with the read they were stored at, and saving again replaces the session's snapshots
// - when nothing is stored, the tracking and counting start are zero
// - when snapshots and calls are stored, the tracking starts at the first snapshot and the counting at the first of both
// - when deltas are recorded, ListSessionUsage adds them up by the local day they were recorded on, keeping baselines apart, from the day given
// - when calls are recorded, ListLLMCallUsage adds them up by day, purpose and model, counting the failed ones and the time
// - when snapshots are saved, ListSessionTitles returns each session's title
// - when the transaction's function fails, nothing it saved stays
func TestTokenUsageRepoImpl(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 15, 23, 30, 0, 0, pst)

	t.Run("when snapshots are saved, ListSessionSnapshots returns them by session with the read they were stored at, and saving again replaces the session's snapshots", func(t *testing.T) {
		r := newTokenUsageRepo(t)
		require.NoError(t, r.SaveSessionTokens(ctx, "s1", []*model.SessionTokenSnapshot{usageSnapshot("s1", "a", 10, at), usageSnapshot("s1", "b", 20, at)}, nil))
		require.NoError(t, r.SaveSessionTokens(ctx, "s2", []*model.SessionTokenSnapshot{usageSnapshot("s2", "a", 30, at)}, nil))

		require.NoError(t, r.SaveSessionTokens(ctx, "s1", []*model.SessionTokenSnapshot{usageSnapshot("s1", "c", 40, at)}, nil))
		stored, err := r.ListSessionSnapshots(ctx, []string{"s1", "s2", "s3"})

		require.NoError(t, err)
		require.Len(t, stored["s1"], 1)
		assert.Equal(t, usageSnapshot("s1", "c", 40, at.UTC()), stored["s1"][0])
		require.Len(t, stored["s2"], 1)
		assert.Empty(t, stored["s3"])
	})
	t.Run("when nothing is stored, the tracking and counting start are zero", func(t *testing.T) {
		r := newTokenUsageRepo(t)

		tracking, err := r.SessionTrackingSince(ctx)
		require.NoError(t, err)
		counting, err := r.CountingSince(ctx)
		require.NoError(t, err)

		assert.True(t, tracking.IsZero())
		assert.True(t, counting.IsZero())
	})
	t.Run("when snapshots and calls are stored, the tracking starts at the first snapshot and the counting at the first of both", func(t *testing.T) {
		r := newTokenUsageRepo(t)
		require.NoError(t, r.SaveSessionTokens(ctx, "s2", []*model.SessionTokenSnapshot{usageSnapshot("s2", "a", 1, at.Add(time.Hour))}, nil))
		require.NoError(t, r.SaveSessionTokens(ctx, "s1", []*model.SessionTokenSnapshot{usageSnapshot("s1", "a", 1, at)}, nil))
		require.NoError(t, r.SaveLLMCall(ctx, &model.LLMCall{CalledAt: at.Add(-time.Hour), Purpose: model.LLMPurposeGrade}))

		tracking, err := r.SessionTrackingSince(ctx)
		require.NoError(t, err)
		counting, err := r.CountingSince(ctx)
		require.NoError(t, err)

		assert.True(t, tracking.Equal(at))
		assert.True(t, counting.Equal(at.Add(-time.Hour)))
	})
	t.Run("when deltas are recorded, ListSessionUsage adds them up by the local day they were recorded on, keeping baselines apart, from the day given", func(t *testing.T) {
		r := newTokenUsageRepo(t)
		require.NoError(t, r.SaveSessionTokens(ctx, "s1", nil, []*model.SessionTokenDelta{
			usageDelta("s1", 100, at, true),
			usageDelta("s1", 10, at.Add(time.Minute), false),
			usageDelta("s1", 20, at.Add(2*time.Minute), false),
			usageDelta("s1", 1000, at.AddDate(0, 0, -3), false),
		}))

		rows, err := r.ListSessionUsage(ctx, "2026-12-15")

		require.NoError(t, err)
		require.Len(t, rows, 2)
		byBaseline := map[bool]*model.SessionUsageRow{rows[0].IsBaseline: rows[0], rows[1].IsBaseline: rows[1]}
		assert.Equal(t, &model.SessionUsageRow{
			Day: "2026-12-15", SessionID: "s1", Model: "m", BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", DirectionID: 2,
			IsManagedTask: true, Tokens: model.TokenCounts{Input: 30, Output: 2, CacheRead: 20, CacheCreate: 10}, Turns: 2,
		}, byBaseline[false])
		assert.Equal(t, int64(100), byBaseline[true].Tokens.Input)
		all, err := r.ListSessionUsage(ctx, "")
		require.NoError(t, err)
		assert.Len(t, all, 3)
	})
	t.Run("when calls are recorded, ListLLMCallUsage adds them up by day, purpose and model, counting the failed ones and the time", func(t *testing.T) {
		r := newTokenUsageRepo(t)
		call := func(purpose model.LLMPurpose, ok bool, input int64) *model.LLMCall {
			return &model.LLMCall{
				CalledAt: at, Purpose: purpose, CLI: "claude", Model: "claude-opus-5-5", DirectionID: 3, Tokens: model.TokenCounts{Input: input, CacheCreate: 7},
				Duration: 1500 * time.Millisecond, OK: ok, ReportedCostUSD: 0.25,
			}
		}
		for _, c := range []*model.LLMCall{call(model.LLMPurposeTriage, true, 10), call(model.LLMPurposeTriage, false, 20), call(model.LLMPurposeNotes, true, 30)} {
			require.NoError(t, r.SaveLLMCall(ctx, c))
		}

		rows, err := r.ListLLMCallUsage(ctx, "2026-12-15")

		require.NoError(t, err)
		require.Len(t, rows, 2)
		triage := rows[0]
		if triage.Purpose != model.LLMPurposeTriage {
			triage = rows[1]
		}
		assert.Equal(t, &model.LLMCallUsageRow{
			Day: "2026-12-15", Purpose: model.LLMPurposeTriage, CLI: "claude", Model: "claude-opus-5-5", DirectionID: 3, Calls: 2, FailedCalls: 1,
			Duration: 3 * time.Second, Tokens: model.TokenCounts{Input: 30, CacheCreate: 14}, ReportedCostUSD: 0.5,
		}, triage)
		later, err := r.ListLLMCallUsage(ctx, "2026-12-16")
		require.NoError(t, err)
		assert.Empty(t, later)
	})
	t.Run("when snapshots are saved, ListSessionTitles returns each session's title", func(t *testing.T) {
		r := newTokenUsageRepo(t)
		require.NoError(t, r.SaveSessionTokens(ctx, "s1", []*model.SessionTokenSnapshot{usageSnapshot("s1", "a", 1, at), usageSnapshot("s1", "b", 1, at)}, nil))
		require.NoError(t, r.SaveSessionTokens(ctx, "s2", []*model.SessionTokenSnapshot{usageSnapshot("s2", "a", 1, at)}, nil))

		titles, err := r.ListSessionTitles(ctx)

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"s1": "title s1", "s2": "title s2"}, titles)
	})
	t.Run("when the transaction's function fails, nothing it saved stays", func(t *testing.T) {
		r := newTokenUsageRepo(t)
		failure := errors.New("boom")

		err := r.Transaction(ctx, func(tx repo.TokenUsageRepo) error {
			require.NoError(t, tx.SaveSessionTokens(ctx, "s1", []*model.SessionTokenSnapshot{usageSnapshot("s1", "a", 1, at)}, []*model.SessionTokenDelta{usageDelta("s1", 1, at, false)}))
			return failure
		})

		require.ErrorIs(t, err, failure)
		stored, err := r.ListSessionSnapshots(ctx, []string{"s1"})
		require.NoError(t, err)
		assert.Empty(t, stored)
		rows, err := r.ListSessionUsage(ctx, "")
		require.NoError(t, err)
		assert.Empty(t, rows)
	})
}

// TestModelPriceRepoImpl covers:
// - when model_pricing.json does not exist, lists no price
// - when it lists prices, returns them
// - when a price has no prefix or a negative price, returns ErrBadModelPrice naming the file
func TestModelPriceRepoImpl(t *testing.T) {
	ctx := context.Background()
	newRepo := func(t *testing.T, text string) *repo_impl.ModelPriceRepoImpl {
		path := filepath.Join(t.TempDir(), "model_pricing.json")
		if text != "" {
			require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		}
		return &repo_impl.ModelPriceRepoImpl{ModelPricingDao: &dal.ModelPricingDao{Path: path}}
	}

	t.Run("when model_pricing.json does not exist, lists no price", func(t *testing.T) {
		prices, err := newRepo(t, "").List(ctx)

		require.NoError(t, err)
		assert.Empty(t, prices)
	})
	t.Run("when it lists prices, returns them", func(t *testing.T) {
		prices, err := newRepo(t, `{"models":[{"prefix":"gpt-5.6","input_per_m":1,"output_per_m":8,"cache_read_per_m":0.1}]}`).List(ctx)

		require.NoError(t, err)
		assert.Equal(t, []*model.ModelPrice{{Prefix: "gpt-5.6", InputPerM: 1, OutputPerM: 8, CacheReadPerM: 0.1}}, prices)
	})
	t.Run("when a price has no prefix or a negative price, returns ErrBadModelPrice naming the file", func(t *testing.T) {
		_, err := newRepo(t, `{"models":[{"prefix":"gpt","input_per_m":-1}]}`).List(ctx)

		require.ErrorIs(t, err, model.ErrBadModelPrice)
		assert.Contains(t, err.Error(), "model_pricing.json")
	})
}
