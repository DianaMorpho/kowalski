package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newTestConfigRepo(t *testing.T) *repo_impl.ConfigRepoImpl {
	t.Helper()
	return &repo_impl.ConfigRepoImpl{ConfigDao: &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}}
}

// TestConfigRepoImpl covers:
// - when no config is stored, Get returns nil
// - when a config is saved, Get returns it with its notes interval
// - when the notes interval is zero, Save leaves notes_interval out of the file
// - when the stored notes interval is not a duration, Get returns an error naming notes_interval
// - when config.json still has the profile keys of an older kow, Get skips them and reads the rest
// - when config.json has a key kow does not know, Get returns an error naming it
// - when a config with the Kowalski bot, the work chat, the recycle delay and bot profiles is saved, Get returns it and the file uses the snake_case keys
// - when the stored recycle delay is not a duration, Get returns an error naming recycle_delay
// - when a config with the Kowalski user, the triage fields, the message link command and a bot that skips the grant is saved, Get returns it under snake_case keys
// - when a config leaves the triage fields and the message link command unset, the file has none of their keys
// - when the stored quiet window is not a duration, Get returns an error naming triage_human_quiet_window
// - when a config with a monthly budget is saved, Get returns it under monthly_budget_usd, and a config without one writes no key
// - when a config with a node API address is saved, Get returns it under node_listen, and a config without one writes no key
func TestConfigRepoImpl(t *testing.T) {
	ctx := context.Background()

	t.Run("when no config is stored, Get returns nil", func(t *testing.T) {
		config, err := newTestConfigRepo(t).Get(ctx)

		require.NoError(t, err)
		assert.Nil(t, config)
	})
	t.Run("when a config is saved, Get returns it with its notes interval", func(t *testing.T) {
		impl := newTestConfigRepo(t)
		config := &model.Config{
			UserOpenID:         "ou_user",
			UrgentBotAppID:     "cli_bot",
			UrgentBotmuxNotify: new(true),
			LLMCLI:             model.LLMCLIOpenAI,
			LLMBin:             "/opt/llm/wrapper",
			LLMModel:           "gpt-x",
			LLMBaseURL:         "http://localhost:11434/v1",
			LLMAPIKeyEnv:       "LOCAL_KEY",
			NotesInterval:      90 * time.Minute,
			NotesDir:           "/vault",
			ObsidianVault:      "work",
			DashboardPort:      8421,
		}

		require.NoError(t, impl.Save(ctx, config))
		stored, err := impl.Get(ctx)

		require.NoError(t, err)
		assert.Equal(t, config, stored)
		data, err := os.ReadFile(impl.ConfigDao.Path)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"notes_interval": "1h30m0s"`)
		assert.Contains(t, string(data), `"llm_bin": "/opt/llm/wrapper"`)
	})
	t.Run("when the notes interval is zero, Save leaves notes_interval out of the file", func(t *testing.T) {
		impl := newTestConfigRepo(t)

		require.NoError(t, impl.Save(ctx, &model.Config{UserOpenID: "ou_user"}))

		data, err := os.ReadFile(impl.ConfigDao.Path)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "notes_interval")
		stored, err := impl.Get(ctx)
		require.NoError(t, err)
		assert.Equal(t, &model.Config{UserOpenID: "ou_user"}, stored)
	})
	t.Run("when the stored notes interval is not a duration, Get returns an error naming notes_interval", func(t *testing.T) {
		impl := newTestConfigRepo(t)
		require.NoError(t, os.WriteFile(impl.ConfigDao.Path, []byte(`{"notes_interval":"abc"}`), 0o600))

		_, err := impl.Get(ctx)

		assert.ErrorContains(t, err, "notes_interval")
	})
	t.Run("when config.json still has the profile keys of an older kow, Get skips them and reads the rest", func(t *testing.T) {
		impl := newTestConfigRepo(t)
		old := `{"user_open_id":"ou_user","bot_lark_profile":"bot","user_lark_profile":"me","urgent_bot_app_id":"cli_bot","llm_cli":"claude"}`
		require.NoError(t, os.WriteFile(impl.ConfigDao.Path, []byte(old), 0o600))

		stored, err := impl.Get(ctx)

		require.NoError(t, err)
		assert.Equal(t, &model.Config{UserOpenID: "ou_user", UrgentBotAppID: "cli_bot", LLMCLI: model.LLMCLIClaude}, stored)
	})
	t.Run("when config.json has a key kow does not know, Get returns an error naming it", func(t *testing.T) {
		impl := newTestConfigRepo(t)
		require.NoError(t, os.WriteFile(impl.ConfigDao.Path, []byte(`{"llm_clii":"claude"}`), 0o600))

		_, err := impl.Get(ctx)

		assert.ErrorContains(t, err, "llm_clii")
	})
	t.Run("when a config with the Kowalski bot, the work chat, the recycle delay and bot profiles is saved, Get returns it and the file uses the snake_case keys", func(t *testing.T) {
		r := newTestConfigRepo(t)
		config := &model.Config{
			KowalskiBotAppID: "cli_kowalski",
			WorkChatID:       "oc_work",
			RecycleDelay:     45 * time.Minute,
			BotProfiles: []*model.BotProfile{{
				BotAppID: "cli_worker", Name: "Claude", OpenID: "ou_worker", Harness: "claude-code", Provider: "anthropic",
				Strengths: []string{"coding", "testing"}, Description: "写代码", DefaultWorkingDir: "/work",
			}},
		}

		require.NoError(t, r.Save(ctx, config))

		stored, err := r.Get(ctx)
		require.NoError(t, err)
		assert.True(t, config.Equal(stored))
		data, err := os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		for _, key := range []string{`"kowalski_bot_app_id"`, `"work_chat_id"`, `"recycle_delay": "45m0s"`, `"bot_profiles"`, `"bot_app_id"`, `"open_id"`, `"default_working_dir"`} {
			assert.Contains(t, string(data), key)
		}
	})
	t.Run("when the stored recycle delay is not a duration, Get returns an error naming recycle_delay", func(t *testing.T) {
		r := newTestConfigRepo(t)
		require.NoError(t, os.WriteFile(r.ConfigDao.Path, []byte(`{"recycle_delay":"soon"}`), 0o600))

		_, err := r.Get(ctx)

		assert.ErrorContains(t, err, "recycle_delay")
	})
	t.Run("when a config with the Kowalski user, the triage fields, the message link command and a bot that skips the grant is saved, Get returns it under snake_case keys", func(t *testing.T) {
		r := newTestConfigRepo(t)
		config := &model.Config{
			KowalskiUserOpenID:     "ou_user_in_kowalski",
			TriageMaxAutoRounds:    3,
			TriageHumanQuietWindow: 10 * time.Minute,
			MessageLinkCmd:         "/usr/local/bin/chat-links --as user",
			BotProfiles:            []*model.BotProfile{{BotAppID: "cli_remote", Name: "Codex", SkipGrant: true}},
		}

		require.NoError(t, r.Save(ctx, config))

		stored, err := r.Get(ctx)
		require.NoError(t, err)
		assert.True(t, config.Equal(stored))
		data, err := os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		for _, key := range []string{`"kowalski_user_open_id": "ou_user_in_kowalski"`, `"triage_max_auto_rounds": 3`, `"triage_human_quiet_window": "10m0s"`, `"message_link_cmd": "/usr/local/bin/chat-links --as user"`, `"skip_grant": true`} {
			assert.Contains(t, string(data), key)
		}
	})
	t.Run("when a config leaves the triage fields and the message link command unset, the file has none of their keys", func(t *testing.T) {
		r := newTestConfigRepo(t)

		require.NoError(t, r.Save(ctx, &model.Config{LLMCLI: model.LLMCLIClaude}))

		data, err := os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "triage")
		assert.NotContains(t, string(data), "kowalski_user_open_id")
		assert.NotContains(t, string(data), "message_link_cmd")
	})
	t.Run("when the stored quiet window is not a duration, Get returns an error naming triage_human_quiet_window", func(t *testing.T) {
		r := newTestConfigRepo(t)
		require.NoError(t, os.WriteFile(r.ConfigDao.Path, []byte(`{"triage_human_quiet_window":"soon"}`), 0o600))

		_, err := r.Get(ctx)

		assert.ErrorContains(t, err, "triage_human_quiet_window")
	})
	t.Run("when a config with a monthly budget is saved, Get returns it under monthly_budget_usd, and a config without one writes no key", func(t *testing.T) {
		r := newTestConfigRepo(t)
		require.NoError(t, r.Save(ctx, &model.Config{MonthlyBudgetUSD: 2500}))

		stored, err := r.Get(ctx)

		require.NoError(t, err)
		assert.Equal(t, 2500.0, stored.MonthlyBudgetUSD)
		data, err := os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"monthly_budget_usd": 2500`)
		require.NoError(t, r.Save(ctx, &model.Config{}))
		data, err = os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "monthly_budget_usd")
	})
	t.Run("when a config with a node API address is saved, Get returns it under node_listen, and a config without one writes no key", func(t *testing.T) {
		r := newTestConfigRepo(t)
		require.NoError(t, r.Save(ctx, &model.Config{NodeListen: "0.0.0.0:18921"}))

		stored, err := r.Get(ctx)

		require.NoError(t, err)
		assert.Equal(t, "0.0.0.0:18921", stored.NodeListen)
		data, err := os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"node_listen": "0.0.0.0:18921"`)
		require.NoError(t, r.Save(ctx, &model.Config{}))
		data, err = os.ReadFile(r.ConfigDao.Path)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "node_listen")
	})
}
