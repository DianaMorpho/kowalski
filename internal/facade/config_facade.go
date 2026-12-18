package facade

import (
	"context"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

// ConfigInput holds the config values given on the command line; an empty value was not given.
type ConfigInput struct {
	UserOpenID         string
	UrgentBotAppID     string
	UrgentBotmuxNotify *bool
	LLMCLI             string
	LLMBin             string
	LLMModel           string
	LLMBaseURL         string
	LLMAPIKeyEnv       string
	NotesInterval      time.Duration
	NotesDir           string
	ObsidianVault      string
	DashboardPort      int
	KowalskiBotAppID   string
	WorkChatID         string
	RecycleDelay       time.Duration
	KowalskiUserOpenID string
	// TriageMaxAutoRounds and TriageHumanQuietWindow are 0 when not given.
	TriageMaxAutoRounds    int
	TriageHumanQuietWindow time.Duration
	MessageLinkCmd         string
	NodeListen             string
}

type ConfigFacade struct {
	ConfigService service.ConfigService
}

// Resolve takes each value from the command line, then the KOWALSKI_ environment variables, then config.json, then
// the defaults.
func (f *ConfigFacade) Resolve(ctx context.Context, input *ConfigInput) (*model.Config, error) {
	return f.ConfigService.Resolve(ctx, input.config())
}

func (input *ConfigInput) config() *model.Config {
	return &model.Config{
		UserOpenID:         strings.TrimSpace(input.UserOpenID),
		UrgentBotAppID:     strings.TrimSpace(input.UrgentBotAppID),
		UrgentBotmuxNotify: input.UrgentBotmuxNotify,
		LLMCLI:             strings.ToLower(strings.TrimSpace(input.LLMCLI)),
		LLMBin:             strings.TrimSpace(input.LLMBin),
		LLMModel:           strings.TrimSpace(input.LLMModel),
		LLMBaseURL:         strings.TrimSpace(input.LLMBaseURL),
		LLMAPIKeyEnv:       strings.TrimSpace(input.LLMAPIKeyEnv),
		NotesInterval:      input.NotesInterval,
		NotesDir:           strings.TrimSpace(input.NotesDir),
		ObsidianVault:      strings.TrimSpace(input.ObsidianVault),
		DashboardPort:      input.DashboardPort,
		KowalskiBotAppID:   strings.TrimSpace(input.KowalskiBotAppID),
		WorkChatID:         strings.TrimSpace(input.WorkChatID),
		RecycleDelay:       input.RecycleDelay,

		KowalskiUserOpenID:     strings.TrimSpace(input.KowalskiUserOpenID),
		TriageMaxAutoRounds:    input.TriageMaxAutoRounds,
		TriageHumanQuietWindow: input.TriageHumanQuietWindow,
		MessageLinkCmd:         strings.TrimSpace(input.MessageLinkCmd),
		NodeListen:             strings.TrimSpace(input.NodeListen),
	}
}
