package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// setupWorld is a host where every CLI is installed and nothing of Kowalski is set up yet.
type setupWorld struct {
	configRepo  *fakeConfigRepo
	database    *fakeDatabase
	finder      *fakeBinaryFinder
	notes       *fakeNotesStore
	envMap      map[string]string
	botmux      *fakeHookFile
	claude      *fakeHookFile
	codex       *fakeHookFile
	antigravity *fakeHookFile
	cursor      *fakeHookFile
	daemon      *fakeDaemon
	runLog      *fakeRunLogReader
	purger      *fakeHomePurger
	noDaemon    bool
}

func newSetupWorld() *setupWorld {
	return &setupWorld{
		configRepo: &fakeConfigRepo{},
		database:   &fakeDatabase{},
		finder: &fakeBinaryFinder{paths: map[string]string{
			"botmux":       "/bin/botmux",
			"git":          "/bin/git",
			"agy":          "/bin/agy",
			"claude":       "/bin/claude",
			"codex":        "/bin/codex",
			"cursor-agent": "/bin/cursor-agent",
		}},
		notes:       &fakeNotesStore{fileMap: map[string]string{}, missing: true},
		envMap:      map[string]string{},
		botmux:      &fakeHookFile{target: model.HookTargetBotmux, state: model.HookFileState{Path: "/home/.botmux/data/hooks.json"}},
		claude:      &fakeHookFile{target: model.HookTargetClaude, state: model.HookFileState{Path: "/home/.claude/settings.json"}},
		codex:       &fakeHookFile{target: model.HookTargetCodex, state: model.HookFileState{Path: "/home/.codex/hooks.json"}},
		antigravity: &fakeHookFile{target: model.HookTargetAntigravity, state: model.HookFileState{Path: "/home/.gemini/config/hooks.json"}},
		cursor:      &fakeHookFile{target: model.HookTargetCursor, state: model.HookFileState{Path: "/home/.cursor/hooks.json"}},
		daemon:      &fakeDaemon{status: model.DaemonStatus{Label: "com.kowalski.daemon", Path: "/agents/com.kowalski.daemon.plist"}},
		runLog:      &fakeRunLogReader{},
		purger:      &fakeHomePurger{},
	}
}

func (w *setupWorld) impl() *service_impl.SetupServiceImpl {
	impl := &service_impl.SetupServiceImpl{
		ConfigRepo:   w.configRepo,
		Database:     w.database,
		BinaryFinder: w.finder,
		LookupEnv: func(name string) (string, bool) {
			value, ok := w.envMap[name]
			return value, ok
		},
		NewNotesStore: func(*model.Config) service_impl.NotesStore { return w.notes },
		HookFiles:     []service_impl.HookFile{w.botmux, w.claude, w.codex, w.antigravity, w.cursor},
		RunLogReader:  w.runLog,
		HomePurger:    w.purger,
	}
	if !w.noDaemon {
		impl.Daemon = w.daemon
	}
	return impl
}

func (w *setupWorld) hookWrites() int {
	return len(w.botmux.writes) + len(w.claude.writes) + len(w.codex.writes) + len(w.antigravity.writes) + len(w.cursor.writes)
}

func newSetupRequest() *model.SetupRequest {
	return &model.SetupRequest{
		Config: &model.Config{
			LLMCLI:        model.LLMCLIAgy,
			NotesInterval: time.Hour,
		},
		Service: true,
	}
}

func newBotmuxNotifyRequest() *model.SetupRequest {
	request := newSetupRequest()
	request.Config.UrgentBotmuxNotify, request.Config.UserOpenID, request.Config.UrgentBotAppID = new(true), "ou_user", "cli_bot"
	return request
}

func findItem(t *testing.T, report *model.SetupReport, step model.SetupStep, name string) *model.SetupItem {
	t.Helper()
	item, _ := xslices.Find(report.Items, func(item *model.SetupItem) bool { return item.Step == step && item.Name == name })
	require.NotNil(t, item, "no item %s %s", step, name)
	return item
}

func hasItem(report *model.SetupReport, step model.SetupStep, name string) bool {
	return slices.ContainsFunc(report.Items, func(item *model.SetupItem) bool { return item.Step == step && item.Name == name })
}

// TestSetupServiceImplPlan covers:
// - when a CLI kow needs is not found, blocks it with how to install it
// - when the LLM CLI is claude and not found, blocks it and offers agy
// - when the LLM CLI is cursor, looks for cursor-agent, and when it is not found, blocks it with how to install it
// - when llm_bin names the executable, looks for it in place of the CLI's own command, and blocks it naming llm_bin when it is not found
// - when the LLM is openai and its key variable is set, says ok without showing the key, and looks for no CLI
// - when the LLM is openai and its key variable is not set, blocks it naming the variable and launchctl setenv
// - when botmux notifications are off, needs neither the user open id nor the bot
// - when botmux notifications are on without the user or the bot, blocks each naming the flag that sets it
// - when botmux notifications are on with the user and the bot, says both are ok
// - when config.json is missing, says it will create it
// - when config.json differs from the requested config, says it will update it
// - when config.json equals the requested config, says it is up to date
// - when the database exists or not, says it is there or that it will create it
// - when the notes vault is not set up, says it will create it with its folders and git repository
// - when the notes vault is set up, says ok
// - when the CLI of a hook file is not installed, skips it, but never skips botmux
// - when a hook file can not be read, blocks it
// - when a hook file has no hooks of this home, says it will add them
// - when a hook file has other hooks of this home, says it will replace them
// - when a hook file is current, says ok and notes the hooks of other homes and the untrusted ones
// - when there is no launchd, skips the service
// - when the service is not wanted, skips it
// - when the service is not loaded, says it will write and load it
// - when the service is loaded from another file, says it will rewrite and reload it
// - when the service is current and loaded and kow run is running, says ok
// - when the service is current and loaded but kow run is not running, says it will start it
// - when the service status can not be read, blocks it
// - when plan runs, changes nothing
func TestSetupServiceImplPlan(t *testing.T) {
	ctx := context.Background()

	t.Run("when a CLI kow needs is not found, blocks it with how to install it", func(t *testing.T) {
		world := newSetupWorld()
		delete(world.finder.paths, "git")

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepCLI, "git")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Contains(t, item.Fix, "install git")
		assert.Equal(t, model.SetupOK, findItem(t, report, model.SetupStepCLI, "botmux").Status)
		assert.Equal(t, "/bin/agy", findItem(t, report, model.SetupStepCLI, "agy").Detail)
	})
	t.Run("when the LLM CLI is claude and not found, blocks it and offers agy", func(t *testing.T) {
		world := newSetupWorld()
		delete(world.finder.paths, "claude")
		request := newSetupRequest()
		request.Config.LLMCLI = model.LLMCLIClaude

		report := world.impl().Plan(ctx, request)

		item := findItem(t, report, model.SetupStepCLI, "claude")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Contains(t, item.Fix, "--llm-cli agy")
	})
	t.Run("when the LLM CLI is cursor, looks for cursor-agent, and when it is not found, blocks it with how to install it", func(t *testing.T) {
		world := newSetupWorld()
		request := newSetupRequest()
		request.Config.LLMCLI = model.LLMCLICursor

		found := findItem(t, world.impl().Plan(ctx, request), model.SetupStepCLI, "cursor")
		delete(world.finder.paths, "cursor-agent")
		missing := findItem(t, world.impl().Plan(ctx, request), model.SetupStepCLI, "cursor")

		assert.Equal(t, model.SetupOK, found.Status)
		assert.Equal(t, "/bin/cursor-agent", found.Detail)
		assert.Equal(t, model.SetupBlocked, missing.Status)
		assert.Equal(t, "cursor-agent not found", missing.Detail)
		assert.Contains(t, missing.Fix, "install the Cursor CLI (cursor-agent)")
	})
	t.Run("when llm_bin names the executable, looks for it in place of the CLI's own command, and blocks it naming llm_bin when it is not found", func(t *testing.T) {
		world := newSetupWorld()
		delete(world.finder.paths, "cursor-agent")
		world.finder.paths["/opt/llm/cursor-wrapper"] = "/opt/llm/cursor-wrapper"
		request := newSetupRequest()
		request.Config.LLMCLI, request.Config.LLMBin = model.LLMCLICursor, "/opt/llm/cursor-wrapper"
		missingRequest := newSetupRequest()
		missingRequest.Config.LLMCLI, missingRequest.Config.LLMBin = model.LLMCLIClaude, "/opt/llm/missing"

		found := findItem(t, world.impl().Plan(ctx, request), model.SetupStepCLI, "cursor")
		missing := findItem(t, world.impl().Plan(ctx, missingRequest), model.SetupStepCLI, "claude")

		assert.Equal(t, model.SetupOK, found.Status)
		assert.Equal(t, "/opt/llm/cursor-wrapper", found.Detail)
		assert.Equal(t, model.SetupBlocked, missing.Status)
		assert.Equal(t, "/opt/llm/missing not found", missing.Detail)
		assert.Contains(t, missing.Fix, "llm_bin")
	})
	t.Run("when the LLM is openai and its key variable is set, says ok without showing the key, and looks for no CLI", func(t *testing.T) {
		world := newSetupWorld()
		world.envMap["MY_KEY"] = "sk-secret"
		request := newSetupRequest()
		request.Config.LLMCLI, request.Config.LLMModel, request.Config.LLMAPIKeyEnv = model.LLMCLIOpenAI, "gpt-x", "MY_KEY"

		report := world.impl().Plan(ctx, request)

		item := findItem(t, report, model.SetupStepCLI, "openai api key")
		assert.Equal(t, model.SetupOK, item.Status)
		assert.Equal(t, "set in MY_KEY", item.Detail)
		assert.False(t, hasItem(report, model.SetupStepCLI, "openai"))
		for _, item := range report.Items {
			assert.NotContains(t, item.Detail+item.Fix, "sk-secret")
		}
	})
	t.Run("when the LLM is openai and its key variable is not set, blocks it naming the variable and launchctl setenv", func(t *testing.T) {
		request := newSetupRequest()
		request.Config.LLMCLI, request.Config.LLMModel = model.LLMCLIOpenAI, "gpt-x"

		report := newSetupWorld().impl().Plan(ctx, request)

		item := findItem(t, report, model.SetupStepCLI, "openai api key")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Equal(t, "OPENAI_API_KEY is not set", item.Detail)
		assert.Contains(t, item.Fix, "launchctl setenv OPENAI_API_KEY")
	})
	t.Run("when botmux notifications are off, needs neither the user open id nor the bot", func(t *testing.T) {
		report := newSetupWorld().impl().Plan(ctx, newSetupRequest())

		assert.False(t, report.Blocked(model.SetupStepConfig))
		assert.False(t, hasItem(report, model.SetupStepConfig, "user_open_id"))
		assert.Equal(t, "desktop notifications only", findItem(t, report, model.SetupStepConfig, "urgent notifications").Detail)
	})
	t.Run("when botmux notifications are on without the user or the bot, blocks each naming the flag that sets it", func(t *testing.T) {
		request := newBotmuxNotifyRequest()
		request.Config.UserOpenID, request.Config.UrgentBotAppID = "", ""

		report := newSetupWorld().impl().Plan(ctx, request)

		for name, flag := range map[string]string{"user_open_id": "--user", "urgent_bot_app_id": "--urgent-bot"} {
			item := findItem(t, report, model.SetupStepConfig, name)
			assert.Equal(t, model.SetupBlocked, item.Status, name)
			assert.Contains(t, item.Fix, flag, name)
		}
	})
	t.Run("when botmux notifications are on with the user and the bot, says both are ok", func(t *testing.T) {
		report := newSetupWorld().impl().Plan(ctx, newBotmuxNotifyRequest())

		assert.Equal(t, "cli_bot", findItem(t, report, model.SetupStepConfig, "urgent_bot_app_id").Detail)
		assert.Equal(t, model.SetupOK, findItem(t, report, model.SetupStepConfig, "user_open_id").Status)
	})
	t.Run("when config.json is missing, says it will create it", func(t *testing.T) {
		report := newSetupWorld().impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepData, "config.json")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will create it", item.Detail)
	})
	t.Run("when config.json differs from the requested config, says it will update it", func(t *testing.T) {
		world := newSetupWorld()
		world.configRepo.stored = newSetupRequest().Config
		world.configRepo.stored.NotesInterval = 2 * time.Hour

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepData, "config.json")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will update it", item.Detail)
	})
	t.Run("when config.json equals the requested config, says it is up to date", func(t *testing.T) {
		world := newSetupWorld()
		world.configRepo.stored = newSetupRequest().Config

		report := world.impl().Plan(ctx, newSetupRequest())

		assert.Equal(t, model.SetupOK, findItem(t, report, model.SetupStepData, "config.json").Status)
	})
	t.Run("when the database exists or not, says it is there or that it will create it", func(t *testing.T) {
		world := newSetupWorld()

		missing := findItem(t, world.impl().Plan(ctx, newSetupRequest()), model.SetupStepData, "kowalski.db")
		world.database.exists = true
		present := findItem(t, world.impl().Plan(ctx, newSetupRequest()), model.SetupStepData, "kowalski.db")

		assert.Equal(t, model.SetupPending, missing.Status)
		assert.Equal(t, model.SetupOK, present.Status)
	})
	t.Run("when the notes vault is not set up, says it will create it with its folders and git repository", func(t *testing.T) {
		item := findItem(t, newSetupWorld().impl().Plan(ctx, newSetupRequest()), model.SetupStepNotes, "notes vault")

		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will create /vault with directions/, knowledge/, archive/, INDEX.md and a git repository", item.Detail)
	})
	t.Run("when the notes vault is set up, says ok", func(t *testing.T) {
		world := newSetupWorld()
		world.notes.missing = false

		item := findItem(t, world.impl().Plan(ctx, newSetupRequest()), model.SetupStepNotes, "notes vault")

		assert.Equal(t, model.SetupOK, item.Status)
		assert.Equal(t, "/vault, a git repository", item.Detail)
	})
	t.Run("when the CLI of a hook file is not installed, skips it, but never skips botmux", func(t *testing.T) {
		world := newSetupWorld()
		delete(world.finder.paths, "codex")
		delete(world.finder.paths, "botmux")
		delete(world.finder.paths, "cursor-agent")

		report := world.impl().Plan(ctx, newSetupRequest())

		codex := findItem(t, report, model.SetupStepHooks, "codex")
		assert.Equal(t, model.SetupSkipped, codex.Status)
		assert.Equal(t, "codex is not installed", codex.Detail)
		cursor := findItem(t, report, model.SetupStepHooks, "cursor")
		assert.Equal(t, model.SetupSkipped, cursor.Status)
		assert.Equal(t, "cursor-agent is not installed", cursor.Detail)
		assert.Equal(t, model.SetupPending, findItem(t, report, model.SetupStepHooks, "botmux").Status)
		assert.Equal(t, model.SetupPending, findItem(t, report, model.SetupStepHooks, "antigravity").Status)
	})
	t.Run("when a hook file can not be read, blocks it", func(t *testing.T) {
		world := newSetupWorld()
		world.claude.readErr = errors.New("settings.json is not valid JSON")

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepHooks, "claude")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Contains(t, item.Detail, "not valid JSON")
		assert.NotEmpty(t, item.Fix)
	})
	t.Run("when a hook file has no hooks of this home, says it will add them", func(t *testing.T) {
		report := newSetupWorld().impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepHooks, "claude")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will add 2 hooks to /home/.claude/settings.json", item.Detail)
	})
	t.Run("when a hook file has other hooks of this home, says it will replace them", func(t *testing.T) {
		world := newSetupWorld()
		world.codex.state.Count = 1

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepHooks, "codex")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will replace the 1 hooks in /home/.codex/hooks.json with 3", item.Detail)
	})
	t.Run("when a hook file is current, says ok and notes the hooks of other homes and the untrusted ones", func(t *testing.T) {
		world := newSetupWorld()
		world.codex.state = model.HookFileState{Path: "/home/.codex/hooks.json", Current: true, Count: 3, OtherHomeCount: 2, Untrusted: 3}

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepHooks, "codex")
		assert.Equal(t, model.SetupOK, item.Status)
		assert.Contains(t, item.Detail, "3 hooks in /home/.codex/hooks.json")
		assert.Contains(t, item.Detail, "2 kow hooks of another Kowalski home stay as they are")
		assert.Contains(t, item.Detail, "codex runs 3 of them only after you trust them")
	})
	t.Run("when there is no launchd, skips the service", func(t *testing.T) {
		world := newSetupWorld()
		world.noDaemon = true

		report := world.impl().Plan(ctx, newSetupRequest())

		assert.Equal(t, model.SetupSkipped, findItem(t, report, model.SetupStepService, "kow run service").Status)
	})
	t.Run("when the service is not wanted, skips it", func(t *testing.T) {
		request := newSetupRequest()
		request.Service = false

		report := newSetupWorld().impl().Plan(ctx, request)

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupSkipped, item.Status)
		assert.Equal(t, "--no-service", item.Detail)
	})
	t.Run("when the service is not loaded, says it will write and load it", func(t *testing.T) {
		report := newSetupWorld().impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will write /agents/com.kowalski.daemon.plist and load com.kowalski.daemon", item.Detail)
	})
	t.Run("when the service is loaded from another file, says it will rewrite and reload it", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.status.Loaded = true

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will rewrite /agents/com.kowalski.daemon.plist and reload com.kowalski.daemon", item.Detail)
	})
	t.Run("when the service is current and loaded and kow run is running, says ok", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.status.Current, world.daemon.status.Loaded, world.daemon.status.PID = true, true, 4242

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupOK, item.Status)
		assert.Equal(t, "com.kowalski.daemon runs kow run, pid 4242", item.Detail)
	})
	t.Run("when the service is current and loaded but kow run is not running, says it will start it", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.status.Current, world.daemon.status.Loaded, world.daemon.status.LastExit = true, true, "1"

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "will start kow run, which is not running (last exit: 1)", item.Detail)
	})
	t.Run("when the service status can not be read, blocks it", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.statusErr = errors.New("permission denied")

		report := world.impl().Plan(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Contains(t, item.Detail, "permission denied")
	})
	t.Run("when plan runs, changes nothing", func(t *testing.T) {
		world := newSetupWorld()

		report := world.impl().Plan(ctx, newSetupRequest())

		assert.Empty(t, world.configRepo.saved)
		assert.Zero(t, world.database.creates)
		assert.Zero(t, world.hookWrites())
		assert.Zero(t, world.daemon.installs)
		assert.Empty(t, report.Changes)
		assert.Empty(t, report.StoppedBefore)
	})
}

// TestSetupServiceImplInstall covers:
// - when a CLI kow needs is blocked, writes nothing and stops before the data step
// - when a config value is blocked, writes nothing and stops before the data step
// - when the database can not be read, writes config.json but not the notes vault, and stops before the notes step
// - when nothing is blocked, saves the config, creates the database and the notes vault, writes the pending hook files and loads the service, in order
// - when the service is not wanted, does not load it
// - when config.json changes and the service is already loaded, restarts kow run so it reads the new config
// - when config.json changes and the service is pending, loads the service and does not restart it
// - when config.json is unchanged and the service is loaded, does not restart kow run
// - when run again on a host it set up, changes nothing
// - when saving config.json fails, returns the error
func TestSetupServiceImplInstall(t *testing.T) {
	ctx := context.Background()

	assertNothingWritten := func(t *testing.T, world *setupWorld) {
		t.Helper()
		assert.Empty(t, world.configRepo.saved)
		assert.Zero(t, world.database.creates)
		assert.Zero(t, world.hookWrites())
		assert.Zero(t, world.daemon.installs)
	}

	t.Run("when a CLI kow needs is blocked, writes nothing and stops before the data step", func(t *testing.T) {
		world := newSetupWorld()
		delete(world.finder.paths, "botmux")

		report, err := world.impl().Install(ctx, newSetupRequest())

		require.NoError(t, err)
		assertNothingWritten(t, world)
		assert.Equal(t, model.SetupStepData, report.StoppedBefore)
		assert.Empty(t, report.Changes)
	})
	t.Run("when a config value is blocked, writes nothing and stops before the data step", func(t *testing.T) {
		world := newSetupWorld()
		request := newBotmuxNotifyRequest()
		request.Config.UserOpenID = ""

		report, err := world.impl().Install(ctx, request)

		require.NoError(t, err)
		assertNothingWritten(t, world)
		assert.Equal(t, model.SetupStepData, report.StoppedBefore)
	})
	t.Run("when the database can not be read, writes config.json but not the notes vault, and stops before the notes step", func(t *testing.T) {
		world := newSetupWorld()
		world.configRepo.getErr = errors.New("bad json")

		report, err := world.impl().Install(ctx, newSetupRequest())

		require.NoError(t, err)
		assert.Zero(t, world.notes.inits)
		assert.Zero(t, world.hookWrites())
		assert.Equal(t, model.SetupStepNotes, report.StoppedBefore)
	})
	t.Run("when nothing is blocked, saves the config, creates the database and the notes vault, writes the pending hook files and loads the service, in order", func(t *testing.T) {
		world := newSetupWorld()
		world.antigravity.state = model.HookFileState{Path: "/home/.gemini/config/hooks.json", Current: true, Count: 3}

		report, err := world.impl().Install(ctx, newSetupRequest())

		require.NoError(t, err)
		assert.Empty(t, report.StoppedBefore)
		assert.Equal(t, []*model.Config{newSetupRequest().Config}, world.configRepo.saved)
		assert.Equal(t, 1, world.database.creates)
		for _, file := range []*fakeHookFile{world.botmux, world.claude, world.codex, world.cursor} {
			assert.Equal(t, [][]*model.HookSpec{model.KowalskiHooks(file.target)}, file.writes, file.target)
		}
		assert.Empty(t, world.antigravity.writes)
		assert.Equal(t, 1, world.daemon.installs)
		assert.Equal(t, []string{
			"wrote config.json",
			"created kowalski.db",
			"created the notes vault /vault with its git repository",
			"wrote the botmux hooks",
			"wrote the claude hooks",
			"wrote the codex hooks; codex runs them only after you trust them when it starts next",
			"wrote the cursor hooks",
			"loaded the kow run service",
		}, report.Changes)
		assert.True(t, xslices.All(report.Items, func(item *model.SetupItem) bool { return item.Status == model.SetupOK }))
	})
	t.Run("when the service is not wanted, does not load it", func(t *testing.T) {
		world := newSetupWorld()
		request := newSetupRequest()
		request.Service = false

		report, err := world.impl().Install(ctx, request)

		require.NoError(t, err)
		assert.Zero(t, world.daemon.installs)
		assert.NotContains(t, report.Changes, "loaded the kow run service")
		assert.Equal(t, 5, world.hookWrites())
	})
	t.Run("when config.json changes and the service is already loaded, restarts kow run so it reads the new config", func(t *testing.T) {
		world := newSetupWorld()
		_, err := world.impl().Install(ctx, newSetupRequest())
		require.NoError(t, err)
		request := newSetupRequest()
		request.Config.UserOpenID = "ou_other"

		report, err := world.impl().Install(ctx, request)

		require.NoError(t, err)
		assert.Equal(t, []string{"wrote config.json", "restarted kow run to read the new config.json"}, report.Changes)
		assert.Equal(t, 1, world.daemon.restarts)
		assert.Equal(t, 1, world.daemon.installs)
	})
	t.Run("when config.json changes and the service is pending, loads the service and does not restart it", func(t *testing.T) {
		world := newSetupWorld()

		report, err := world.impl().Install(ctx, newSetupRequest())

		require.NoError(t, err)
		assert.Contains(t, report.Changes, "wrote config.json")
		assert.Contains(t, report.Changes, "loaded the kow run service")
		assert.Equal(t, 1, world.daemon.installs)
		assert.Zero(t, world.daemon.restarts)
	})
	t.Run("when config.json is unchanged and the service is loaded, does not restart kow run", func(t *testing.T) {
		world := newSetupWorld()
		world.configRepo.stored = newSetupRequest().Config
		world.daemon.status.Current, world.daemon.status.Loaded, world.daemon.status.PID = true, true, 4242

		report, err := world.impl().Install(ctx, newSetupRequest())

		require.NoError(t, err)
		assert.NotContains(t, report.Changes, "wrote config.json")
		assert.NotContains(t, report.Changes, "restarted kow run to read the new config.json")
		assert.Zero(t, world.daemon.restarts)
		assert.Zero(t, world.daemon.installs)
	})
	t.Run("when run again on a host it set up, changes nothing", func(t *testing.T) {
		world := newSetupWorld()
		_, err := world.impl().Install(ctx, newSetupRequest())
		require.NoError(t, err)

		report, err := world.impl().Install(ctx, newSetupRequest())

		require.NoError(t, err)
		assert.Empty(t, report.Changes)
		assert.Empty(t, report.StoppedBefore)
		assert.Len(t, world.configRepo.saved, 1)
		assert.Equal(t, 1, world.database.creates)
		assert.Equal(t, 5, world.hookWrites())
		assert.Equal(t, 1, world.daemon.installs)
		assert.Zero(t, world.daemon.restarts)
	})
	t.Run("when saving config.json fails, returns the error", func(t *testing.T) {
		world := newSetupWorld()
		saveErr := errors.New("disk full")
		world.configRepo.saveErr = saveErr

		_, err := world.impl().Install(ctx, newSetupRequest())

		assert.ErrorIs(t, err, saveErr)
		assert.Zero(t, world.hookWrites())
	})
}

// TestSetupServiceImplInspect covers:
// - when kow run is running from the current service, says ok with its pid
// - when the service is loaded but kow run is not running, blocks it with the last exit
// - when the service is not loaded, says it is pending
// - when kow run runs from a service file another kow wrote, says it is pending
// - when there is no launchd, skips the service
// - when kow run has not written run.log, says it is pending
// - when run.log has no round and no error yet, says it is pending
// - when the last round went well, says ok with the last round
// - when the last round has errors, blocks run.log with them and points to the file
// - when kow run stopped after its last round, blocks run.log with what it printed
// - when inspecting, also checks the hooks and the notes vault and changes nothing
func TestSetupServiceImplInspect(t *testing.T) {
	ctx := context.Background()
	const round = "14:42:26 newMessages=1 graded=1 took=1.3s"

	t.Run("when kow run is running from the current service, says ok with its pid", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.status.Current, world.daemon.status.Loaded, world.daemon.status.PID = true, true, 4242

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupOK, item.Status)
		assert.Equal(t, "kow run is running, pid 4242", item.Detail)
	})
	t.Run("when the service is loaded but kow run is not running, blocks it with the last exit", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.status.Current, world.daemon.status.Loaded, world.daemon.status.LastExit = true, true, "1"

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Contains(t, item.Detail, "last exit: 1")
		assert.Equal(t, "see run.log", item.Fix)
	})
	t.Run("when the service is not loaded, says it is pending", func(t *testing.T) {
		report := newSetupWorld().impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "run kow setup install", item.Fix)
	})
	t.Run("when kow run runs from a service file another kow wrote, says it is pending", func(t *testing.T) {
		world := newSetupWorld()
		world.daemon.status.Loaded, world.daemon.status.PID = true, 4242

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepService, "kow run service")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Contains(t, item.Detail, "pid 4242")
	})
	t.Run("when there is no launchd, skips the service", func(t *testing.T) {
		world := newSetupWorld()
		world.noDaemon = true

		report := world.impl().Inspect(ctx, newSetupRequest())

		assert.Equal(t, model.SetupSkipped, findItem(t, report, model.SetupStepService, "kow run service").Status)
	})
	t.Run("when kow run has not written run.log, says it is pending", func(t *testing.T) {
		report := newSetupWorld().impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepRunLog, "run.log")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "kow run has not written it yet", item.Detail)
	})
	t.Run("when run.log has no round and no error yet, says it is pending", func(t *testing.T) {
		world := newSetupWorld()
		world.runLog.log = &model.RunLog{Path: "/kow/run.log"}

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepRunLog, "run.log")
		assert.Equal(t, model.SetupPending, item.Status)
		assert.Equal(t, "kow run has not finished a round yet", item.Detail)
	})
	t.Run("when the last round went well, says ok with the last round", func(t *testing.T) {
		world := newSetupWorld()
		world.runLog.log = &model.RunLog{Path: "/kow/run.log", LastRound: round}

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepRunLog, "run.log")
		assert.Equal(t, model.SetupOK, item.Status)
		assert.Equal(t, "last round: "+round, item.Detail)
	})
	t.Run("when the last round has errors, blocks run.log with them and points to the file", func(t *testing.T) {
		world := newSetupWorld()
		world.runLog.log = &model.RunLog{Path: "/kow/run.log", LastRound: round, LastRoundErrors: []string{"e1", "e2", "e3", "e4"}}

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepRunLog, "run.log")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Equal(t, "last round: "+round+"; errors: e2 | e3 | e4", item.Detail)
		assert.Equal(t, "see /kow/run.log", item.Fix)
	})
	t.Run("when kow run stopped after its last round, blocks run.log with what it printed", func(t *testing.T) {
		world := newSetupWorld()
		world.runLog.log = &model.RunLog{Path: "/kow/run.log", Trailing: []string{"Error: user open id is empty"}}

		report := world.impl().Inspect(ctx, newSetupRequest())

		item := findItem(t, report, model.SetupStepRunLog, "run.log")
		assert.Equal(t, model.SetupBlocked, item.Status)
		assert.Equal(t, "no round finished; errors: Error: user open id is empty", item.Detail)
	})
	t.Run("when inspecting, also checks the hooks and the notes vault and changes nothing", func(t *testing.T) {
		world := newSetupWorld()

		report := world.impl().Inspect(ctx, newSetupRequest())

		for _, name := range []string{"botmux", "claude", "codex", "antigravity"} {
			assert.True(t, hasItem(report, model.SetupStepHooks, name), name)
		}
		assert.Equal(t, model.SetupPending, findItem(t, report, model.SetupStepNotes, "notes vault").Status)
		assert.Zero(t, world.notes.inits)
		assert.False(t, hasItem(report, model.SetupStepCLI, "botmux"))
		assert.Zero(t, world.hookWrites())
		assert.Zero(t, world.daemon.installs)
	})
}

// TestSetupServiceImplReset covers:
// - when reset, removes the service and the hooks of each file and keeps the data
// - when purge is set, deletes the home after removing the service and the hooks
// - when removing the hooks of one file fails, still removes the others, returns the error and does not purge
// - when there is no launchd, removes only the hooks
func TestSetupServiceImplReset(t *testing.T) {
	ctx := context.Background()
	installed := func() *setupWorld {
		world := newSetupWorld()
		world.daemon.status.Current, world.daemon.status.Loaded, world.daemon.status.PID = true, true, 4242
		world.botmux.state.Count, world.claude.state.Count, world.codex.state.Count = 6, 2, 3
		return world
	}

	t.Run("when reset, removes the service and the hooks of each file and keeps the data", func(t *testing.T) {
		world := installed()

		report, err := world.impl().Reset(ctx, false)

		require.NoError(t, err)
		assert.Equal(t, []string{
			"stopped and removed the kow run service",
			"removed 6 botmux hooks",
			"removed 2 claude hooks",
			"removed 3 codex hooks",
			"kept config.json and kowalski.db",
		}, report.Changes)
		assert.Equal(t, 1, world.daemon.removes)
		assert.Equal(t, 1, world.antigravity.removes)
		assert.Zero(t, world.purger.purges)
	})
	t.Run("when purge is set, deletes the home after removing the service and the hooks", func(t *testing.T) {
		world := installed()

		report, err := world.impl().Reset(ctx, true)

		require.NoError(t, err)
		assert.Equal(t, 1, world.purger.purges)
		assert.Equal(t, "deleted the Kowalski home", report.Changes[len(report.Changes)-1])
		assert.NotContains(t, report.Changes, "kept config.json and kowalski.db")
	})
	t.Run("when removing the hooks of one file fails, still removes the others, returns the error and does not purge", func(t *testing.T) {
		world := installed()
		removeErr := errors.New("settings.json is not valid JSON")
		world.claude.removeErr = removeErr

		report, err := world.impl().Reset(ctx, true)

		assert.ErrorIs(t, err, removeErr)
		assert.Equal(t, 1, world.codex.removes)
		assert.Equal(t, 1, world.antigravity.removes)
		assert.Contains(t, report.Changes, "removed 3 codex hooks")
		assert.Zero(t, world.purger.purges)
	})
	t.Run("when there is no launchd, removes only the hooks", func(t *testing.T) {
		world := installed()
		world.noDaemon = true

		report, err := world.impl().Reset(ctx, false)

		require.NoError(t, err)
		assert.Zero(t, world.daemon.removes)
		assert.Equal(t, "removed 6 botmux hooks", report.Changes[0])
	})
}
