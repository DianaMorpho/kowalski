package facade

import (
	"context"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type UsageTokensView struct {
	Input       int64 `json:"input"`
	Output      int64 `json:"output"`
	CacheRead   int64 `json:"cacheRead"`
	CacheCreate int64 `json:"cacheCreate"`
	Total       int64 `json:"total"`
}

type UsageTotalsView struct {
	Tokens  UsageTokensView `json:"tokens"`
	CostUSD float64         `json:"costUsd"`
	// CacheHitRate is cacheRead / (input + cacheRead + cacheCreate).
	CacheHitRate float64 `json:"cacheHitRate"`
	// UnpricedTokens are the tokens of models without a price, which costUsd leaves out.
	UnpricedTokens int64 `json:"unpricedTokens"`
	// EstimatedTokens are the tokens Kowalski estimated from the text, because the LLM reported none.
	EstimatedTokens int64 `json:"estimatedTokens"`
}

type UsageSummaryView struct {
	UsageTotalsView
	MonthlyBudgetUSD float64 `json:"monthlyBudgetUsd"`
	// MonthCostUSD is what this calendar month cost so far, whatever the window.
	MonthCostUSD float64 `json:"monthCostUsd"`
	// BudgetRatio is monthCostUsd / monthlyBudgetUsd, 0 without a budget.
	BudgetRatio     float64 `json:"budgetRatio"`
	KowalskiCostUSD float64 `json:"kowalskiCostUsd"`
	KowalskiTokens  int64   `json:"kowalskiTokens"`
	// KowalskiShare is Kowalski's own share of the cost, or of the tokens when nothing has a price.
	KowalskiShare  float64  `json:"kowalskiShare"`
	UnpricedModels []string `json:"unpricedModels"`
	// UnnamedModelCLIs are the CLIs whose usage named no model, so it has no price.
	UnnamedModelCLIs []string `json:"unnamedModelClis"`
	// BaselineTokens are what sessions used before Kowalski started counting; only the all window includes them.
	BaselineTokens int64     `json:"baselineTokens"`
	CountingSince  time.Time `json:"countingSince,omitzero"`
}

type UsageRoleView struct {
	Role     string `json:"role"`
	Sessions int    `json:"sessions"`
	UsageTotalsView
}

type UsagePurposeView struct {
	Purpose     string `json:"purpose"`
	Calls       int64  `json:"calls"`
	FailedCalls int64  `json:"failedCalls"`
	DurationMs  int64  `json:"durationMs"`
	UsageTotalsView
}

// UsageBotView is one bot's sessions, or, with the role daemon, Kowalski's own LLM calls.
type UsageBotView struct {
	Role     string `json:"role"`
	BotAppID string `json:"botAppId,omitempty"`
	BotName  string `json:"botName,omitempty"`
	Sessions int    `json:"sessions"`
	UsageTotalsView
}

type ModelPriceView struct {
	Prefix          string  `json:"prefix"`
	InputPerM       float64 `json:"inputPerM"`
	OutputPerM      float64 `json:"outputPerM"`
	CacheReadPerM   float64 `json:"cacheReadPerM"`
	CacheCreatePerM float64 `json:"cacheCreatePerM"`
}

type UsageModelView struct {
	Model string `json:"model"`
	// CLI is set only on the usage that named no model, which shows apart for each CLI.
	CLI string `json:"cli,omitempty"`
	// Price is missing for a model without a price.
	Price *ModelPriceView `json:"price,omitempty"`
	UsageTotalsView
}

// UsageDirectionView with directionId 0 is the usage of no direction.
type UsageDirectionView struct {
	DirectionID int64  `json:"directionId"`
	Name        string `json:"name"`
	UsageTotalsView
}

type UsageDayRoleView struct {
	Tokens  int64   `json:"tokens"`
	CostUSD float64 `json:"costUsd"`
}

type UsageDayView struct {
	Day         string            `json:"day"`
	Daemon      *UsageDayRoleView `json:"daemon"`
	KowalskiBot *UsageDayRoleView `json:"kowalskiBot"`
	Worker      *UsageDayRoleView `json:"worker"`
}

type UsageSessionView struct {
	SessionID     string   `json:"sessionId"`
	Title         string   `json:"title"`
	BotAppID      string   `json:"botAppId"`
	BotName       string   `json:"botName"`
	CLI           string   `json:"cli"`
	Models        []string `json:"models"`
	DirectionName string   `json:"direction"`
	IsKowalskiBot bool     `json:"isKowalskiBot"`
	IsManagedTask bool     `json:"isManagedTask"`
	UsageTotalsView
}

type UsageView struct {
	Window          string                `json:"window"`
	FirstDay        string                `json:"firstDay"`
	LastDay         string                `json:"lastDay"`
	Summary         *UsageSummaryView     `json:"summary"`
	ByRole          []*UsageRoleView      `json:"byRole"`
	ByDaemonPurpose []*UsagePurposeView   `json:"byDaemonPurpose"`
	ByBot           []*UsageBotView       `json:"byBot"`
	ByModel         []*UsageModelView     `json:"byModel"`
	ByDirection     []*UsageDirectionView `json:"byDirection"`
	Daily           []*UsageDayView       `json:"daily"`
	TopSessions     []*UsageSessionView   `json:"topSessions"`
}

type UsageFacade struct {
	UsageService service.UsageService
}

// Usage reports the usage of the window: today, 7d, month, 30d or all; empty means 7d.
func (f *UsageFacade) Usage(ctx context.Context, window string) (*UsageView, error) {
	parsed, err := model.ParseUsageWindow(strings.TrimSpace(window))
	if err != nil {
		return nil, err
	}
	report, err := f.UsageService.Report(ctx, parsed)
	if err != nil {
		return nil, err
	}
	return toUsageView(report), nil
}

func toUsageView(report *model.UsageReport) *UsageView {
	summary := report.Summary
	return &UsageView{
		Window:   string(report.Window),
		FirstDay: report.FirstDay,
		LastDay:  report.LastDay,
		Summary: &UsageSummaryView{
			UsageTotalsView:  toUsageTotalsView(&summary.UsageTotals),
			MonthlyBudgetUSD: summary.MonthlyBudgetUSD,
			MonthCostUSD:     summary.MonthCostUSD,
			BudgetRatio:      summary.BudgetRatio(),
			KowalskiCostUSD:  summary.KowalskiCostUSD,
			KowalskiTokens:   summary.KowalskiTokens,
			KowalskiShare:    summary.KowalskiShare(),
			UnpricedModels:   append([]string{}, summary.UnpricedModels...),
			UnnamedModelCLIs: append([]string{}, summary.UnnamedModelCLIs...),
			BaselineTokens:   summary.BaselineTokens,
			CountingSince:    summary.CountingSince,
		},
		ByRole: xslices.Map(report.ByRole, func(usage *model.RoleUsage) *UsageRoleView {
			return &UsageRoleView{Role: string(usage.Role), Sessions: usage.Sessions, UsageTotalsView: toUsageTotalsView(&usage.UsageTotals)}
		}),
		ByDaemonPurpose: xslices.Map(report.ByDaemonPurpose, func(usage *model.PurposeUsage) *UsagePurposeView {
			return &UsagePurposeView{
				Purpose:         string(usage.Purpose),
				Calls:           usage.Calls,
				FailedCalls:     usage.FailedCalls,
				DurationMs:      usage.Duration.Milliseconds(),
				UsageTotalsView: toUsageTotalsView(&usage.UsageTotals),
			}
		}),
		ByBot: xslices.Map(report.ByBot, func(usage *model.BotUsage) *UsageBotView {
			return &UsageBotView{
				Role:            string(usage.Role),
				BotAppID:        usage.BotAppID,
				BotName:         usage.BotName,
				Sessions:        usage.Sessions,
				UsageTotalsView: toUsageTotalsView(&usage.UsageTotals),
			}
		}),
		ByModel: xslices.Map(report.ByModel, func(usage *model.ModelUsage) *UsageModelView {
			view := &UsageModelView{Model: usage.Model, CLI: usage.CLI, UsageTotalsView: toUsageTotalsView(&usage.UsageTotals)}
			if price := usage.Price; price != nil {
				view.Price = &ModelPriceView{
					Prefix:          price.Prefix,
					InputPerM:       price.InputPerM,
					OutputPerM:      price.OutputPerM,
					CacheReadPerM:   price.CacheReadPerM,
					CacheCreatePerM: price.CacheCreatePerM,
				}
			}
			return view
		}),
		ByDirection: xslices.Map(report.ByDirection, func(usage *model.DirectionUsage) *UsageDirectionView {
			return &UsageDirectionView{DirectionID: usage.DirectionID, Name: usage.Name, UsageTotalsView: toUsageTotalsView(&usage.UsageTotals)}
		}),
		Daily: xslices.Map(report.Daily, func(usage *model.DailyUsage) *UsageDayView {
			return &UsageDayView{
				Day:         usage.Day,
				Daemon:      toUsageDayRoleView(usage.Roles[model.UsageRoleDaemon]),
				KowalskiBot: toUsageDayRoleView(usage.Roles[model.UsageRoleKowalskiBot]),
				Worker:      toUsageDayRoleView(usage.Roles[model.UsageRoleWorker]),
			}
		}),
		TopSessions: xslices.Map(report.TopSessions, func(usage *model.SessionUsage) *UsageSessionView {
			return &UsageSessionView{
				SessionID:       usage.SessionID,
				Title:           usage.Title,
				BotAppID:        usage.BotAppID,
				BotName:         usage.BotName,
				CLI:             usage.CLI,
				Models:          append([]string{}, usage.Models...),
				DirectionName:   usage.DirectionName,
				IsKowalskiBot:   usage.IsKowalskiBot,
				IsManagedTask:   usage.IsManagedTask,
				UsageTotalsView: toUsageTotalsView(&usage.UsageTotals),
			}
		}),
	}
}

func toUsageTotalsView(totals *model.UsageTotals) UsageTotalsView {
	return UsageTotalsView{
		Tokens: UsageTokensView{
			Input:       totals.Tokens.Input,
			Output:      totals.Tokens.Output,
			CacheRead:   totals.Tokens.CacheRead,
			CacheCreate: totals.Tokens.CacheCreate,
			Total:       totals.Tokens.Total(),
		},
		CostUSD:         totals.CostUSD,
		CacheHitRate:    totals.Tokens.CacheHitRate(),
		UnpricedTokens:  totals.UnpricedTokens,
		EstimatedTokens: totals.EstimatedTokens,
	}
}

func toUsageDayRoleView(totals *model.UsageTotals) *UsageDayRoleView {
	return &UsageDayRoleView{Tokens: totals.Tokens.Total(), CostUSD: totals.CostUSD}
}
