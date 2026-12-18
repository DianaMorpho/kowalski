package app

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
	"github.com/DianaMorpho/kowalski/internal/component/hostcli"
	"github.com/DianaMorpho/kowalski/internal/component/launchd"
	"github.com/DianaMorpho/kowalski/internal/component/localnotes"
	"github.com/DianaMorpho/kowalski/internal/component/runlog"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const defaultHomeDirName = ".kowalski"

// SetupHost is where on the host kow setup looks and what it writes into hooks and the service.
type SetupHost struct {
	UserHome string
	// KowPath is the kow binary the hooks and the service run.
	KowPath string
	// PathList is the user's PATH; SessionBinDir is the directory a botmux session puts first on it, which kow leaves out.
	PathList      string
	SessionBinDir string
	// ClaudeDir and CodexDir are where Claude Code and Codex keep their config.
	ClaudeDir string
	CodexDir  string
	// OS is the host's operating system as Go names it; kow setup runs the service with launchd only on darwin.
	OS string
}

// CurrentSetupHost describes this host and the kow binary that is running.
func CurrentSetupHost() (*SetupHost, error) {
	userHome, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home dir: %w", err)
	}
	kowPath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find the kow binary: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(kowPath); err == nil {
		kowPath = resolved
	}
	return &SetupHost{
		UserHome:      userHome,
		KowPath:       kowPath,
		PathList:      os.Getenv("PATH"),
		SessionBinDir: os.Getenv("BOTMUX_IDENTITY_BIN"),
		ClaudeDir:     cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(userHome, ".claude")),
		CodexDir:      cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(userHome, ".codex")),
		OS:            runtime.GOOS,
	}, nil
}

func defaultHome(userHome string) string {
	return filepath.Join(userHome, defaultHomeDirName)
}

// NewSetupFacade builds kow setup for home on the host.
func NewSetupFacade(ctx context.Context, home string, host *SetupHost) *facade.SetupFacade {
	finder := hostcli.NewFinder(host.PathList, host.SessionBinDir,
		filepath.Join(host.UserHome, ".local", "bin"), filepath.Join(host.UserHome, ".botmux", "bin"))
	command := hookfile.KowCommand{KowPath: host.KowPath, Home: home, DefaultHome: defaultHome(host.UserHome)}
	setupService := &service_impl.SetupServiceImpl{
		ConfigRepo:   &repo_impl.ConfigRepoImpl{ConfigDao: &dal.ConfigDao{Path: filepath.Join(home, configFileName)}},
		Database:     newDatabaseFile(home),
		BinaryFinder: finder,
		LookupEnv:    os.LookupEnv,
		NewNotesStore: func(config *model.Config) service_impl.NotesStore {
			return localnotes.NewStore(config.NotesPath(home))
		},
		HookFiles: []service_impl.HookFile{
			&hookfile.BotmuxFile{Path: filepath.Join(host.UserHome, ".botmux", "data", "hooks.json"), Command: command},
			&hookfile.EventFile{HookTarget: model.HookTargetClaude, Path: filepath.Join(host.ClaudeDir, "settings.json"), Command: command},
			&hookfile.EventFile{
				HookTarget: model.HookTargetCodex,
				Path:       filepath.Join(host.CodexDir, "hooks.json"),
				Command:    command,
				TrustPath:  filepath.Join(host.CodexDir, "config.toml"),
			},
			&hookfile.AntigravityFile{Path: filepath.Join(host.UserHome, ".gemini", "config", "hooks.json"), Command: command},
			hookfile.NewCursorFile(filepath.Join(host.UserHome, ".cursor", "hooks.json"), command),
		},
		RunLogReader: runlog.Reader{Path: filepath.Join(home, runLogFileName)},
		HomePurger:   &dal.HomeDir{Path: home, Markers: []string{databaseFileName, configFileName}},
	}
	if host.OS == "darwin" {
		setupService.Daemon = launchd.NewAgent(ctx, filepath.Join(host.UserHome, "Library", "LaunchAgents"), home,
			defaultHome(host.UserHome), host.KowPath, filepath.Join(home, runLogFileName), finder.PathList())
	}
	return &facade.SetupFacade{Home: home, ConfigService: newConfigService(home), SetupService: setupService}
}
