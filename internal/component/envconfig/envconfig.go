package envconfig

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	UserOpenIDVariable             = "KOWALSKI_USER_OPEN_ID"
	UrgentBotAppIDVariable         = "KOWALSKI_URGENT_BOT_APP_ID"
	UrgentBotmuxNotifyVariable     = "KOWALSKI_URGENT_BOTMUX_NOTIFY"
	LLMCLIVariable                 = "KOWALSKI_LLM_CLI"
	LLMBinVariable                 = "KOWALSKI_LLM_BIN"
	LLMModelVariable               = "KOWALSKI_LLM_MODEL"
	LLMBaseURLVariable             = "KOWALSKI_LLM_BASE_URL"
	LLMAPIKeyEnvVariable           = "KOWALSKI_LLM_API_KEY_ENV"
	NotesIntervalVariable          = "KOWALSKI_NOTES_INTERVAL"
	NotesDirVariable               = "KOWALSKI_NOTES_DIR"
	ObsidianVaultVariable          = "KOWALSKI_OBSIDIAN_VAULT"
	DashboardPortVariable          = "KOWALSKI_DASHBOARD_PORT"
	KowalskiBotAppIDVariable       = "KOWALSKI_KOWALSKI_BOT_APP_ID"
	WorkChatIDVariable             = "KOWALSKI_WORK_CHAT_ID"
	RecycleDelayVariable           = "KOWALSKI_RECYCLE_DELAY"
	KowalskiUserOpenIDVariable     = "KOWALSKI_KOWALSKI_USER_OPEN_ID"
	TriageMaxAutoRoundsVariable    = "KOWALSKI_TRIAGE_MAX_AUTO_ROUNDS"
	TriageHumanQuietWindowVariable = "KOWALSKI_TRIAGE_HUMAN_QUIET_WINDOW"
	MessageLinkCmdVariable         = "KOWALSKI_MESSAGE_LINK_CMD"
	NodeListenVariable             = "KOWALSKI_NODE_LISTEN"
	WorklogSourceCmdVariable       = "KOWALSKI_WORKLOG_SOURCE_CMD"
	WorklogSyncCmdVariable         = "KOWALSKI_WORKLOG_SYNC_CMD"
	BackendSwitchCmdVariable       = "KOWALSKI_BACKEND_SWITCH_CMD"
)

// Reader reads the config the KOWALSKI_ environment variables set.
type Reader struct {
	Getenv func(string) string
}

func (r Reader) Read() (*model.Config, error) {
	config := &model.Config{
		UserOpenID:     r.get(UserOpenIDVariable),
		UrgentBotAppID: r.get(UrgentBotAppIDVariable),
		LLMCLI:         strings.ToLower(r.get(LLMCLIVariable)),
		LLMBin:         r.get(LLMBinVariable),
		LLMModel:       r.get(LLMModelVariable),
		LLMBaseURL:     r.get(LLMBaseURLVariable),
		LLMAPIKeyEnv:   r.get(LLMAPIKeyEnvVariable),
		NotesDir:       r.get(NotesDirVariable),
		ObsidianVault:  r.get(ObsidianVaultVariable),

		KowalskiBotAppID:   r.get(KowalskiBotAppIDVariable),
		WorkChatID:         r.get(WorkChatIDVariable),
		KowalskiUserOpenID: r.get(KowalskiUserOpenIDVariable),
		MessageLinkCmd:     r.get(MessageLinkCmdVariable),
		NodeListen:         r.get(NodeListenVariable),
		WorklogSourceCmd:   r.get(WorklogSourceCmdVariable),
		WorklogSyncCmd:     r.get(WorklogSyncCmdVariable),
		BackendSwitchCmd:   r.get(BackendSwitchCmdVariable),
	}
	if value := r.get(TriageMaxAutoRoundsVariable); value != "" {
		rounds, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", TriageMaxAutoRoundsVariable, err)
		}
		config.TriageMaxAutoRounds = rounds
	}
	if value := r.get(TriageHumanQuietWindowVariable); value != "" {
		window, err := time.ParseDuration(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", TriageHumanQuietWindowVariable, err)
		}
		config.TriageHumanQuietWindow = window
	}
	if value := r.get(RecycleDelayVariable); value != "" {
		delay, err := time.ParseDuration(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", RecycleDelayVariable, err)
		}
		config.RecycleDelay = delay
	}
	if value := r.get(NotesIntervalVariable); value != "" {
		interval, err := time.ParseDuration(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", NotesIntervalVariable, err)
		}
		config.NotesInterval = interval
	}
	if value := r.get(UrgentBotmuxNotifyVariable); value != "" {
		notify, err := strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", UrgentBotmuxNotifyVariable, err)
		}
		config.UrgentBotmuxNotify = &notify
	}
	if value := r.get(DashboardPortVariable); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", DashboardPortVariable, err)
		}
		config.DashboardPort = port
	}
	return config, nil
}

func (r Reader) get(name string) string {
	return strings.TrimSpace(r.Getenv(name))
}
