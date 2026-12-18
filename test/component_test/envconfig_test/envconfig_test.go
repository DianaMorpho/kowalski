package envconfig

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/envconfig"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func readerOf(variables map[string]string) envconfig.Reader {
	return envconfig.Reader{Getenv: func(name string) string { return variables[name] }}
}

// TestReaderRead covers:
// - when every KOWALSKI_ variable is set, reads each, trimming spaces and lowercasing the LLM CLI
// - when no KOWALSKI_ variable is set, returns an empty config
// - when KOWALSKI_URGENT_BOTMUX_NOTIFY is false, turns botmux notifications off instead of leaving them unset
// - when a duration or count variable does not parse, returns an error that names it
// - when KOWALSKI_URGENT_BOTMUX_NOTIFY or KOWALSKI_DASHBOARD_PORT does not parse, returns an error that names it
func TestReaderRead(t *testing.T) {
	t.Run("when every KOWALSKI_ variable is set, reads each, trimming spaces and lowercasing the LLM CLI", func(t *testing.T) {
		config, err := readerOf(map[string]string{
			"KOWALSKI_USER_OPEN_ID":         " ou_user ",
			"KOWALSKI_URGENT_BOT_APP_ID":    "cli_bot",
			"KOWALSKI_URGENT_BOTMUX_NOTIFY": " true ",
			"KOWALSKI_LLM_CLI":              " OpenAI ",
			"KOWALSKI_LLM_BIN":              " /opt/llm/wrapper ",
			"KOWALSKI_LLM_MODEL":            "gpt-x",
			"KOWALSKI_LLM_BASE_URL":         "http://localhost:11434/v1",
			"KOWALSKI_LLM_API_KEY_ENV":      "LOCAL_KEY",
			"KOWALSKI_NOTES_INTERVAL":       " 90m ",
			"KOWALSKI_NOTES_DIR":            "\t/vault\n",
			"KOWALSKI_OBSIDIAN_VAULT":       "work",
			"KOWALSKI_DASHBOARD_PORT":       "8421",
			"KOWALSKI_KOWALSKI_BOT_APP_ID":  " cli_kowalski ",
			"KOWALSKI_WORK_CHAT_ID":         "oc_work",
			"KOWALSKI_RECYCLE_DELAY":        "45m",

			"KOWALSKI_KOWALSKI_USER_OPEN_ID":     " ou_user_in_kowalski ",
			"KOWALSKI_TRIAGE_MAX_AUTO_ROUNDS":    "3",
			"KOWALSKI_TRIAGE_HUMAN_QUIET_WINDOW": "10m",
			"KOWALSKI_MESSAGE_LINK_CMD":          " /usr/local/bin/chat-links --as user ",
			"KOWALSKI_NODE_LISTEN":               " 0.0.0.0:18921 ",
		}).Read()

		require.NoError(t, err)
		assert.Equal(t, &model.Config{
			UserOpenID:         "ou_user",
			UrgentBotAppID:     "cli_bot",
			UrgentBotmuxNotify: new(true),
			LLMCLI:             "openai",
			LLMBin:             "/opt/llm/wrapper",
			LLMModel:           "gpt-x",
			LLMBaseURL:         "http://localhost:11434/v1",
			LLMAPIKeyEnv:       "LOCAL_KEY",
			NotesInterval:      90 * time.Minute,
			NotesDir:           "/vault",
			ObsidianVault:      "work",
			DashboardPort:      8421,
			KowalskiBotAppID:   "cli_kowalski",
			WorkChatID:         "oc_work",
			RecycleDelay:       45 * time.Minute,

			KowalskiUserOpenID:     "ou_user_in_kowalski",
			TriageMaxAutoRounds:    3,
			TriageHumanQuietWindow: 10 * time.Minute,
			MessageLinkCmd:         "/usr/local/bin/chat-links --as user",
			NodeListen:             "0.0.0.0:18921",
		}, config)
	})
	t.Run("when no KOWALSKI_ variable is set, returns an empty config", func(t *testing.T) {
		config, err := readerOf(nil).Read()

		require.NoError(t, err)
		assert.Equal(t, &model.Config{}, config)
	})
	t.Run("when KOWALSKI_URGENT_BOTMUX_NOTIFY is false, turns botmux notifications off instead of leaving them unset", func(t *testing.T) {
		config, err := readerOf(map[string]string{"KOWALSKI_URGENT_BOTMUX_NOTIFY": "false"}).Read()

		require.NoError(t, err)
		require.NotNil(t, config.UrgentBotmuxNotify)
		assert.False(t, *config.UrgentBotmuxNotify)
	})
	t.Run("when a duration or count variable does not parse, returns an error that names it", func(t *testing.T) {
		for _, name := range []string{"KOWALSKI_NOTES_INTERVAL", "KOWALSKI_RECYCLE_DELAY", "KOWALSKI_TRIAGE_HUMAN_QUIET_WINDOW", "KOWALSKI_TRIAGE_MAX_AUTO_ROUNDS"} {
			_, err := readerOf(map[string]string{name: "hourly"}).Read()

			assert.ErrorContains(t, err, name)
		}
	})
	t.Run("when KOWALSKI_URGENT_BOTMUX_NOTIFY or KOWALSKI_DASHBOARD_PORT does not parse, returns an error that names it", func(t *testing.T) {
		for _, name := range []string{"KOWALSKI_URGENT_BOTMUX_NOTIFY", "KOWALSKI_DASHBOARD_PORT"} {
			_, err := readerOf(map[string]string{name: "maybe"}).Read()

			assert.ErrorContains(t, err, name)
		}
	})
}
