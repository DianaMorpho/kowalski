package launchd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/avast/retry-go/v4"
	"github.com/google/renameio/v2"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	labelPrefix     = "com.kowalski.daemon"
	desktopManager  = "Aqua"
	backgroundType  = "Background"
	userDomainPref  = "user/"
	homeVariable    = "KOWALSKI_HOME"
	pathVariable    = "PATH"
	throttleSeconds = 30
	plistPerm       = 0o644
	labelHashBytes  = 4
	// bootstrapAttempts gives the old kow run, which launchd stops with SIGTERM, a few seconds to exit.
	bootstrapAttempts = 5
)

var (
	pidRegexp      = regexp.MustCompile(`(?m)^\s*pid = (\d+)$`)
	lastExitRegexp = regexp.MustCompile(`(?m)^\s*last exit code = (.+)$`)
)

type RunFunc func(ctx context.Context, args ...string) (output []byte, err error)

// Agent is the launchd user agent that keeps kow run running for one Kowalski home: it starts kow run at login,
// starts it again when it fails, and writes what it prints to run.log in the home.
type Agent struct {
	Dir     string
	Label   string
	KowPath string
	Home    string
	LogPath string
	// KowDigest is the sha256 of the kow binary; the service file records it, so installing a new kow at the same path
	// makes the file out of date and kow setup install restarts kow run with the new binary.
	KowDigest string
	// PathList is the PATH kow run gets, so it finds botmux, git and the LLM CLI as the user's shell does.
	PathList string
	// Domain is the launchd domain the agent runs in: gui/<uid> when the user is logged in to the desktop, and user/<uid>
	// on a host the user only reaches over ssh, where launchd has no gui domain.
	Domain string
	// RetryDelay is the wait between the tries to load the new service after unloading the old one.
	RetryDelay time.Duration
	Run        RunFunc
}

// NewAgent returns the agent of home; the agent of the default home is labelled com.kowalski.daemon, and the agent of
// another home gets a label of its own, so setting up a second home does not touch the first one's service.
func NewAgent(ctx context.Context, dir, home, defaultHome, kowPath, logPath, pathList string) *Agent {
	return &Agent{
		Dir:        dir,
		Label:      Label(home, defaultHome),
		KowPath:    kowPath,
		Home:       home,
		LogPath:    logPath,
		KowDigest:  FileDigest(kowPath),
		PathList:   pathList,
		Domain:     Domain(ctx, runLaunchctl, os.Getuid()),
		RetryDelay: time.Second,
		Run:        runLaunchctl,
	}
}

// FileDigest returns the sha256 of the file, or an empty string when it can not be read.
func FileDigest(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return ""
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// Domain returns gui/<uid> when launchd manages the user's desktop session, and user/<uid> otherwise.
func Domain(ctx context.Context, run RunFunc, uid int) string {
	output, err := run(ctx, "managername")
	if err == nil && strings.TrimSpace(string(output)) == desktopManager {
		return "gui/" + strconv.Itoa(uid)
	}
	return "user/" + strconv.Itoa(uid)
}

func Label(home, defaultHome string) string {
	if filepath.Clean(home) == filepath.Clean(defaultHome) {
		return labelPrefix
	}
	sum := sha256.Sum256([]byte(filepath.Clean(home)))
	return labelPrefix + "." + hex.EncodeToString(sum[:labelHashBytes])
}

func (a *Agent) PlistPath() string {
	return filepath.Join(a.Dir, a.Label+".plist")
}

func (a *Agent) Status(ctx context.Context) (*model.DaemonStatus, error) {
	status := &model.DaemonStatus{Label: a.Label, Path: a.PlistPath()}
	current, err := a.isCurrent()
	if err != nil {
		return nil, err
	}
	status.Current = current
	output, err := a.Run(ctx, "print", a.target())
	if err != nil {
		return status, nil
	}
	status.Loaded = true
	if match := pidRegexp.FindSubmatch(output); match != nil {
		status.PID, _ = strconv.Atoi(string(match[1]))
	}
	if match := lastExitRegexp.FindSubmatch(output); match != nil && !strings.HasPrefix(string(match[1]), "(never") {
		status.LastExit = strings.TrimSpace(string(match[1]))
	}
	return status, nil
}

// Install writes the service file and loads it, reloading a service whose file changed, and starts kow run when the
// current file is loaded but kow run is not running; it does nothing when kow run runs from the current file.
func (a *Agent) Install(ctx context.Context) error {
	status, err := a.Status(ctx)
	if err != nil {
		return err
	}
	if status.Current && status.Loaded {
		if status.PID != 0 {
			return nil
		}
		return a.launchctl(ctx, "kickstart", a.target())
	}
	if !status.Current {
		if err := os.MkdirAll(a.Dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", a.Dir, err)
		}
		if err := renameio.WriteFile(a.PlistPath(), a.plist(), plistPerm); err != nil {
			return fmt.Errorf("write %s: %w", a.PlistPath(), err)
		}
	}
	if !status.Loaded {
		return a.bootstrap(ctx)
	}
	if err := a.launchctl(ctx, "bootout", a.target()); err != nil {
		return err
	}
	return retry.Do(func() error { return a.bootstrap(ctx) }, retry.Context(ctx), retry.Attempts(bootstrapAttempts),
		retry.Delay(a.RetryDelay), retry.DelayType(retry.FixedDelay), retry.LastErrorOnly(true))
}

func (a *Agent) bootstrap(ctx context.Context) error {
	return a.launchctl(ctx, "bootstrap", a.Domain, a.PlistPath())
}

// Restart stops kow run and starts it again, so it reads config.json anew.
func (a *Agent) Restart(ctx context.Context) error {
	return a.launchctl(ctx, "kickstart", "-k", a.target())
}

// Remove stops kow run, unloads the service and deletes its file; it returns false when there was no service.
func (a *Agent) Remove(ctx context.Context) (bool, error) {
	status, err := a.Status(ctx)
	if err != nil {
		return false, err
	}
	if status.Loaded {
		if err := a.launchctl(ctx, "bootout", a.target()); err != nil {
			return false, err
		}
	}
	err = os.Remove(a.PlistPath())
	if errors.Is(err, fs.ErrNotExist) {
		return status.Loaded, nil
	}
	if err != nil {
		return false, fmt.Errorf("remove %s: %w", a.PlistPath(), err)
	}
	return true, nil
}

func (a *Agent) isCurrent() (bool, error) {
	data, err := os.ReadFile(a.PlistPath())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", a.PlistPath(), err)
	}
	return bytes.Equal(data, a.plist()), nil
}

func (a *Agent) target() string {
	return a.Domain + "/" + a.Label
}

func (a *Agent) launchctl(ctx context.Context, args ...string) error {
	output, err := a.Run(ctx, args...)
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(output))
	}
	return nil
}

func (a *Agent) plist() []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
`)
	b.WriteString("<!-- written by kow setup install for the kow binary with sha256 " + a.KowDigest + " -->\n")
	b.WriteString(`<plist version="1.0">
<dict>
`)
	writeString(&b, "Label", a.Label)
	if strings.HasPrefix(a.Domain, userDomainPref) {
		writeString(&b, "LimitLoadToSessionType", backgroundType)
	}
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, arg := range []string{a.KowPath, "run"} {
		b.WriteString("\t\t<string>" + escape(arg) + "</string>\n")
	}
	b.WriteString("\t</array>\n\t<key>EnvironmentVariables</key>\n\t<dict>\n")
	for _, variable := range [][2]string{{homeVariable, a.Home}, {pathVariable, a.PathList}} {
		b.WriteString("\t\t<key>" + variable[0] + "</key>\n\t\t<string>" + escape(variable[1]) + "</string>\n")
	}
	b.WriteString("\t</dict>\n")
	writeString(&b, "WorkingDirectory", a.Home)
	writeString(&b, "StandardOutPath", a.LogPath)
	writeString(&b, "StandardErrorPath", a.LogPath)
	b.WriteString("\t<key>RunAtLoad</key>\n\t<true/>\n")
	b.WriteString("\t<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>\n")
	b.WriteString("\t<key>ThrottleInterval</key>\n\t<integer>" + strconv.Itoa(throttleSeconds) + "</integer>\n")
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

func writeString(b *bytes.Buffer, key, value string) {
	b.WriteString("\t<key>" + key + "</key>\n\t<string>" + escape(value) + "</string>\n")
}

func escape(value string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(value))
	return b.String()
}

func runLaunchctl(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
}
