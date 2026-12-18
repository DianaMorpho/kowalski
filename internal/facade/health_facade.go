package facade

import (
	"context"
	"errors"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type RoundStepView struct {
	Step    string `json:"step"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped"`
	Error   string `json:"error,omitempty"`
}

type RoundStatusView struct {
	Kind       string           `json:"kind"`
	StartedAt  time.Time        `json:"startedAt"`
	DurationMs int64            `json:"durationMs"`
	Summary    string           `json:"summary"`
	Failed     bool             `json:"failed"`
	Steps      []*RoundStepView `json:"steps"`
}

type LLMSettingsView struct {
	CLI       string `json:"cli"`
	Model     string `json:"model,omitempty"`
	BaseURL   string `json:"baseUrl,omitempty"`
	APIKeyEnv string `json:"apiKeyEnv,omitempty"`
	APIKeySet bool   `json:"apiKeySet"`
}

type BotmuxStatusView struct {
	Reachable            bool     `json:"reachable"`
	Sessions             int      `json:"sessions"`
	UnreachableBotAppIDs []string `json:"unreachableBotAppIds"`
	Error                string   `json:"error,omitempty"`
}

type HealthView struct {
	Home                 string            `json:"home"`
	PID                  int               `json:"pid"`
	StartedAt            time.Time         `json:"startedAt"`
	UptimeSeconds        int64             `json:"uptimeSeconds"`
	DecisionRound        *RoundStatusView  `json:"decisionRound"`
	NotesRound           *RoundStatusView  `json:"notesRound"`
	NotesIntervalSeconds int64             `json:"notesIntervalSeconds"`
	LLM                  *LLMSettingsView  `json:"llm"`
	NotesDir             string            `json:"notesDir"`
	ObsidianVault        string            `json:"obsidianVault"`
	Botmux               *BotmuxStatusView `json:"botmux"`
	// Nodes are the kow nodes on other machines that reported to this kow, online when one reported in the last two
	// minutes.
	Nodes      []*NodeView `json:"nodes"`
	NodesError string      `json:"nodesError,omitempty"`
}

type HealthFacade struct {
	HealthService service.HealthService
}

func (f *HealthFacade) Health(ctx context.Context) *HealthView {
	health := f.HealthService.Health(ctx)
	view := &HealthView{
		Home:                 health.Home,
		PID:                  health.PID,
		StartedAt:            health.StartedAt,
		UptimeSeconds:        int64(time.Since(health.StartedAt) / time.Second),
		DecisionRound:        toRoundStatusView(health.DecisionRound),
		NotesRound:           toRoundStatusView(health.NotesRound),
		NotesIntervalSeconds: int64(health.NotesInterval / time.Second),
		LLM: &LLMSettingsView{
			CLI:       health.LLM.CLI,
			Model:     health.LLM.Model,
			BaseURL:   health.LLM.BaseURL,
			APIKeyEnv: health.LLM.APIKeyEnv,
			APIKeySet: health.LLM.APIKeySet,
		},
		NotesDir:      health.NotesDir,
		ObsidianVault: health.ObsidianVault,
		Botmux: &BotmuxStatusView{
			Reachable:            health.Botmux.Reachable,
			Sessions:             health.Botmux.Sessions,
			UnreachableBotAppIDs: append([]string{}, health.Botmux.UnreachableBotAppIDs...),
		},
	}
	if health.Botmux.Err != nil {
		view.Botmux.Error = health.Botmux.Err.Error()
	}
	view.Nodes = xslices.Map(health.Nodes, ToNodeView)
	if view.Nodes == nil {
		view.Nodes = []*NodeView{}
	}
	if health.NodesErr != nil {
		view.NodesError = health.NodesErr.Error()
	}
	return view
}

func toRoundStatusView(report *model.RoundReport) *RoundStatusView {
	if report == nil {
		return nil
	}
	return &RoundStatusView{
		Kind:       string(report.Kind),
		StartedAt:  report.StartedAt,
		DurationMs: report.Duration.Milliseconds(),
		Summary:    toRoundView(report).Summary,
		Failed:     len(report.FailedSteps()) > 0,
		Steps: xslices.Map(report.StepResults, func(result *model.RoundStepResult) *RoundStepView {
			view := &RoundStepView{Step: result.Step, OK: result.Err == nil, Skipped: errors.Is(result.Err, model.ErrEarlierStepFailed)}
			if result.Err != nil {
				view.Error = result.Err.Error()
			}
			return view
		}),
	}
}
