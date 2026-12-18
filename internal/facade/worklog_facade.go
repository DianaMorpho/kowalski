package facade

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type WorklogInput struct {
	// Window is today, 7d, month, 30d or all; empty means today. From and To, as YYYY-MM-DD, take its place.
	Window string `json:"window"`
	From   string `json:"from"`
	To     string `json:"to"`
}

type WorklogSyncInput struct {
	WorklogInput
	// Apply makes the sync command change what it would only show otherwise.
	Apply bool `json:"apply"`
}

type WorklogTotalsView struct {
	UserDurationMs    int64   `json:"userDurationMs"`
	AgentDurationMs   int64   `json:"agentDurationMs"`
	TotalDurationMs   int64   `json:"totalDurationMs"`
	LeverageRatio     float64 `json:"leverageRatio"`
	Interactions      int     `json:"interactions"`
	ActiveSessions    int     `json:"activeSessions"`
	ActiveDirections  int     `json:"activeDirections"`
	ExternalSessions  int     `json:"externalSessions"`
	EstimatedSessions int     `json:"estimatedSessions"`
	TotalTokens       int64   `json:"totalTokens"`
	EstimatedCostUSD  float64 `json:"estimatedCostUsd"`
}

type LeverageImpactView struct {
	Ratio            float64 `json:"ratio"`
	UserDurationMs   int64   `json:"userDurationMs"`
	AgentDurationMs  int64   `json:"agentDurationMs"`
	ActiveDirections int     `json:"activeDirections"`
	ActiveSessions   int     `json:"activeSessions"`
}

type NoiseFilterImpactView struct {
	TotalGraded   int     `json:"totalGraded"`
	FilteredInfo  int     `json:"filteredInfo"`
	SurfacedItems int     `json:"surfacedItems"`
	FilterRate    float64 `json:"filterRate"`
}

type DeputyImpactView struct {
	TotalInterceptions     int  `json:"totalInterceptions"`
	AutoAnswered           int  `json:"autoAnswered"`
	PushedBack             int  `json:"pushedBack"`
	CompletedQuietly       int  `json:"completedQuietly"`
	Escalated              int  `json:"escalated"`
	Ignored                int  `json:"ignored"`
	HistoricalFallbackUsed bool `json:"historicalFallbackUsed"`
}

type DecisionImpactView struct {
	TotalItems      int `json:"totalItems"`
	HandledItems    int `json:"handledItems"`
	SummarizedItems int `json:"summarizedItems"`
	// UrgentItems reached the user in private; NonUrgentItems waited on the queue.
	UrgentItems    int     `json:"urgentItems"`
	NonUrgentItems int     `json:"nonUrgentItems"`
	QuietDMRate    float64 `json:"quietDmRate"`
	// MedianReplyDelayMs is over the Answered session answers the user replied to.
	MedianReplyDelayMs       int64 `json:"medianReplyDelayMs"`
	Answered                 int   `json:"answered"`
	AwayOver30mMedianDelayMs int64 `json:"awayOver30mMedianDelayMs"`
	AwayOver30mAnswered      int   `json:"awayOver30mAnswered"`
}

type MemoryImpactView struct {
	NotesUpdates       int     `json:"notesUpdates"`
	ResolvedComments   int     `json:"resolvedComments"`
	TotalRoutes        int     `json:"totalRoutes"`
	ReusedRoutes       int     `json:"reusedRoutes"`
	ReopenedRoutes     int     `json:"reopenedRoutes"`
	RouteReuseRate     float64 `json:"routeReuseRate"`
	PromptCacheHitRate float64 `json:"promptCacheHitRate"`
}

type MissionImpactView struct {
	Leverage       LeverageImpactView    `json:"leverage"`
	NoiseFilter    NoiseFilterImpactView `json:"noiseFilter"`
	Deputy         DeputyImpactView      `json:"deputy"`
	Decision       DecisionImpactView    `json:"decision"`
	MemoryAndCache MemoryImpactView      `json:"memoryAndCache"`
}

type DailyWorklogView struct {
	Date             string  `json:"date"`
	UserDurationMs   int64   `json:"userDurationMs"`
	AgentDurationMs  int64   `json:"agentDurationMs"`
	LeverageRatio    float64 `json:"leverageRatio"`
	Interactions     int     `json:"interactions"`
	ActiveSessions   int     `json:"activeSessions"`
	ActiveDirections int     `json:"activeDirections"`
}

// SessionWorklogView is one session; taskId is 0 and status empty for a session that runs no task. effortSource is
// estimated, external or mixed.
type SessionWorklogView struct {
	SessionID        string  `json:"sessionId"`
	TaskID           int64   `json:"taskId"`
	Title            string  `json:"title"`
	ExternalRef      string  `json:"externalRef"`
	Status           string  `json:"status"`
	BotName          string  `json:"botName"`
	NodeID           string  `json:"nodeId"`
	EffortSource     string  `json:"effortSource"`
	UserDurationMs   int64   `json:"userDurationMs"`
	AgentDurationMs  int64   `json:"agentDurationMs"`
	Interactions     int     `json:"interactions"`
	TotalTokens      int64   `json:"totalTokens"`
	EstimatedCostUSD float64 `json:"estimatedCostUsd"`
	LatestSummary    string  `json:"latestSummary"`
}

// DirectionWorklogView with directionId 0 is the sessions of no direction.
type DirectionWorklogView struct {
	DirectionID      int64                 `json:"directionId"`
	DirectionName    string                `json:"directionName"`
	ExternalRef      string                `json:"externalRef"`
	UserDurationMs   int64                 `json:"userDurationMs"`
	AgentDurationMs  int64                 `json:"agentDurationMs"`
	LeverageRatio    float64               `json:"leverageRatio"`
	Interactions     int                   `json:"interactions"`
	SessionCount     int                   `json:"sessionCount"`
	TotalTokens      int64                 `json:"totalTokens"`
	EstimatedCostUSD float64               `json:"estimatedCostUsd"`
	Items            []*SessionWorklogView `json:"items"`
}

// WorklogView is the worklog of the days from to to, both included; from is empty for the window all.
type WorklogView struct {
	Window                   string                  `json:"window"`
	From                     string                  `json:"from"`
	To                       string                  `json:"to"`
	SyncConfigured           bool                    `json:"syncConfigured"`
	ExternalSourceConfigured bool                    `json:"externalSourceConfigured"`
	Warnings                 []string                `json:"warnings"`
	Totals                   *WorklogTotalsView      `json:"totals"`
	Impact                   *MissionImpactView      `json:"impact"`
	Daily                    []*DailyWorklogView     `json:"daily"`
	ByDirection              []*DirectionWorklogView `json:"byDirection"`
}

type WorklogSyncItemView struct {
	Direction   string `json:"direction"`
	ExternalRef string `json:"externalRef"`
	Action      string `json:"action"`
	Detail      string `json:"detail"`
	Status      string `json:"status"`
	Error       string `json:"error"`
}

type WorklogSyncView struct {
	OK      bool                   `json:"ok"`
	Mode    string                 `json:"mode"`
	Summary string                 `json:"summary"`
	Items   []*WorklogSyncItemView `json:"items"`
}

type WorklogFacade struct {
	WorklogService service.WorklogService
}

func (f *WorklogFacade) Worklog(ctx context.Context, input *WorklogInput) (*WorklogView, error) {
	report, err := f.WorklogService.Report(ctx, &model.WorklogQuery{Window: input.Window, From: input.From, To: input.To})
	if err != nil {
		return nil, err
	}
	return toWorklogView(report), nil
}

// Sync hands the worklog of the input's days, as Worklog shows it, to the worklog sync command; without apply the
// command only says what it would change.
func (f *WorklogFacade) Sync(ctx context.Context, input *WorklogSyncInput) (*WorklogSyncView, error) {
	if !f.WorklogService.SyncConfigured() {
		return nil, model.ErrWorklogSyncNotConfigured
	}
	view, err := f.Worklog(ctx, &input.WorklogInput)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(view)
	if err != nil {
		return nil, fmt.Errorf("encode the worklog to sync: %w", err)
	}
	result, err := f.WorklogService.Sync(ctx, model.SyncModeOf(input.Apply), data)
	if err != nil {
		return nil, err
	}
	return &WorklogSyncView{
		OK:      result.OK,
		Mode:    string(result.Mode),
		Summary: result.Summary,
		Items: xslices.Map(result.Items, func(item *model.WorklogSyncItem) *WorklogSyncItemView {
			return &WorklogSyncItemView{
				Direction:   item.Direction,
				ExternalRef: item.ExternalRef,
				Action:      item.Action,
				Detail:      item.Detail,
				Status:      item.Status,
				Error:       item.Error,
			}
		}),
	}, nil
}

func toWorklogView(report *model.WorklogReport) *WorklogView {
	totals := report.Totals
	view := &WorklogView{
		Window:                   report.Range.Window,
		From:                     report.Range.FirstDay,
		To:                       report.Range.LastDay,
		SyncConfigured:           report.SyncConfigured,
		ExternalSourceConfigured: report.ExternalSourceConfigured,
		Warnings:                 append([]string{}, report.Warnings...),
		Totals: &WorklogTotalsView{
			UserDurationMs:    totals.User.Milliseconds(),
			AgentDurationMs:   totals.Agent.Milliseconds(),
			TotalDurationMs:   (totals.User + totals.Agent).Milliseconds(),
			LeverageRatio:     totals.LeverageRatio(),
			Interactions:      totals.Interactions,
			ActiveSessions:    totals.ActiveSessions,
			ActiveDirections:  totals.ActiveDirections,
			ExternalSessions:  totals.ExternalSessions,
			EstimatedSessions: totals.EstimatedSessions,
			TotalTokens:       totals.Tokens,
			EstimatedCostUSD:  totals.CostUSD,
		},
		Daily: xslices.Map(report.Daily, func(day *model.DailyWorklog) *DailyWorklogView {
			return &DailyWorklogView{
				Date:             day.Day,
				UserDurationMs:   day.User.Milliseconds(),
				AgentDurationMs:  day.Agent.Milliseconds(),
				LeverageRatio:    day.LeverageRatio(),
				Interactions:     day.Interactions,
				ActiveSessions:   day.ActiveSessions,
				ActiveDirections: day.ActiveDirections,
			}
		}),
		ByDirection: xslices.Map(report.ByDirection, toDirectionWorklogView),
	}
	if report.Impact != nil {
		view.Impact = toMissionImpactView(report.Impact)
	}
	return view
}

func toDirectionWorklogView(direction *model.DirectionWorklog) *DirectionWorklogView {
	return &DirectionWorklogView{
		DirectionID:      direction.DirectionID,
		DirectionName:    direction.Name,
		ExternalRef:      string(direction.ExternalRef),
		UserDurationMs:   direction.User.Milliseconds(),
		AgentDurationMs:  direction.Agent.Milliseconds(),
		LeverageRatio:    direction.LeverageRatio(),
		Interactions:     direction.Interactions,
		SessionCount:     len(direction.Items),
		TotalTokens:      direction.Tokens,
		EstimatedCostUSD: direction.CostUSD,
		Items: xslices.Map(direction.Items, func(item *model.SessionWorklog) *SessionWorklogView {
			return &SessionWorklogView{
				SessionID:        item.SessionID,
				TaskID:           item.TaskID,
				Title:            item.Title,
				ExternalRef:      string(item.ExternalRef),
				Status:           item.Status,
				BotName:          item.BotName,
				NodeID:           item.NodeID,
				EffortSource:     string(item.Source),
				UserDurationMs:   item.User.Milliseconds(),
				AgentDurationMs:  item.Agent.Milliseconds(),
				Interactions:     item.Interactions,
				TotalTokens:      item.Tokens,
				EstimatedCostUSD: item.CostUSD,
				LatestSummary:    item.LatestSummary,
			}
		}),
	}
}

func toMissionImpactView(impact *model.MissionImpact) *MissionImpactView {
	leverage, noise, deputy, decision, memory := impact.Leverage, impact.NoiseFilter, impact.Deputy, impact.Decision, impact.MemoryAndCache
	return &MissionImpactView{
		Leverage: LeverageImpactView{
			Ratio:            leverage.LeverageRatio(),
			UserDurationMs:   leverage.User.Milliseconds(),
			AgentDurationMs:  leverage.Agent.Milliseconds(),
			ActiveDirections: leverage.ActiveDirections,
			ActiveSessions:   leverage.ActiveSessions,
		},
		NoiseFilter: NoiseFilterImpactView{
			TotalGraded:   noise.TotalGraded,
			FilteredInfo:  noise.FilteredInfo,
			SurfacedItems: noise.SurfacedItems(),
			FilterRate:    noise.FilterRate(),
		},
		Deputy: DeputyImpactView{
			TotalInterceptions:     deputy.TotalInterceptions(),
			AutoAnswered:           deputy.AutoAnswered,
			PushedBack:             deputy.PushedBack,
			CompletedQuietly:       deputy.CompletedQuietly,
			Escalated:              deputy.Escalated,
			Ignored:                deputy.Ignored,
			HistoricalFallbackUsed: deputy.HistoricalFallbackUsed,
		},
		Decision: DecisionImpactView{
			TotalItems:               decision.TotalItems,
			HandledItems:             decision.HandledItems,
			SummarizedItems:          decision.SummarizedItems,
			UrgentItems:              decision.UrgentItems,
			NonUrgentItems:           decision.NonUrgentItems(),
			QuietDMRate:              decision.QuietRate(),
			MedianReplyDelayMs:       decision.MedianReplyDelay.Milliseconds(),
			Answered:                 decision.Answered,
			AwayOver30mMedianDelayMs: decision.AwayLongMedianDelay.Milliseconds(),
			AwayOver30mAnswered:      decision.AwayLongAnswered,
		},
		MemoryAndCache: MemoryImpactView{
			NotesUpdates:       memory.NotesUpdates,
			ResolvedComments:   memory.ResolvedComments,
			TotalRoutes:        memory.TotalRoutes,
			ReusedRoutes:       memory.ReusedRoutes,
			ReopenedRoutes:     memory.ReopenedRoutes,
			RouteReuseRate:     memory.RouteReuseRate(),
			PromptCacheHitRate: memory.PromptCacheHitRate(),
		},
	}
}
