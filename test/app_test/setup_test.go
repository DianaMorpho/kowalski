package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	testKowPath     = "/opt/kow/bin/kow"
	userClaudeHook  = "/usr/local/bin/notify-me"
	userBotmuxHook  = "/usr/local/bin/log-reply"
	userCodexHook   = "/usr/local/bin/worklog hook"
	userGeminiGroup = "botmux"
	userCursorHook  = "/usr/local/bin/audit-shell"
)

var kowalskiVariables = []string{
	"KOWALSKI_USER_OPEN_ID", "KOWALSKI_URGENT_BOT_APP_ID", "KOWALSKI_URGENT_BOTMUX_NOTIFY", "KOWALSKI_LLM_CLI",
	"KOWALSKI_NOTES_INTERVAL", "KOWALSKI_NOTES_DIR", "KOWALSKI_OBSIDIAN_VAULT", "KOWALSKI_DASHBOARD_PORT",
}

// setupWorld is a host in temporary directories: a user home with the user's own hooks, fake CLIs and the real git on PATH.
type setupWorld struct {
	userHome string
	binDir   string
	home     string
	host     *app.SetupHost
}

func newSetupWorld(t *testing.T, clis ...string) *setupWorld {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	w := &setupWorld{userHome: t.TempDir(), binDir: t.TempDir()}
	w.home = filepath.Join(w.userHome, "kow-home")
	for _, cli := range clis {
		writeScript(t, filepath.Join(w.binDir, cli), "#!/bin/sh\nexit 0\n")
	}
	require.NoError(t, os.Symlink(git, filepath.Join(w.binDir, "git")))
	t.Setenv("PATH", w.binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BOTMUX_IDENTITY_BIN", "")
	for _, variable := range kowalskiVariables {
		t.Setenv(variable, "")
	}
	w.host = &app.SetupHost{
		UserHome:  w.userHome,
		KowPath:   testKowPath,
		PathList:  w.binDir,
		ClaudeDir: filepath.Join(w.userHome, ".claude"),
		CodexDir:  filepath.Join(w.userHome, ".codex"),
		OS:        "linux",
	}
	w.write(t, ".claude/settings.json", `{
  "model": "opus",
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "`+userClaudeHook+`", "timeout": 5}]}]}
}`)
	w.write(t, ".botmux/data/hooks.json", `[{"event": "thread.reply", "command": "`+userBotmuxHook+`", "timeoutMs": 1000}]`)
	w.write(t, ".codex/hooks.json", `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "`+userCodexHook+`", "timeout": 5}]}]}}`)
	w.write(t, ".gemini/config/hooks.json", `{"`+userGeminiGroup+`": {"PreToolUse": [{"matcher": "ask_question", "hooks": [{"type": "command", "command": "botmux hook antigravity"}]}]}}`)
	w.write(t, ".cursor/hooks.json", `{"version": 1, "hooks": {"preToolUse": [{"command": "`+userCursorHook+`", "matcher": "Shell"}]}}`)
	return w
}

func writeScript(t *testing.T, path, script string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
}

func (w *setupWorld) write(t *testing.T, relative, content string) {
	t.Helper()
	path := filepath.Join(w.userHome, relative)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func (w *setupWorld) read(t *testing.T, relative string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.userHome, relative))
	require.NoError(t, err)
	return string(data)
}

func (w *setupWorld) facade() *facade.SetupFacade {
	return app.NewSetupFacade(context.Background(), w.home, w.host)
}

func installInput() *facade.SetupInput {
	return &facade.SetupInput{Config: facade.ConfigInput{UserOpenID: "ou_me"}}
}

func itemStatus(view *facade.SetupReportView, step, name string) string {
	item, found := xslices.Find(view.Items, func(item *facade.SetupItemView) bool { return item.Step == step && item.Name == name })
	if !found {
		return "missing"
	}
	return item.Status
}

func homeCommand(w *setupWorld, args string) string {
	return "/usr/bin/env KOWALSKI_HOME=" + w.home + " " + testKowPath + " " + args
}

// TestNewSetupFacade covers:
// - when nothing is set up, plan changes nothing and says install writes the config, the database, the notes vault and the hooks
// - when install runs, it writes config.json, the database, the notes vault with its git repository and the hooks next to the user's own
// - when install runs again, it changes nothing
// - when a CLI is not installed, install leaves its hook file alone
// - when the config names a notes folder, install makes the vault there
// - when botmux notifications are on without the bot, install writes nothing, names the flag and stops before the data
// - when kow run wrote a round to run.log, inspect reports the round, the hooks and the notes vault
// - when reset is confirmed, it removes only Kowalski's hooks and keeps config.json and the database
// - when reset purges, it also deletes the Kowalski home
// - when reset is not confirmed, it changes nothing
func TestNewSetupFacade(t *testing.T) {
	ctx := context.Background()

	t.Run("when nothing is set up, plan changes nothing and says install writes the config, the database, the notes vault and the hooks", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex", "cursor-agent")
		before := w.read(t, ".claude/settings.json")

		view, err := w.facade().Plan(ctx, installInput())

		require.NoError(t, err)
		assert.NoDirExists(t, w.home)
		assert.Equal(t, before, w.read(t, ".claude/settings.json"))
		assert.Equal(t, "pending", itemStatus(view, "data", "config.json"))
		assert.Equal(t, "pending", itemStatus(view, "data", "kowalski.db"))
		assert.Equal(t, "pending", itemStatus(view, "notes", "notes vault"))
		assert.Equal(t, "ok", itemStatus(view, "cli", "git"))
		for _, target := range []string{"botmux", "claude", "codex", "antigravity", "cursor"} {
			assert.Equal(t, "pending", itemStatus(view, "hooks", target), target)
		}
		assert.Equal(t, "skipped", itemStatus(view, "service", "kow run service"))
		assert.False(t, view.Ready)
	})
	t.Run("when install runs, it writes config.json, the database, the notes vault with its git repository and the hooks next to the user's own", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex", "cursor-agent")

		view, err := w.facade().Install(ctx, installInput())

		require.NoError(t, err)
		assert.True(t, view.Ready, "%+v", view.Items)
		assert.Empty(t, view.StoppedBefore)
		assert.JSONEq(t, `{"user_open_id":"ou_me","llm_cli":"agy","notes_interval":"1h0m0s"}`,
			readFile(t, filepath.Join(w.home, "config.json")))
		assert.FileExists(t, filepath.Join(w.home, "kowalski.db"))
		assert.DirExists(t, filepath.Join(w.home, "notes", ".git"))
		assert.FileExists(t, filepath.Join(w.home, "notes", "INDEX.md"))
		claude := w.read(t, ".claude/settings.json")
		assert.Equal(t, "opus", gjson.Get(claude, "model").String())
		assert.Equal(t, "Bash(ls:*)", gjson.Get(claude, "permissions.allow.0").String())
		assert.Equal(t, userClaudeHook, gjson.Get(claude, "hooks.PreToolUse.0.hooks.0.command").String())
		assert.Equal(t, homeCommand(w, "check-send --runtime claude"), gjson.Get(claude, "hooks.PreToolUse.1.hooks.0.command").String())
		assert.Equal(t, homeCommand(w, "session-rules --runtime claude"), gjson.Get(claude, "hooks.SessionStart.0.hooks.0.command").String())
		botmux := w.read(t, ".botmux/data/hooks.json")
		assert.Equal(t, userBotmuxHook, gjson.Get(botmux, "0.command").String())
		assert.Equal(t, int64(7), gjson.Get(botmux, "#").Int())
		assert.Equal(t, []any{"topic.new"}, gjson.Get(botmux, `#(event=="topic.new").redact.fullContentEvents`).Value())
		codex := w.read(t, ".codex/hooks.json")
		assert.Equal(t, userCodexHook, gjson.Get(codex, "hooks.SessionStart.0.hooks.0.command").String())
		assert.Equal(t, homeCommand(w, "record-send --runtime codex"), gjson.Get(codex, "hooks.PostToolUse.0.hooks.0.command").String())
		gemini := w.read(t, ".gemini/config/hooks.json")
		assert.True(t, gjson.Get(gemini, userGeminiGroup).Exists())
		assert.Equal(t, homeCommand(w, "session-rules --runtime antigravity"), gjson.Get(gemini, "kowalski.PreInvocation.0.command").String())
		cursor := w.read(t, ".cursor/hooks.json")
		assert.Equal(t, int64(1), gjson.Get(cursor, "version").Int())
		assert.Equal(t, userCursorHook, gjson.Get(cursor, "hooks.preToolUse.0.command").String())
		assert.Equal(t, homeCommand(w, "check-send --runtime cursor"), gjson.Get(cursor, "hooks.preToolUse.1.command").String())
		assert.Equal(t, "^Shell$", gjson.Get(cursor, "hooks.preToolUse.1.matcher").String())
		assert.Equal(t, homeCommand(w, "session-rules --runtime cursor"), gjson.Get(cursor, "hooks.sessionStart.0.command").String())
		assert.Equal(t, homeCommand(w, "record-send --runtime cursor"), gjson.Get(cursor, "hooks.postToolUse.0.command").String())
		assert.Contains(t, strings.Join(view.Changes, "\n"), "codex runs them only after you trust them")
	})
	t.Run("when install runs again, it changes nothing", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex", "cursor-agent")
		_, err := w.facade().Install(ctx, installInput())
		require.NoError(t, err)
		claude, botmux, cursor := w.read(t, ".claude/settings.json"), w.read(t, ".botmux/data/hooks.json"), w.read(t, ".cursor/hooks.json")

		view, err := w.facade().Install(ctx, &facade.SetupInput{})

		require.NoError(t, err)
		assert.Empty(t, view.Changes)
		assert.True(t, view.Ready)
		assert.Equal(t, claude, w.read(t, ".claude/settings.json"))
		assert.Equal(t, botmux, w.read(t, ".botmux/data/hooks.json"))
		assert.Equal(t, cursor, w.read(t, ".cursor/hooks.json"))
	})
	t.Run("when a CLI is not installed, install leaves its hook file alone", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude")
		codex, cursor := w.read(t, ".codex/hooks.json"), w.read(t, ".cursor/hooks.json")

		view, err := w.facade().Install(ctx, installInput())

		require.NoError(t, err)
		assert.Equal(t, "skipped", itemStatus(view, "hooks", "codex"))
		assert.Equal(t, codex, w.read(t, ".codex/hooks.json"))
		assert.Equal(t, "skipped", itemStatus(view, "hooks", "cursor"))
		assert.Equal(t, cursor, w.read(t, ".cursor/hooks.json"))
	})
	t.Run("when the config names a notes folder, install makes the vault there", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy")
		vault := filepath.Join(w.userHome, "Obsidian", "work")
		input := installInput()
		input.Config.NotesDir = vault

		_, err := w.facade().Install(ctx, input)

		require.NoError(t, err)
		assert.DirExists(t, filepath.Join(vault, "directions"))
		assert.NoDirExists(t, filepath.Join(w.home, "notes"))
		assert.Contains(t, readFile(t, filepath.Join(w.home, "config.json")), vault)
	})
	t.Run("when botmux notifications are on without the bot, install writes nothing, names the flag and stops before the data", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy")
		input := installInput()
		input.Config.UrgentBotmuxNotify = new(true)

		view, err := w.facade().Install(ctx, input)

		require.NoError(t, err)
		assert.Equal(t, "data", view.StoppedBefore)
		item, _ := xslices.Find(view.Items, func(item *facade.SetupItemView) bool { return item.Name == "urgent_bot_app_id" })
		assert.Equal(t, "blocked", item.Status)
		assert.Contains(t, item.Fix, "--urgent-bot")
		assert.NoFileExists(t, filepath.Join(w.home, "config.json"))
	})
	t.Run("when kow run wrote a round to run.log, inspect reports the round, the hooks and the notes vault", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex")
		_, err := w.facade().Install(ctx, installInput())
		require.NoError(t, err)
		round := "14:42:26 newMessages=1 graded=1 newItems=0 pendingItems=8 took=1.3s"
		require.NoError(t, os.WriteFile(filepath.Join(w.home, "run.log"), []byte("sync: botmux observe failed\n14:40:00 newMessages=0 sync=failed took=1s\n"+round+"\n"), 0o600))

		view, err := w.facade().Inspect(ctx, &facade.SetupInput{})

		require.NoError(t, err)
		assert.Equal(t, "ok", itemStatus(view, "run-log", "run.log"))
		runLog, _ := xslices.Find(view.Items, func(item *facade.SetupItemView) bool { return item.Name == "run.log" })
		assert.Contains(t, runLog.Detail, round)
		assert.Equal(t, "ok", itemStatus(view, "hooks", "claude"))
		assert.Equal(t, "ok", itemStatus(view, "notes", "notes vault"))
		assert.Equal(t, "missing", itemStatus(view, "data", "config.json"))
	})
	t.Run("when reset is confirmed, it removes only Kowalski's hooks and keeps config.json and the database", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex", "cursor-agent")
		_, err := w.facade().Install(ctx, installInput())
		require.NoError(t, err)

		view, err := w.facade().Reset(ctx, false, true)

		require.NoError(t, err)
		assert.Contains(t, view.Changes, "removed 2 claude hooks")
		claude := w.read(t, ".claude/settings.json")
		assert.Equal(t, userClaudeHook, gjson.Get(claude, "hooks.PreToolUse.0.hooks.0.command").String())
		assert.Equal(t, int64(1), gjson.Get(claude, "hooks.PreToolUse.#").Int())
		assert.False(t, gjson.Get(claude, "hooks.SessionStart").Exists())
		assert.Equal(t, "Bash(ls:*)", gjson.Get(claude, "permissions.allow.0").String())
		assert.JSONEq(t, `[{"event": "thread.reply", "command": "`+userBotmuxHook+`", "timeoutMs": 1000}]`, w.read(t, ".botmux/data/hooks.json"))
		assert.False(t, gjson.Get(w.read(t, ".gemini/config/hooks.json"), "kowalski").Exists())
		assert.JSONEq(t, `{"version": 1, "hooks": {"preToolUse": [{"command": "`+userCursorHook+`", "matcher": "Shell"}]}}`, w.read(t, ".cursor/hooks.json"))
		assert.FileExists(t, filepath.Join(w.home, "config.json"))
		assert.FileExists(t, filepath.Join(w.home, "kowalski.db"))
	})
	t.Run("when reset purges, it also deletes the Kowalski home", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex")
		_, err := w.facade().Install(ctx, installInput())
		require.NoError(t, err)

		_, err = w.facade().Reset(ctx, true, true)

		require.NoError(t, err)
		assert.NoDirExists(t, w.home)
	})
	t.Run("when reset is not confirmed, it changes nothing", func(t *testing.T) {
		w := newSetupWorld(t, "botmux", "agy", "claude", "codex")
		_, err := w.facade().Install(ctx, installInput())
		require.NoError(t, err)
		claude := w.read(t, ".claude/settings.json")

		_, err = w.facade().Reset(ctx, true, false)

		assert.Error(t, err)
		assert.Equal(t, claude, w.read(t, ".claude/settings.json"))
		assert.DirExists(t, w.home)
	})
}

// TestNewConfigFacade covers:
// - when a value is on the command line, in the environment and in config.json, takes the command line's
// - when a value is in the environment and in config.json, takes the environment's
// - when a value is only in config.json, takes it
// - when a value is nowhere, takes the default
func TestNewConfigFacade(t *testing.T) {
	ctx := context.Background()
	newHome := func(t *testing.T) string {
		home := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(home, "config.json"),
			[]byte(`{"user_open_id":"ou_file","bot_lark_profile":"bot_file","urgent_bot_app_id":"cli_file","llm_cli":"claude","notes_interval":"2h"}`), 0o600))
		for _, variable := range kowalskiVariables {
			t.Setenv(variable, "")
		}
		return home
	}

	t.Run("when a value is on the command line, in the environment and in config.json, takes the command line's", func(t *testing.T) {
		home := newHome(t)
		t.Setenv("KOWALSKI_USER_OPEN_ID", "ou_env")

		config, err := app.NewConfigFacade(home).Resolve(ctx, &facade.ConfigInput{UserOpenID: "ou_flag"})

		require.NoError(t, err)
		assert.Equal(t, "ou_flag", config.UserOpenID)
	})
	t.Run("when a value is in the environment and in config.json, takes the environment's", func(t *testing.T) {
		home := newHome(t)
		t.Setenv("KOWALSKI_URGENT_BOT_APP_ID", "cli_env")
		t.Setenv("KOWALSKI_NOTES_INTERVAL", "30m")

		config, err := app.NewConfigFacade(home).Resolve(ctx, &facade.ConfigInput{})

		require.NoError(t, err)
		assert.Equal(t, "cli_env", config.UrgentBotAppID)
		assert.Equal(t, 30*time.Minute, config.NotesInterval)
	})
	t.Run("when a value is only in config.json, takes it", func(t *testing.T) {
		home := newHome(t)

		config, err := app.NewConfigFacade(home).Resolve(ctx, &facade.ConfigInput{})

		require.NoError(t, err)
		assert.Equal(t, "ou_file", config.UserOpenID)
		assert.Equal(t, model.LLMCLIClaude, config.LLMCLI)
		assert.Equal(t, 2*time.Hour, config.NotesInterval)
	})
	t.Run("when a value is nowhere, takes the default", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("KOWALSKI_LLM_CLI", "")
		t.Setenv("KOWALSKI_NOTES_INTERVAL", "")

		config, err := app.NewConfigFacade(home).Resolve(ctx, &facade.ConfigInput{})

		require.NoError(t, err)
		assert.Equal(t, model.LLMCLIAgy, config.LLMCLI)
		assert.Equal(t, time.Hour, config.NotesInterval)
		assert.Empty(t, config.UrgentBotAppID)
	})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}
