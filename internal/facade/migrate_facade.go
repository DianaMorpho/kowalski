package facade

import (
	"context"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

// MigrateInput holds the flags of kow migrate; an empty value was not given.
type MigrateInput struct {
	DryRun        bool
	Force         bool
	NotesDir      string
	ObsidianVault string
	DashboardPort int
}

type MigrationReportView struct {
	FromHome      string          `json:"fromHome"`
	Home          string          `json:"home"`
	DryRun        bool            `json:"dryRun"`
	Counts        *HomeCountsView `json:"counts"`
	Config        *ConfigFileView `json:"config"`
	NotesDir      string          `json:"notesDir"`
	ObsidianVault string          `json:"obsidianVault"`
	Steps         []string        `json:"steps"`
}

type HomeCountsView struct {
	Directions             int64 `json:"directions"`
	DirectionsWithoutNotes int64 `json:"directionsWithoutNotes"`
	Sessions               int64 `json:"sessions"`
	Messages               int64 `json:"messages"`
	PendingItems           int64 `json:"pendingItems"`
	DoneItems              int64 `json:"doneItems"`
}

// ConfigFileView shows a config with the keys of config.json.
type ConfigFileView struct {
	UserOpenID         string `json:"user_open_id,omitempty"`
	UrgentBotAppID     string `json:"urgent_bot_app_id,omitempty"`
	UrgentBotmuxNotify *bool  `json:"urgent_botmux_notify,omitempty"`
	LLMCLI             string `json:"llm_cli,omitempty"`
	LLMBin             string `json:"llm_bin,omitempty"`
	LLMModel           string `json:"llm_model,omitempty"`
	LLMBaseURL         string `json:"llm_base_url,omitempty"`
	LLMAPIKeyEnv       string `json:"llm_api_key_env,omitempty"`
	NotesInterval      string `json:"notes_interval,omitempty"`
	NotesDir           string `json:"notes_dir,omitempty"`
	ObsidianVault      string `json:"obsidian_vault,omitempty"`
	DashboardPort      int    `json:"dashboard_port,omitempty"`
}

type MigrateFacade struct {
	MigrateService service.MigrateService
}

func (f *MigrateFacade) Migrate(ctx context.Context, input *MigrateInput) (*MigrationReportView, error) {
	report, err := f.MigrateService.Migrate(ctx, &model.MigrationRequest{
		DryRun:        input.DryRun,
		Force:         input.Force,
		NotesDir:      strings.TrimSpace(input.NotesDir),
		ObsidianVault: strings.TrimSpace(input.ObsidianVault),
		DashboardPort: input.DashboardPort,
	})
	if err != nil {
		return nil, err
	}
	return toMigrationReportView(report), nil
}

func toMigrationReportView(report *model.MigrationReport) *MigrationReportView {
	counts := report.Counts
	return &MigrationReportView{
		FromHome: report.FromHome,
		Home:     report.Home,
		DryRun:   report.DryRun,
		Counts: &HomeCountsView{
			Directions:             counts.Directions,
			DirectionsWithoutNotes: counts.DirectionsWithoutNotes,
			Sessions:               counts.Sessions,
			Messages:               counts.Messages,
			PendingItems:           counts.PendingItems,
			DoneItems:              counts.DoneItems,
		},
		Config:        toConfigFileView(report.Config),
		NotesDir:      report.NotesDir,
		ObsidianVault: report.ObsidianVault,
		Steps:         report.Steps,
	}
}

func toConfigFileView(config *model.Config) *ConfigFileView {
	view := &ConfigFileView{
		UserOpenID:         config.UserOpenID,
		UrgentBotAppID:     config.UrgentBotAppID,
		UrgentBotmuxNotify: config.UrgentBotmuxNotify,
		LLMCLI:             config.LLMCLI,
		LLMBin:             config.LLMBin,
		LLMModel:           config.LLMModel,
		LLMBaseURL:         config.LLMBaseURL,
		LLMAPIKeyEnv:       config.LLMAPIKeyEnv,
		NotesDir:           config.NotesDir,
		ObsidianVault:      config.ObsidianVault,
		DashboardPort:      config.DashboardPort,
	}
	if config.NotesInterval > 0 {
		view.NotesInterval = config.NotesInterval.String()
	}
	return view
}
