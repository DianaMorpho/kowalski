package dal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/google/renameio/v2"
)

// Config is $KOWALSKI_HOME/config.json.
type Config struct {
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
	KowalskiBotAppID   string `json:"kowalski_bot_app_id,omitempty"`
	WorkChatID         string `json:"work_chat_id,omitempty"`
	RecycleDelay       string `json:"recycle_delay,omitempty"`
	// BotProfiles are the bots Kowalski can hand tasks to; bot_profiles.json lists them as well, with the same fields.
	BotProfiles            []*BotProfile `json:"bot_profiles,omitempty"`
	KowalskiUserOpenID     string        `json:"kowalski_user_open_id,omitempty"`
	TriageMaxAutoRounds    int           `json:"triage_max_auto_rounds,omitempty"`
	TriageHumanQuietWindow string        `json:"triage_human_quiet_window,omitempty"`
	MessageLinkCmd         string        `json:"message_link_cmd,omitempty"`
	MonthlyBudgetUSD       float64       `json:"monthly_budget_usd,omitempty"`
	NodeListen             string        `json:"node_listen,omitempty"`
	WorklogSourceCmd       string        `json:"worklog_source_cmd,omitempty"`
	WorklogSyncCmd         string        `json:"worklog_sync_cmd,omitempty"`
	BackendSwitchCmd       string        `json:"backend_switch_cmd,omitempty"`
}

type BotProfile struct {
	BotAppID          string   `json:"bot_app_id"`
	Name              string   `json:"name,omitempty"`
	OpenID            string   `json:"open_id,omitempty"`
	Harness           string   `json:"harness,omitempty"`
	Provider          string   `json:"provider,omitempty"`
	Strengths         []string `json:"strengths,omitempty"`
	Description       string   `json:"description,omitempty"`
	DefaultWorkingDir string   `json:"default_working_dir,omitempty"`
	SkipGrant         bool     `json:"skip_grant,omitempty"`
}

// retiredConfigKeys are keys an older kow wrote that this one no longer reads; Read skips them instead of failing.
var retiredConfigKeys = []string{"bot_lark_profile", "user_lark_profile"}

type ConfigDao struct {
	Path string
}

// Read returns nil when the file does not exist, and an error when it has a field kow does not know, so a misspelled
// key does not go unnoticed; keys an older kow wrote and this one retired are skipped.
func (d *ConfigDao) Read() (*Config, error) {
	data, err := os.ReadFile(d.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	if data, err = dropRetiredKeys(data); err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config Config
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	return &config, nil
}

func (d *ConfigDao) Write(config *Config) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", d.Path, err)
	}
	if err := os.MkdirAll(filepath.Dir(d.Path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(d.Path), err)
	}
	if err := renameio.WriteFile(d.Path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", d.Path, err)
	}
	return nil
}

func dropRetiredKeys(data []byte) ([]byte, error) {
	var fieldMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &fieldMap); err != nil {
		return nil, err
	}
	for _, key := range retiredConfigKeys {
		delete(fieldMap, key)
	}
	return json.Marshal(fieldMap)
}
