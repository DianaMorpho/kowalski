package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestDefaultConfig covers:
// - when nothing is configured, runs agy and rewrites the notes every hour
func TestDefaultConfig(t *testing.T) {
	t.Run("when nothing is configured, runs agy and rewrites the notes every hour", func(t *testing.T) {
		assert.Equal(t, &model.Config{LLMCLI: model.LLMCLIAgy, NotesInterval: time.Hour}, model.DefaultConfig())
	})
}

// TestConfigOver covers:
// - when both configs set a field, takes the field of the higher config
// - when the higher config leaves a field empty, takes the field of the lower config
// - when layers are chained, takes each field from the highest layer that sets it
// - when only a lower layer turns botmux notifications on, they are on
// - when a higher layer turns botmux notifications off, they are off though a lower layer turned them on
func TestConfigOver(t *testing.T) {
	full := &model.Config{
		UserOpenID:         "ou_low",
		UrgentBotAppID:     "cli_low",
		UrgentBotmuxNotify: new(true),
		LLMCLI:             model.LLMCLIClaude,
		LLMBin:             "/low/claude-wrapper",
		LLMModel:           "low-model",
		LLMBaseURL:         "https://low",
		LLMAPIKeyEnv:       "LOW_KEY",
		NotesInterval:      2 * time.Hour,
		NotesDir:           "/low",
		ObsidianVault:      "low",
		DashboardPort:      1,
	}

	t.Run("when both configs set a field, takes the field of the higher config", func(t *testing.T) {
		high := &model.Config{
			UserOpenID:         "ou_high",
			UrgentBotAppID:     "cli_high",
			UrgentBotmuxNotify: new(true),
			LLMCLI:             model.LLMCLIAgy,
			LLMBin:             "/high/agy-wrapper",
			LLMModel:           "high-model",
			LLMBaseURL:         "https://high",
			LLMAPIKeyEnv:       "HIGH_KEY",
			NotesInterval:      time.Minute,
			NotesDir:           "/high",
			ObsidianVault:      "high",
			DashboardPort:      2,
		}

		assert.Equal(t, high, high.Over(full))
	})
	t.Run("when the higher config leaves a field empty, takes the field of the lower config", func(t *testing.T) {
		assert.Equal(t, full, (&model.Config{}).Over(full))
	})
	t.Run("when layers are chained, takes each field from the highest layer that sets it", func(t *testing.T) {
		flags := &model.Config{UserOpenID: "ou_flag"}
		env := &model.Config{UserOpenID: "ou_env", UrgentBotAppID: "cli_env"}
		file := &model.Config{UserOpenID: "ou_file", UrgentBotAppID: "cli_file", NotesDir: "/vault", NotesInterval: 3 * time.Hour}

		config := flags.Over(env).Over(file).Over(model.DefaultConfig())

		assert.Equal(t, &model.Config{
			UserOpenID:     "ou_flag",
			UrgentBotAppID: "cli_env",
			LLMCLI:         model.LLMCLIAgy,
			NotesInterval:  3 * time.Hour,
			NotesDir:       "/vault",
		}, config)
	})
	t.Run("when only a lower layer turns botmux notifications on, they are on", func(t *testing.T) {
		assert.True(t, (&model.Config{}).Over(&model.Config{UrgentBotmuxNotify: new(true)}).UrgentBotmuxNotifyOn())
	})
	t.Run("when a higher layer turns botmux notifications off, they are off though a lower layer turned them on", func(t *testing.T) {
		config := (&model.Config{UrgentBotmuxNotify: new(false)}).Over(&model.Config{UrgentBotmuxNotify: new(true)})

		assert.False(t, config.UrgentBotmuxNotifyOn())
		assert.NoError(t, config.CheckBotmuxNotify())
	})
}

// TestConfigNotesPath covers:
// - when the config names no notes folder, the vault is the notes folder of the home
// - when the config names a notes folder, the vault is that folder
func TestConfigNotesPath(t *testing.T) {
	t.Run("when the config names no notes folder, the vault is the notes folder of the home", func(t *testing.T) {
		assert.Equal(t, "/home/notes", (&model.Config{}).NotesPath("/home"))
	})
	t.Run("when the config names a notes folder, the vault is that folder", func(t *testing.T) {
		assert.Equal(t, "/vault", (&model.Config{NotesDir: "/vault"}).NotesPath("/home"))
	})
}

// TestConfigValidate covers:
// - when the LLM CLI is agy, claude, codex, cursor, openai with a model, or empty and the interval is not negative, returns nil
// - when the LLM CLI is openai without a model, returns ErrOpenAINeedsModel
// - when the API key variable is not a variable name, returns ErrBadAPIKeyEnv without quoting it
// - when the LLM CLI is unknown, returns ErrUnknownLLMCLI
// - when the notes interval is negative, returns ErrNegativeNotesInterval
// - when the dashboard port is out of range, returns ErrBadDashboardPort
// - when the node API address is a host:port or empty, returns nil; without a port in range, returns ErrBadNodeListen
// - when the user open id and the bot are not set, returns nil
func TestConfigValidate(t *testing.T) {
	t.Run("when the LLM CLI is agy, claude, codex, cursor, openai with a model, or empty and the interval is not negative, returns nil", func(t *testing.T) {
		for _, cli := range []string{model.LLMCLIAgy, model.LLMCLIClaude, model.LLMCLICodex, model.LLMCLICursor, model.LLMCLIOpenAI, ""} {
			assert.NoError(t, (&model.Config{LLMCLI: cli, LLMModel: "m1", LLMAPIKeyEnv: "MY_KEY_1"}).Validate(), cli)
		}
	})
	t.Run("when the LLM CLI is openai without a model, returns ErrOpenAINeedsModel", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{LLMCLI: model.LLMCLIOpenAI}).Validate(), model.ErrOpenAINeedsModel)
	})
	t.Run("when the API key variable is not a variable name, returns ErrBadAPIKeyEnv without quoting it", func(t *testing.T) {
		err := (&model.Config{LLMAPIKeyEnv: "sk-secret-123"}).Validate()

		assert.ErrorIs(t, err, model.ErrBadAPIKeyEnv)
		assert.NotContains(t, err.Error(), "sk-secret-123")
	})
	t.Run("when the LLM CLI is unknown, returns ErrUnknownLLMCLI", func(t *testing.T) {
		err := (&model.Config{LLMCLI: "gpt"}).Validate()

		assert.ErrorIs(t, err, model.ErrUnknownLLMCLI)
		assert.ErrorContains(t, err, `"gpt"`)
		assert.ErrorContains(t, err, "agy, claude, codex, cursor, openai")
	})
	t.Run("when the notes interval is negative, returns ErrNegativeNotesInterval", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{NotesInterval: -time.Second}).Validate(), model.ErrNegativeNotesInterval)
	})
	t.Run("when the dashboard port is out of range, returns ErrBadDashboardPort", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{DashboardPort: 70000}).Validate(), model.ErrBadDashboardPort)
		assert.ErrorIs(t, (&model.Config{DashboardPort: -1}).Validate(), model.ErrBadDashboardPort)
	})
	t.Run("when the node API address is a host:port or empty, returns nil; without a port in range, returns ErrBadNodeListen", func(t *testing.T) {
		for _, address := range []string{"", "0.0.0.0:18921", ":18921", "[::]:18921", "10.0.0.5:1"} {
			assert.NoError(t, (&model.Config{NodeListen: address}).Validate(), address)
		}
		for _, address := range []string{"18921", "0.0.0.0", "0.0.0.0:0", "0.0.0.0:70000", "host:port"} {
			assert.ErrorIs(t, (&model.Config{NodeListen: address}).Validate(), model.ErrBadNodeListen, address)
		}
	})
	t.Run("when the user open id and the bot are not set, returns nil", func(t *testing.T) {
		assert.NoError(t, (&model.Config{UrgentBotmuxNotify: new(true)}).Validate())
	})
}

// TestConfigCheckBotmuxNotify covers:
// - when botmux notifications are on without the bot or the user, returns ErrBotmuxNotifyNeedsBot
// - when botmux notifications are off, or on with the bot and the user, returns nil
func TestConfigCheckBotmuxNotify(t *testing.T) {
	t.Run("when botmux notifications are on without the bot or the user, returns ErrBotmuxNotifyNeedsBot", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{UrgentBotmuxNotify: new(true), UserOpenID: "ou_user"}).CheckBotmuxNotify(), model.ErrBotmuxNotifyNeedsBot)
		assert.ErrorIs(t, (&model.Config{UrgentBotmuxNotify: new(true), UrgentBotAppID: "cli_bot"}).CheckBotmuxNotify(), model.ErrBotmuxNotifyNeedsBot)
	})
	t.Run("when botmux notifications are off, or on with the bot and the user, returns nil", func(t *testing.T) {
		assert.NoError(t, (&model.Config{}).CheckBotmuxNotify())
		assert.NoError(t, (&model.Config{UrgentBotmuxNotify: new(true), UserOpenID: "ou_user", UrgentBotAppID: "cli_bot"}).CheckBotmuxNotify())
	})
}

// TestConfigEqual covers:
// - when two configs have the same values, returns true though their botmux notification settings are different pointers
// - when one config turns botmux notifications off and the other leaves them unset, returns false
func TestConfigEqual(t *testing.T) {
	t.Run("when two configs have the same values, returns true though their botmux notification settings are different pointers", func(t *testing.T) {
		assert.True(t, (&model.Config{LLMCLI: "codex", UrgentBotmuxNotify: new(true)}).Equal(&model.Config{LLMCLI: "codex", UrgentBotmuxNotify: new(true)}))
	})
	t.Run("when one config turns botmux notifications off and the other leaves them unset, returns false", func(t *testing.T) {
		assert.False(t, (&model.Config{UrgentBotmuxNotify: new(false)}).Equal(&model.Config{}))
	})
}

// TestConfigTriage covers:
// - when the triage fields are not set, takes 2 rounds and a 5-minute quiet window
// - when the triage fields are set, takes them
// - when a triage field is negative, Validate says which
// - when only a lower layer sets the Kowalski user, the triage fields and the message link command, Over takes them, and Equal tells the command apart
func TestConfigTriage(t *testing.T) {
	t.Run("when the triage fields are not set, takes 2 rounds and a 5-minute quiet window", func(t *testing.T) {
		config := &model.Config{}

		assert.Equal(t, 2, config.EffectiveTriageMaxAutoRounds())
		assert.Equal(t, 5*time.Minute, config.EffectiveHumanQuietWindow())
	})
	t.Run("when the triage fields are set, takes them", func(t *testing.T) {
		config := &model.Config{TriageMaxAutoRounds: 4, TriageHumanQuietWindow: time.Minute}

		assert.Equal(t, 4, config.EffectiveTriageMaxAutoRounds())
		assert.Equal(t, time.Minute, config.EffectiveHumanQuietWindow())
	})
	t.Run("when a triage field is negative, Validate says which", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{TriageMaxAutoRounds: -1}).Validate(), model.ErrNegativeTriageRounds)
		assert.ErrorIs(t, (&model.Config{TriageHumanQuietWindow: -time.Second}).Validate(), model.ErrNegativeQuietWindow)
	})
	t.Run("when only a lower layer sets the Kowalski user, the triage fields and the message link command, Over takes them, and Equal tells the command apart", func(t *testing.T) {
		lower := &model.Config{KowalskiUserOpenID: "ou_user_in_kowalski", TriageMaxAutoRounds: 3, TriageHumanQuietWindow: time.Minute, MessageLinkCmd: "chat-links"}

		config := (&model.Config{}).Over(lower)
		upper := (&model.Config{MessageLinkCmd: "other-links"}).Over(lower)

		assert.True(t, config.Equal(lower))
		assert.Equal(t, "other-links", upper.MessageLinkCmd)
		assert.False(t, upper.Equal(lower))
	})
}

// TestConfigMonthlyBudget covers:
// - when only a lower layer sets the monthly budget, Over takes it, and a higher layer's budget wins
// - when the monthly budget is negative, Validate returns ErrNegativeBudget, and zero sets no budget
func TestConfigMonthlyBudget(t *testing.T) {
	t.Run("when only a lower layer sets the monthly budget, Over takes it, and a higher layer's budget wins", func(t *testing.T) {
		lower := &model.Config{MonthlyBudgetUSD: 2500}

		assert.Equal(t, 2500.0, (&model.Config{}).Over(lower).MonthlyBudgetUSD)
		assert.Equal(t, 100.0, (&model.Config{MonthlyBudgetUSD: 100}).Over(lower).MonthlyBudgetUSD)
		assert.False(t, (&model.Config{MonthlyBudgetUSD: 100}).Over(lower).Equal(lower))
	})
	t.Run("when the monthly budget is negative, Validate returns ErrNegativeBudget, and zero sets no budget", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{MonthlyBudgetUSD: -1}).Validate(), model.ErrNegativeBudget)
		assert.NoError(t, (&model.Config{}).Validate())
	})
}

// TestLLMCLIBinary covers:
// - when the LLM CLI is cursor, its command is cursor-agent
// - when the LLM CLI is another CLI, its command is its name
func TestLLMCLIBinary(t *testing.T) {
	t.Run("when the LLM CLI is cursor, its command is cursor-agent", func(t *testing.T) {
		assert.Equal(t, "cursor-agent", model.LLMCLIBinary(model.LLMCLICursor))
	})
	t.Run("when the LLM CLI is another CLI, its command is its name", func(t *testing.T) {
		for _, cli := range []string{model.LLMCLIAgy, model.LLMCLIClaude, model.LLMCLICodex} {
			assert.Equal(t, cli, model.LLMCLIBinary(cli))
		}
	})
}
