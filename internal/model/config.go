package model

import (
	"cmp"
	"fmt"
	"net"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultNotesDirName = "notes"
	maxPort             = 65535
	// DefaultRecycleDelay is how long the session of a delivered task lives on before Kowalski closes it.
	DefaultRecycleDelay = 30 * time.Minute
	// DefaultTriageMaxAutoRounds is how many rounds in a row Kowalski answers or pushes back a bot without the user.
	DefaultTriageMaxAutoRounds = 2
	// DefaultHumanQuietWindow is how long after the user last wrote in a task's thread Kowalski counts the user present.
	DefaultHumanQuietWindow = 5 * time.Minute
)

const (
	LLMCLIAgy    = "agy"
	LLMCLIClaude = "claude"
	LLMCLICodex  = "codex"
	LLMCLICursor = "cursor"
	// LLMCLIOpenAI is not a CLI but an OpenAI-compatible chat completions endpoint kow calls over HTTP.
	LLMCLIOpenAI = "openai"
)

var (
	llmCLIs               = []string{LLMCLIAgy, LLMCLIClaude, LLMCLICodex, LLMCLICursor, LLMCLIOpenAI}
	envVariableNameRegexp = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Config is what kow needs to run on its own: the LLM CLI it asks, how often it rewrites the notes and where it keeps
// them, the local dashboard, and, only for urgent decisions sent through botmux as well, the user and the bot.
type Config struct {
	// UserOpenID is the user's open id in the bot's chat app; without it kow tells the user apart only by the
	// sessions' own metadata.
	UserOpenID string
	// UrgentBotAppID is the bot botmux runs to message the user about urgent decisions when UrgentBotmuxNotify is on.
	UrgentBotAppID string
	// UrgentBotmuxNotify is nil when no layer sets it, so a higher layer can turn off what a lower one turned on.
	UrgentBotmuxNotify *bool
	LLMCLI             string
	// LLMBin is the executable kow runs as the LLM CLI, such as a wrapper script that sets up what the CLI needs under
	// launchd; empty runs the CLI's own command, found on PATH or in ~/.local/bin.
	LLMBin string
	// LLMModel is the model the LLM CLI or endpoint runs; empty means the CLI's default, and openai needs one.
	LLMModel string
	// LLMBaseURL is the OpenAI-compatible endpoint openai calls; empty means OpenAI's own.
	LLMBaseURL string
	// LLMAPIKeyEnv names the environment variable that holds the API key of openai; the key itself is never stored.
	LLMAPIKeyEnv  string
	NotesInterval time.Duration
	// NotesDir is the notes vault; empty means the notes folder in the Kowalski home.
	NotesDir string
	// ObsidianVault is the name Obsidian knows the notes vault by, for obsidian:// links; empty means the folder name.
	ObsidianVault string
	// DashboardPort is the local port of the dashboard; 0 lets kow pick a free one.
	DashboardPort int
	// KowalskiBotAppID is the bot that posts the tasks Kowalski hands to other bots, and the only one that mentions the
	// user.
	KowalskiBotAppID string
	// WorkChatID is the chat where each task Kowalski hands to a bot gets its own thread.
	WorkChatID string
	// RecycleDelay is how long the session of a delivered task lives on before Kowalski closes it; 0 means
	// DefaultRecycleDelay, which kow keeps out of config.json so that an older config stays as it is.
	RecycleDelay time.Duration
	// BotProfiles are the bots Kowalski can hand tasks to, as config.json lists them; bot_profiles.json lists them when
	// config.json does not.
	BotProfiles []*BotProfile
	// KowalskiUserOpenID is the user's open id in the app of the Kowalski bot, which messages the user about the tasks
	// that need the user urgently; every app gives the user another open id. Empty means the one botmux recorded for that app,
	// else UserOpenID.
	KowalskiUserOpenID string
	// TriageMaxAutoRounds is how many rounds in a row Kowalski answers or pushes back a bot before it asks the user; 0
	// means DefaultTriageMaxAutoRounds, which kow keeps out of config.json.
	TriageMaxAutoRounds int
	// TriageHumanQuietWindow is how long after the user last wrote in a task's thread Kowalski counts the user present
	// and leaves the bot to the user; 0 means DefaultHumanQuietWindow, which kow keeps out of config.json.
	TriageHumanQuietWindow time.Duration
	// MessageLinkCmd is the command that finds the links opening the messages of the decision items, run without a
	// shell; empty leaves each item with the link of its session.
	MessageLinkCmd string
	// MonthlyBudgetUSD is what the user may spend on LLMs a calendar month, which the usage report measures this month's
	// cost against; 0 sets no budget.
	MonthlyBudgetUSD float64
	// NodeListen is the host:port where kow run takes the reports of the kow nodes on other machines; empty serves no
	// node API.
	NodeListen string
	// WorklogSourceCmd is the command that measures the sessions' effort outside Kowalski, run without a shell; empty
	// estimates every session from its messages.
	WorklogSourceCmd string
	// WorklogSyncCmd is the command that records the worklog outside Kowalski, such as in an issue tracker, run without
	// a shell; empty syncs nothing.
	WorklogSyncCmd string
	// BackendSwitchCmd is the command that reports and switches Kowalski's LLM backend profiles from the dashboard, run
	// without a shell; empty hides the backend switcher.
	BackendSwitchCmd string
}

// LLMCLIBinary is the command that runs the LLM CLI, which is its name except for Cursor's.
func LLMCLIBinary(cli string) string {
	if cli == LLMCLICursor {
		return CursorAgentBinary
	}
	return cli
}

func DefaultConfig() *Config {
	return &Config{LLMCLI: LLMCLIAgy, NotesInterval: time.Hour}
}

// Over returns the config with each field c leaves empty taken from lower, so c wins where both are set.
func (c *Config) Over(lower *Config) *Config {
	return &Config{
		UserOpenID:         cmp.Or(c.UserOpenID, lower.UserOpenID),
		UrgentBotAppID:     cmp.Or(c.UrgentBotAppID, lower.UrgentBotAppID),
		UrgentBotmuxNotify: cmp.Or(c.UrgentBotmuxNotify, lower.UrgentBotmuxNotify),
		LLMCLI:             cmp.Or(c.LLMCLI, lower.LLMCLI),
		LLMBin:             cmp.Or(c.LLMBin, lower.LLMBin),
		LLMModel:           cmp.Or(c.LLMModel, lower.LLMModel),
		LLMBaseURL:         cmp.Or(c.LLMBaseURL, lower.LLMBaseURL),
		LLMAPIKeyEnv:       cmp.Or(c.LLMAPIKeyEnv, lower.LLMAPIKeyEnv),
		NotesInterval:      cmp.Or(c.NotesInterval, lower.NotesInterval),
		NotesDir:           cmp.Or(c.NotesDir, lower.NotesDir),
		ObsidianVault:      cmp.Or(c.ObsidianVault, lower.ObsidianVault),
		DashboardPort:      cmp.Or(c.DashboardPort, lower.DashboardPort),
		KowalskiBotAppID:   cmp.Or(c.KowalskiBotAppID, lower.KowalskiBotAppID),
		WorkChatID:         cmp.Or(c.WorkChatID, lower.WorkChatID),
		RecycleDelay:       cmp.Or(c.RecycleDelay, lower.RecycleDelay),
		BotProfiles:        orProfiles(c.BotProfiles, lower.BotProfiles),

		KowalskiUserOpenID:     cmp.Or(c.KowalskiUserOpenID, lower.KowalskiUserOpenID),
		TriageMaxAutoRounds:    cmp.Or(c.TriageMaxAutoRounds, lower.TriageMaxAutoRounds),
		TriageHumanQuietWindow: cmp.Or(c.TriageHumanQuietWindow, lower.TriageHumanQuietWindow),
		MessageLinkCmd:         cmp.Or(c.MessageLinkCmd, lower.MessageLinkCmd),
		MonthlyBudgetUSD:       cmp.Or(c.MonthlyBudgetUSD, lower.MonthlyBudgetUSD),
		NodeListen:             cmp.Or(c.NodeListen, lower.NodeListen),
		WorklogSourceCmd:       cmp.Or(c.WorklogSourceCmd, lower.WorklogSourceCmd),
		WorklogSyncCmd:         cmp.Or(c.WorklogSyncCmd, lower.WorklogSyncCmd),
		BackendSwitchCmd:       cmp.Or(c.BackendSwitchCmd, lower.BackendSwitchCmd),
	}
}

func orProfiles(profiles, lower []*BotProfile) []*BotProfile {
	if len(profiles) > 0 {
		return profiles
	}
	return lower
}

func (c *Config) Validate() error {
	if c.LLMCLI != "" && !slices.Contains(llmCLIs, c.LLMCLI) {
		return fmt.Errorf("%w: %q, use one of %s", ErrUnknownLLMCLI, c.LLMCLI, strings.Join(llmCLIs, ", "))
	}
	if c.LLMCLI == LLMCLIOpenAI && c.LLMModel == "" {
		return ErrOpenAINeedsModel
	}
	if c.LLMAPIKeyEnv != "" && !envVariableNameRegexp.MatchString(c.LLMAPIKeyEnv) {
		return ErrBadAPIKeyEnv
	}
	if c.NotesInterval < 0 {
		return ErrNegativeNotesInterval
	}
	if c.DashboardPort < 0 || c.DashboardPort > maxPort {
		return fmt.Errorf("%w: %d", ErrBadDashboardPort, c.DashboardPort)
	}
	if c.RecycleDelay < 0 {
		return ErrNegativeRecycleDelay
	}
	if c.TriageMaxAutoRounds < 0 {
		return ErrNegativeTriageRounds
	}
	if c.TriageHumanQuietWindow < 0 {
		return ErrNegativeQuietWindow
	}
	if c.MonthlyBudgetUSD < 0 {
		return ErrNegativeBudget
	}
	if err := validateListenAddress(c.NodeListen); err != nil {
		return err
	}
	return ValidateBotProfiles(c.BotProfiles)
}

// CheckTaskDelegation says what is missing for Kowalski to hand tasks to other bots: the bot it posts as and the chat
// it posts in.
func (c *Config) CheckTaskDelegation() error {
	switch {
	case c.KowalskiBotAppID == "":
		return ErrNoKowalskiBot
	case c.WorkChatID == "":
		return ErrNoWorkChat
	}
	return nil
}

func (c *Config) EffectiveRecycleDelay() time.Duration {
	return cmp.Or(c.RecycleDelay, DefaultRecycleDelay)
}

func (c *Config) EffectiveTriageMaxAutoRounds() int {
	return cmp.Or(c.TriageMaxAutoRounds, DefaultTriageMaxAutoRounds)
}

func (c *Config) EffectiveHumanQuietWindow() time.Duration {
	return cmp.Or(c.TriageHumanQuietWindow, DefaultHumanQuietWindow)
}

// CheckBotmuxNotify tells kow run that urgent decisions can not go through botmux without the bot and the user; kow
// setup reports the same as blocked items instead.
func (c *Config) CheckBotmuxNotify() error {
	if c.UrgentBotmuxNotifyOn() && (c.UrgentBotAppID == "" || c.UserOpenID == "") {
		return ErrBotmuxNotifyNeedsBot
	}
	return nil
}

func (c *Config) UrgentBotmuxNotifyOn() bool {
	return c.UrgentBotmuxNotify != nil && *c.UrgentBotmuxNotify
}

// Equal compares the values, not where UrgentBotmuxNotify and the bot profiles point.
func (c *Config) Equal(other *Config) bool {
	a, b := *c, *other
	if (a.UrgentBotmuxNotify == nil) != (b.UrgentBotmuxNotify == nil) || a.UrgentBotmuxNotifyOn() != b.UrgentBotmuxNotifyOn() {
		return false
	}
	if !slices.EqualFunc(a.BotProfiles, b.BotProfiles, (*BotProfile).Equal) {
		return false
	}
	a.UrgentBotmuxNotify, b.UrgentBotmuxNotify = nil, nil
	a.BotProfiles, b.BotProfiles = nil, nil
	return reflect.DeepEqual(a, b)
}

// validateListenAddress checks a host:port to listen on, which may leave out the host but not the port.
func validateListenAddress(address string) error {
	if address == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %q: %w", ErrBadNodeListen, address, err)
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > maxPort {
		return fmt.Errorf("%w: %q", ErrBadNodeListen, address)
	}
	return nil
}

// ObsidianVaultName is the name Obsidian knows the notes vault of the Kowalski home by.
func (c *Config) ObsidianVaultName(home string) string {
	return cmp.Or(c.ObsidianVault, filepath.Base(c.NotesPath(home)))
}

// NotesPath is the notes vault of the Kowalski home.
func (c *Config) NotesPath(home string) string {
	return cmp.Or(c.NotesDir, filepath.Join(home, defaultNotesDirName))
}
