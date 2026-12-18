package launchd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/launchd"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const runningPrint = `gui/501/com.kowalski.daemon = {
	active count = 1
	path = /Users/test/Library/LaunchAgents/com.kowalski.daemon.plist
	state = running

	program = /opt/bin/kow
	arguments = {
		/opt/bin/kow
		run
	}

	pid = 4242
	immediate reason = speculative
	last exit code = 1
}
`

const neverExitedPrint = `gui/501/com.kowalski.daemon = {
	state = not running
	last exit code = (never exited)
}
`

// fakeLaunchctl is launchd as kow sees it through launchctl: bootstrap loads the service and bootout unloads it.
type fakeLaunchctl struct {
	loaded      bool
	printOutput string
	failOn      string
	// bootstrapFailures is how many bootstraps fail before one succeeds.
	bootstrapFailures int
	calls             [][]string
}

func (f *fakeLaunchctl) run(ctx context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if args[0] == f.failOn {
		return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
	}
	if args[0] == "bootstrap" && f.bootstrapFailures > 0 {
		f.bootstrapFailures--
		return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
	}
	switch args[0] {
	case "print":
		if !f.loaded {
			return []byte("Could not find service \"com.kowalski.daemon\" in domain for user gui: 501"), errors.New("exit status 113")
		}
		return []byte(f.printOutput), nil
	case "bootstrap":
		f.loaded = true
	case "bootout":
		f.loaded = false
	}
	return nil, nil
}

// changes are the calls that change launchd, leaving out the reads.
func (f *fakeLaunchctl) changes() [][]string {
	var changes [][]string
	for _, call := range f.calls {
		if call[0] != "print" {
			changes = append(changes, call)
		}
	}
	return changes
}

func newAgent(t *testing.T, launchctl *fakeLaunchctl) *launchd.Agent {
	t.Helper()
	return &launchd.Agent{
		Dir:       filepath.Join(t.TempDir(), "LaunchAgents"),
		Label:     "com.kowalski.daemon",
		KowPath:   "/opt/bin/kow",
		Home:      "/data/kow",
		LogPath:   "/data/kow/run.log",
		KowDigest: "digest-1",
		PathList:  "/opt/bin:/usr/bin",
		Domain:    "gui/501",
		Run:       launchctl.run,
	}
}

// TestLabel covers:
// - when the home is the default home, returns com.kowalski.daemon
// - when the home is another home, returns a label of its own that stays the same for the same home
func TestLabel(t *testing.T) {
	t.Run("when the home is the default home, returns com.kowalski.daemon", func(t *testing.T) {
		assert.Equal(t, "com.kowalski.daemon", launchd.Label("/users/test/.kowalski/", "/users/test/.kowalski"))
	})
	t.Run("when the home is another home, returns a label of its own that stays the same for the same home", func(t *testing.T) {
		preview := launchd.Label("/users/test/.kowalski-preview", "/users/test/.kowalski")

		assert.Regexp(t, `^com\.kowalski\.daemon\.[0-9a-f]{8}$`, preview)
		assert.Equal(t, preview, launchd.Label("/users/test/.kowalski-preview/", "/users/test/.kowalski"))
		assert.NotEqual(t, preview, launchd.Label("/users/test/.kowalski-test", "/users/test/.kowalski"))
	})
}

// TestDomain covers:
// - when launchd manages the desktop session, returns the gui domain of the user
// - when launchd manages a background session, returns the user domain
// - when launchctl fails, returns the user domain
func TestDomain(t *testing.T) {
	ctx := context.Background()
	answer := func(output string, err error) launchd.RunFunc {
		return func(ctx context.Context, args ...string) ([]byte, error) {
			require.Equal(t, []string{"managername"}, args)
			return []byte(output), err
		}
	}

	t.Run("when launchd manages the desktop session, returns the gui domain of the user", func(t *testing.T) {
		assert.Equal(t, "gui/501", launchd.Domain(ctx, answer("Aqua\n", nil), 501))
	})
	t.Run("when launchd manages a background session, returns the user domain", func(t *testing.T) {
		assert.Equal(t, "user/501", launchd.Domain(ctx, answer("Background\n", nil), 501))
	})
	t.Run("when launchctl fails, returns the user domain", func(t *testing.T) {
		assert.Equal(t, "user/501", launchd.Domain(ctx, answer("", errors.New("exit status 1")), 501))
	})
}

// TestFileDigest covers:
// - when the file exists, returns the hex sha256 of its content
// - when the file does not exist, returns an empty string
func TestFileDigest(t *testing.T) {
	t.Run("when the file exists, returns the hex sha256 of its content", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "kow")
		require.NoError(t, os.WriteFile(path, []byte("kow binary"), 0o755))
		sum := sha256.Sum256([]byte("kow binary"))

		assert.Equal(t, hex.EncodeToString(sum[:]), launchd.FileDigest(path))
	})
	t.Run("when the file does not exist, returns an empty string", func(t *testing.T) {
		assert.Empty(t, launchd.FileDigest(filepath.Join(t.TempDir(), "missing")))
	})
}

// TestAgentStatus covers:
// - when there is no service file and launchd has no service, returns neither current nor loaded
// - when the service is loaded and running, returns its pid and how it last exited
// - when the service is loaded and never exited, returns no last exit
// - when the service file was written for another kow binary, returns it as not current
func TestAgentStatus(t *testing.T) {
	ctx := context.Background()

	t.Run("when there is no service file and launchd has no service, returns neither current nor loaded", func(t *testing.T) {
		agent := newAgent(t, &fakeLaunchctl{})

		status, err := agent.Status(ctx)

		require.NoError(t, err)
		assert.Equal(t, &model.DaemonStatus{Label: "com.kowalski.daemon", Path: agent.PlistPath()}, status)
	})
	t.Run("when the service is loaded and running, returns its pid and how it last exited", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))

		status, err := agent.Status(ctx)

		require.NoError(t, err)
		assert.Equal(t, &model.DaemonStatus{
			Label:    "com.kowalski.daemon",
			Path:     agent.PlistPath(),
			Current:  true,
			Loaded:   true,
			PID:      4242,
			LastExit: "1",
		}, status)
		assert.Equal(t, []string{"print", "gui/501/com.kowalski.daemon"}, launchctl.calls[len(launchctl.calls)-1])
	})
	t.Run("when the service is loaded and never exited, returns no last exit", func(t *testing.T) {
		agent := newAgent(t, &fakeLaunchctl{loaded: true, printOutput: neverExitedPrint})

		status, err := agent.Status(ctx)

		require.NoError(t, err)
		assert.True(t, status.Loaded)
		assert.Zero(t, status.PID)
		assert.Empty(t, status.LastExit)
	})
	t.Run("when the service file was written for another kow binary, returns it as not current", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		agent.KowDigest = "digest-2"

		status, err := agent.Status(ctx)

		require.NoError(t, err)
		assert.False(t, status.Current)
		assert.True(t, status.Loaded)
	})
}

// TestAgentInstall covers:
// - when there is no service, writes the service file and bootstraps it
// - when the agent runs in the user domain, limits the service to Background sessions
// - when the current service file is loaded, does nothing
// - when the current service file is loaded but kow run is not running, starts it
// - when the loaded service file is out of date, rewrites it, boots the old service out and bootstraps the new one
// - when the kow binary changed at the same path, reloads the service
// - when launchd refuses the bootstrap while the old kow run is stopping, tries again
// - when launchd keeps refusing the bootstrap after a bootout, gives up after five tries with its output
// - when launchctl fails, returns an error with its output
func TestAgentInstall(t *testing.T) {
	ctx := context.Background()

	t.Run("when there is no service, writes the service file and bootstraps it", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)

		require.NoError(t, agent.Install(ctx))

		assert.Equal(t, [][]string{{"bootstrap", "gui/501", agent.PlistPath()}}, launchctl.changes())
		assert.Equal(t, filepath.Join(agent.Dir, "com.kowalski.daemon.plist"), agent.PlistPath())
		plist, err := os.ReadFile(agent.PlistPath())
		require.NoError(t, err)
		for _, part := range []string{
			"<key>Label</key>\n\t<string>com.kowalski.daemon</string>",
			"<key>ProgramArguments</key>\n\t<array>\n\t\t<string>/opt/bin/kow</string>\n\t\t<string>run</string>\n\t</array>",
			"<key>KOWALSKI_HOME</key>\n\t\t<string>/data/kow</string>",
			"<key>PATH</key>\n\t\t<string>/opt/bin:/usr/bin</string>",
			"<key>StandardOutPath</key>\n\t<string>/data/kow/run.log</string>",
			"<key>StandardErrorPath</key>\n\t<string>/data/kow/run.log</string>",
			"<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>",
			"sha256 digest-1",
		} {
			assert.Contains(t, string(plist), part)
		}
		assert.NotContains(t, string(plist), "LimitLoadToSessionType")
	})
	t.Run("when the agent runs in the user domain, limits the service to Background sessions", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		agent.Domain = "user/502"

		require.NoError(t, agent.Install(ctx))

		assert.Equal(t, [][]string{{"bootstrap", "user/502", agent.PlistPath()}}, launchctl.changes())
		plist, err := os.ReadFile(agent.PlistPath())
		require.NoError(t, err)
		assert.Contains(t, string(plist), "<key>LimitLoadToSessionType</key>\n\t<string>Background</string>")
	})
	t.Run("when the current service file is loaded, does nothing", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls = nil

		require.NoError(t, agent.Install(ctx))

		assert.Empty(t, launchctl.changes())
	})
	t.Run("when the current service file is loaded but kow run is not running, starts it", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: neverExitedPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls = nil

		require.NoError(t, agent.Install(ctx))

		assert.Equal(t, [][]string{{"kickstart", "gui/501/com.kowalski.daemon"}}, launchctl.changes())
	})
	t.Run("when the loaded service file is out of date, rewrites it, boots the old service out and bootstraps the new one", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls = nil
		agent.PathList = "/opt/bin:/usr/local/bin:/usr/bin"

		require.NoError(t, agent.Install(ctx))

		assert.Equal(t, [][]string{{"bootout", "gui/501/com.kowalski.daemon"}, {"bootstrap", "gui/501", agent.PlistPath()}}, launchctl.changes())
		plist, err := os.ReadFile(agent.PlistPath())
		require.NoError(t, err)
		assert.Contains(t, string(plist), "/opt/bin:/usr/local/bin:/usr/bin")
	})
	t.Run("when the kow binary changed at the same path, reloads the service", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls = nil
		agent.KowDigest = "digest-2"

		require.NoError(t, agent.Install(ctx))

		assert.Equal(t, [][]string{{"bootout", "gui/501/com.kowalski.daemon"}, {"bootstrap", "gui/501", agent.PlistPath()}}, launchctl.changes())
		status, err := agent.Status(ctx)
		require.NoError(t, err)
		assert.True(t, status.Current)
	})
	t.Run("when launchd refuses the bootstrap while the old kow run is stopping, tries again", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls, launchctl.bootstrapFailures = nil, 2
		agent.KowDigest = "digest-2"

		require.NoError(t, agent.Install(ctx))

		bootstrap := []string{"bootstrap", "gui/501", agent.PlistPath()}
		assert.Equal(t, [][]string{{"bootout", "gui/501/com.kowalski.daemon"}, bootstrap, bootstrap, bootstrap}, launchctl.changes())
	})
	t.Run("when launchd keeps refusing the bootstrap after a bootout, gives up after five tries with its output", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls, launchctl.bootstrapFailures = nil, 10
		agent.KowDigest = "digest-2"

		err := agent.Install(ctx)

		assert.ErrorContains(t, err, "Input/output error")
		assert.Len(t, launchctl.changes(), 1+5)
	})
	t.Run("when launchctl fails, returns an error with its output", func(t *testing.T) {
		agent := newAgent(t, &fakeLaunchctl{failOn: "bootstrap"})

		err := agent.Install(ctx)

		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "launchctl bootstrap") && strings.Contains(err.Error(), "Input/output error"), err.Error())
	})
}

// TestAgentRestart covers:
// - when the service is loaded, kickstarts it with -k so launchd stops kow run and starts it again
// - when launchctl fails, returns an error with its output
func TestAgentRestart(t *testing.T) {
	ctx := context.Background()

	t.Run("when the service is loaded, kickstarts it with -k so launchd stops kow run and starts it again", func(t *testing.T) {
		launchctl := &fakeLaunchctl{loaded: true, printOutput: runningPrint}
		agent := newAgent(t, launchctl)

		require.NoError(t, agent.Restart(ctx))

		assert.Equal(t, [][]string{{"kickstart", "-k", "gui/501/com.kowalski.daemon"}}, launchctl.changes())
	})
	t.Run("when launchctl fails, returns an error with its output", func(t *testing.T) {
		agent := newAgent(t, &fakeLaunchctl{failOn: "kickstart"})

		err := agent.Restart(ctx)

		require.Error(t, err)
		assert.ErrorContains(t, err, "launchctl kickstart -k gui/501/com.kowalski.daemon")
		assert.ErrorContains(t, err, "Input/output error")
	})
}

// TestAgentRemove covers:
// - when the service is loaded, boots it out, deletes the service file and returns true
// - when there is no service, does nothing and returns false
// - when the service file exists but is not loaded, deletes it and returns true
func TestAgentRemove(t *testing.T) {
	ctx := context.Background()

	t.Run("when the service is loaded, boots it out, deletes the service file and returns true", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.calls = nil

		removed, err := agent.Remove(ctx)

		require.NoError(t, err)
		assert.True(t, removed)
		assert.Equal(t, [][]string{{"bootout", "gui/501/com.kowalski.daemon"}}, launchctl.changes())
		assert.NoFileExists(t, agent.PlistPath())
	})
	t.Run("when there is no service, does nothing and returns false", func(t *testing.T) {
		launchctl := &fakeLaunchctl{}
		agent := newAgent(t, launchctl)

		removed, err := agent.Remove(ctx)

		require.NoError(t, err)
		assert.False(t, removed)
		assert.Empty(t, launchctl.changes())
	})
	t.Run("when the service file exists but is not loaded, deletes it and returns true", func(t *testing.T) {
		launchctl := &fakeLaunchctl{printOutput: runningPrint}
		agent := newAgent(t, launchctl)
		require.NoError(t, agent.Install(ctx))
		launchctl.loaded = false
		launchctl.calls = nil

		removed, err := agent.Remove(ctx)

		require.NoError(t, err)
		assert.True(t, removed)
		assert.Empty(t, launchctl.changes())
		assert.NoFileExists(t, agent.PlistPath())
	})
}
