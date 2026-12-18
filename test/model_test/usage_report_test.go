package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// TestPriceTable covers:
// - when several prefixes start the model's name, prices it by the longest, ignoring case and spaces
// - when the user gives a price for a prefix the defaults have, the user's price wins
// - when tokens are priced, each kind costs its own price per million, cache reads and writes apart from the input
// - when no prefix starts the model's name or the name is empty, the model has no price
// - when a price has no prefix or a price below zero, it is not valid
func TestPriceTable(t *testing.T) {
	t.Run("when several prefixes start the model's name, prices it by the longest, ignoring case and spaces", func(t *testing.T) {
		table := model.NewPriceTable([]*model.ModelPrice{{Prefix: " Gemini-4 ", InputPerM: 1}, {Prefix: "gemini-4-neon", InputPerM: 2}})

		price, found := table.Match("GEMINI-4-NEON-high")

		require.True(t, found)
		assert.Equal(t, 2.0, price.InputPerM)
		price, found = table.Match("claude-opus-5-5[1m]")
		require.True(t, found)
		assert.Equal(t, "claude-opus-5-5", price.Prefix)
	})
	t.Run("when the user gives a price for a prefix the defaults have, the user's price wins", func(t *testing.T) {
		table := model.NewPriceTable([]*model.ModelPrice{{Prefix: "claude-opus-5-5", InputPerM: 1, OutputPerM: 2}})

		price, found := table.Match("claude-opus-5-5")

		require.True(t, found)
		assert.Equal(t, 1.0, price.InputPerM)
	})
	t.Run("when tokens are priced, each kind costs its own price per million, cache reads and writes apart from the input", func(t *testing.T) {
		price := &model.ModelPrice{Prefix: "m", InputPerM: 4, OutputPerM: 20, CacheReadPerM: 0.2, CacheCreatePerM: 8}

		cost := price.Cost(model.TokenCounts{Input: 1_000_000, Output: 500_000, CacheRead: 10_000_000, CacheCreate: 250_000})

		assert.InDelta(t, 4+10+2+2, cost, 1e-9)
	})
	t.Run("when no prefix starts the model's name or the name is empty, the model has no price", func(t *testing.T) {
		table := model.NewPriceTable(nil)

		_, found := table.Match("gpt-5.6-terra")
		assert.False(t, found)
		_, found = table.Match("")
		assert.False(t, found)
	})
	t.Run("when a price has no prefix or a price below zero, it is not valid", func(t *testing.T) {
		assert.ErrorIs(t, (&model.ModelPrice{Prefix: " "}).Validate(), model.ErrBadModelPrice)
		assert.ErrorIs(t, (&model.ModelPrice{Prefix: "m", CacheReadPerM: -1}).Validate(), model.ErrBadModelPrice)
		assert.NoError(t, (&model.ModelPrice{Prefix: "m"}).Validate())
	})
}

var reportNow = time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)

func newUsageInput(window model.UsageWindow) *model.UsageInput {
	return &model.UsageInput{
		Window: window,
		Now:    reportNow,
		Prices: model.NewPriceTable([]*model.ModelPrice{{Prefix: "worker-model", InputPerM: 1, OutputPerM: 10, CacheReadPerM: 0.1, CacheCreatePerM: 2}}),
		SessionRows: []*model.SessionUsageRow{
			// A month-old session Kowalski first saw today: its baseline counts for no day.
			{Day: "2026-12-15", SessionID: "old", Model: "worker-model", BotAppID: "cli_claude", BotName: "Claude", IsBaseline: true, Tokens: tokens(50_000_000, 0, 0, 0)},
			{Day: "2026-12-15", SessionID: "s1", Model: "worker-model", BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", DirectionID: 1, IsManagedTask: true, Tokens: tokens(1_000_000, 100_000, 3_000_000, 0)},
			{Day: "2026-12-14", SessionID: "s1", Model: "worker-model", BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", DirectionID: 1, IsManagedTask: true, Tokens: tokens(1_000_000, 0, 0, 0)},
			{Day: "2026-12-15", SessionID: "s2", Model: "gpt-unpriced", BotAppID: "cli_codex", BotName: "Codex", CLI: "codex", Tokens: tokens(500, 50, 0, 0)},
			{Day: "2026-12-15", SessionID: "k1", Model: "claude-haiku-5-5", BotAppID: "cli_kowalski", BotName: "Kowalski", IsKowalskiBot: true, Tokens: tokens(1_000_000, 0, 0, 0)},
			{Day: "2026-11-20", SessionID: "s1", Model: "worker-model", BotAppID: "cli_claude", BotName: "Claude", DirectionID: 1, Tokens: tokens(7_000_000, 0, 0, 0)},
		},
		CallRows: []*model.LLMCallUsageRow{
			{Day: "2026-12-15", Purpose: model.LLMPurposeTriage, CLI: "claude", Model: "claude-opus-5-5", DirectionID: 2, Calls: 3, FailedCalls: 1, Duration: 90 * time.Second, Tokens: tokens(1_000_000, 0, 0, 0)},
			{Day: "2026-12-15", Purpose: model.LLMPurposeGrade, CLI: "agy", Model: "", SessionID: "s2", Estimated: true, Calls: 2, Tokens: tokens(4000, 100, 0, 0)},
			{Day: "2026-12-15", Purpose: model.LLMPurposeSummary, CLI: "claude", Model: "claude-unlisted", Calls: 1, Tokens: tokens(10, 10, 0, 0), ReportedCostUSD: 0.5},
		},
		MonthlyBudgetUSD:    100,
		SessionDirectionIDs: map[string]int64{"s2": 2},
		DirectionNames:      map[int64]string{1: "proj", 2: "infra"},
		SessionTitles:       map[string]string{"s1": "补单测", "s2": "查延迟"},
		CountingSince:       time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
	}
}

func findBy[T any](t *testing.T, list []T, match func(T) bool) T {
	t.Helper()
	for _, item := range list {
		if match(item) {
			return item
		}
	}
	require.FailNow(t, "not found")
	var zero T
	return zero
}

// TestBuildUsageReport covers:
// - when the window is 7d, adds up its days without baselines, prices each model and counts the month for the budget
// - when the window is all, adds the baselines to the totals but to no day
// - when the usage is split by role, Kowalski's calls, its bot's sessions and the worker bots' sessions each add up
// - when Kowalski's calls are split by purpose, every purpose shows with its calls, failures, time and cost, and estimated tokens are marked
// - when the usage is split by bot, Kowalski's calls make one row and each bot's sessions another
// - when the usage is split by model, a model without a price shows without one and counts as unpriced
// - when usage names no model, as agy's calls do, it shows by model apart for each CLI, and the summary names the CLIs instead of an unpriced model
// - when the usage is split by direction, a session's current direction wins over the recorded one, a call takes its session's, and the rest has none
// - when the daily usage is listed, each day of the window shows, the empty ones too, by role
// - when the top sessions are listed, the costliest comes first with its title, models, direction and task mark
// - when the window has no usage, every total is zero and each day of the window shows empty
func TestBuildUsageReport(t *testing.T) {
	t.Run("when the window is 7d, adds up its days without baselines, prices each model and counts the month for the budget", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindow7Days))

		assert.Equal(t, "2026-12-09", report.FirstDay)
		assert.Equal(t, "2026-12-15", report.LastDay)
		summary := report.Summary
		assert.Equal(t, int64(2_000_000+100_000+3_000_000+550+1_000_000+1_000_000+4100+20), summary.Tokens.Total())
		// worker-model: 2M input $2 + 0.1M output $1 + 3M cache read $0.3; haiku 1M input $0.1; opus 1M input $4; summary reported $0.5.
		assert.InDelta(t, 2+1+0.3+0.1+4+0.5, summary.CostUSD, 1e-9)
		assert.InDelta(t, 7.9, summary.MonthCostUSD, 1e-9, "the month counts 12-01 on, the 11-20 usage not")
		assert.InDelta(t, 0.079, summary.BudgetRatio(), 1e-9)
		assert.InDelta(t, 0.1+4+0.5, summary.KowalskiCostUSD, 1e-9)
		assert.InDelta(t, 4.6/7.9, summary.KowalskiShare(), 1e-9)
		assert.Equal(t, []string{"gpt-unpriced"}, summary.UnpricedModels)
		assert.Equal(t, []string{"agy"}, summary.UnnamedModelCLIs)
		assert.Equal(t, int64(550+4100), summary.UnpricedTokens)
		assert.Equal(t, int64(4100), summary.EstimatedTokens)
		assert.Zero(t, summary.BaselineTokens)
		assert.Equal(t, time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), summary.CountingSince)
	})
	t.Run("when the window is all, adds the baselines to the totals but to no day", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindowAll))

		assert.Equal(t, "2026-11-20", report.FirstDay)
		assert.Equal(t, int64(50_000_000), report.Summary.BaselineTokens)
		today := findBy(t, report.Daily, func(day *model.DailyUsage) bool { return day.Day == "2026-12-15" })
		assert.Equal(t, int64(1_000_000+100_000+3_000_000+550), today.Roles[model.UsageRoleWorker].Tokens.Total())
		assert.Len(t, report.Daily, 26)
	})
	t.Run("when the usage is split by role, Kowalski's calls, its bot's sessions and the worker bots' sessions each add up", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindowToday))

		require.Len(t, report.ByRole, 3)
		assert.Equal(t, model.UsageRoleDaemon, report.ByRole[0].Role)
		assert.Equal(t, int64(1_004_120), report.ByRole[0].Tokens.Total())
		assert.Equal(t, model.UsageRoleKowalskiBot, report.ByRole[1].Role)
		assert.Equal(t, 1, report.ByRole[1].Sessions)
		assert.Equal(t, model.UsageRoleWorker, report.ByRole[2].Role)
		assert.Equal(t, 2, report.ByRole[2].Sessions)
	})
	t.Run("when Kowalski's calls are split by purpose, every purpose shows with its calls, failures, time and cost, and estimated tokens are marked", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindowToday))

		require.Len(t, report.ByDaemonPurpose, 7)
		assert.Equal(t, model.LLMPurposes(), xslices.Map(report.ByDaemonPurpose, func(usage *model.PurposeUsage) model.LLMPurpose { return usage.Purpose }))
		triage := report.ByDaemonPurpose[0]
		assert.Equal(t, int64(3), triage.Calls)
		assert.Equal(t, int64(1), triage.FailedCalls)
		assert.Equal(t, 90*time.Second, triage.Duration)
		assert.InDelta(t, 4.0, triage.CostUSD, 1e-9)
		grade := findBy(t, report.ByDaemonPurpose, func(usage *model.PurposeUsage) bool { return usage.Purpose == model.LLMPurposeGrade })
		assert.Equal(t, int64(4100), grade.EstimatedTokens)
		notes := findBy(t, report.ByDaemonPurpose, func(usage *model.PurposeUsage) bool { return usage.Purpose == model.LLMPurposeNotes })
		assert.Zero(t, notes.Calls)
	})
	t.Run("when the usage is split by bot, Kowalski's calls make one row and each bot's sessions another", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindowToday))

		require.Len(t, report.ByBot, 4)
		daemon := findBy(t, report.ByBot, func(usage *model.BotUsage) bool { return usage.Role == model.UsageRoleDaemon })
		assert.Empty(t, daemon.BotAppID)
		assert.Zero(t, daemon.Sessions)
		claude := findBy(t, report.ByBot, func(usage *model.BotUsage) bool { return usage.BotAppID == "cli_claude" })
		assert.Equal(t, "Claude", claude.BotName)
		assert.Equal(t, 1, claude.Sessions)
		assert.Equal(t, model.UsageRoleDaemon, report.ByBot[0].Role, "the costliest comes first")
	})
	t.Run("when the usage is split by model, a model without a price shows without one and counts as unpriced", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindowToday))

		gpt := findBy(t, report.ByModel, func(usage *model.ModelUsage) bool { return usage.Model == "gpt-unpriced" })
		assert.Nil(t, gpt.Price)
		assert.Equal(t, int64(550), gpt.UnpricedTokens)
		worker := findBy(t, report.ByModel, func(usage *model.ModelUsage) bool { return usage.Model == "worker-model" })
		require.NotNil(t, worker.Price)
		assert.InDelta(t, 0.75, worker.Tokens.CacheHitRate(), 1e-9)
		summary := findBy(t, report.ByModel, func(usage *model.ModelUsage) bool { return usage.Model == "claude-unlisted" })
		assert.Nil(t, summary.Price)
		assert.InDelta(t, 0.5, summary.CostUSD, 1e-9, "a call to a model without a price costs what the CLI reported")
		assert.Zero(t, summary.UnpricedTokens)
	})
	t.Run("when usage names no model, as agy's calls do, it shows by model apart for each CLI, and the summary names the CLIs instead of an unpriced model", func(t *testing.T) {
		input := newUsageInput(model.UsageWindowToday)
		input.SessionRows = append(input.SessionRows, &model.SessionUsageRow{Day: "2026-12-15", SessionID: "s3", BotAppID: "cli_codex", BotName: "Codex", CLI: "codex", Tokens: tokens(7, 0, 0, 0)})

		report := model.BuildUsageReport(input)

		agy := findBy(t, report.ByModel, func(usage *model.ModelUsage) bool { return usage.Model == "" && usage.CLI == "agy" })
		assert.Equal(t, int64(4100), agy.UnpricedTokens)
		codex := findBy(t, report.ByModel, func(usage *model.ModelUsage) bool { return usage.Model == "" && usage.CLI == "codex" })
		assert.Equal(t, int64(7), codex.Tokens.Total())
		assert.Empty(t, findBy(t, report.ByModel, func(usage *model.ModelUsage) bool { return usage.Model == "worker-model" }).CLI)
		assert.Equal(t, []string{"agy", "codex"}, report.Summary.UnnamedModelCLIs)
		assert.NotContains(t, report.Summary.UnpricedModels, "")
	})
	t.Run("when the usage is split by direction, a session's current direction wins over the recorded one, a call takes its session's, and the rest has none", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindowToday))

		proj := findBy(t, report.ByDirection, func(usage *model.DirectionUsage) bool { return usage.Name == "proj" })
		assert.Equal(t, int64(4_100_000), proj.Tokens.Total())
		infra := findBy(t, report.ByDirection, func(usage *model.DirectionUsage) bool { return usage.Name == "infra" })
		assert.Equal(t, int64(1_000_000+550+4100), infra.Tokens.Total())
		none := findBy(t, report.ByDirection, func(usage *model.DirectionUsage) bool { return usage.DirectionID == 0 })
		assert.Equal(t, int64(1_000_000+20), none.Tokens.Total())
	})
	t.Run("when the daily usage is listed, each day of the window shows, the empty ones too, by role", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindow7Days))

		require.Len(t, report.Daily, 7)
		assert.Equal(t, "2026-12-09", report.Daily[0].Day)
		assert.Zero(t, report.Daily[0].Roles[model.UsageRoleWorker].Tokens.Total())
		yesterday := report.Daily[5]
		assert.Equal(t, "2026-12-14", yesterday.Day)
		assert.Equal(t, int64(1_000_000), yesterday.Roles[model.UsageRoleWorker].Tokens.Total())
		today := report.Daily[6]
		assert.InDelta(t, 4.5, today.Roles[model.UsageRoleDaemon].CostUSD, 1e-9)
		assert.InDelta(t, 0.1, today.Roles[model.UsageRoleKowalskiBot].CostUSD, 1e-9)
	})
	t.Run("when the top sessions are listed, the costliest comes first with its title, models, direction and task mark", func(t *testing.T) {
		report := model.BuildUsageReport(newUsageInput(model.UsageWindow7Days))

		require.Len(t, report.TopSessions, 3)
		top := report.TopSessions[0]
		assert.Equal(t, "s1", top.SessionID)
		assert.Equal(t, "补单测", top.Title)
		assert.Equal(t, []string{"worker-model"}, top.Models)
		assert.Equal(t, "proj", top.DirectionName)
		assert.True(t, top.IsManagedTask)
		assert.InDelta(t, 3.3, top.CostUSD, 1e-9)
		assert.Equal(t, "k1", report.TopSessions[1].SessionID)
		assert.True(t, report.TopSessions[1].IsKowalskiBot)
	})
	t.Run("when the window has no usage, every total is zero and each day of the window shows empty", func(t *testing.T) {
		report := model.BuildUsageReport(&model.UsageInput{Window: model.UsageWindowToday, Now: reportNow})

		assert.Zero(t, report.Summary.Tokens.Total())
		assert.Zero(t, report.Summary.KowalskiShare())
		assert.Zero(t, report.Summary.BudgetRatio())
		assert.Len(t, report.ByRole, 3)
		assert.Len(t, report.Daily, 1)
		assert.Empty(t, report.TopSessions)
	})
}
