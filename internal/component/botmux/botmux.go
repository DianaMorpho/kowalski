package botmux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type observeOutput struct {
	Daemons []struct {
		LarkAppID string `json:"larkAppId"`
		Probe     struct {
			Status string `json:"status"`
		} `json:"probe"`
		Sessions []struct {
			Identity struct {
				SessionID        string `json:"sessionId"`
				LarkAppID        string `json:"larkAppId"`
				ChatID           string `json:"chatId"`
				ChatType         string `json:"chatType"`
				ThreadID         string `json:"threadId"`
				RootMessageID    string `json:"rootMessageId"`
				BotName          string `json:"botName"`
				FeishuThreadLink string `json:"feishuThreadLink"`
				FeishuChatLink   string `json:"feishuChatLink"`
			} `json:"identity"`
			CLI struct {
				ID string `json:"id"`
			} `json:"cli"`
			Liveness         string `json:"liveness"`
			Closed           bool   `json:"closed"`
			LastActivityAt   int64  `json:"lastActivityAt"`
			WorkingDirectory string `json:"workingDirectory"`
			Task             struct {
				Kind    string `json:"kind"`
				Reason  string `json:"reason"`
				Detail  string `json:"detail"`
				At      int64  `json:"at"`
				Summary string `json:"summary"`
			} `json:"task"`
			Raw struct {
				Title    string `json:"title"`
				Headless struct {
					ID string `json:"id"`
				} `json:"headless"`
				SpawnedAt  int64           `json:"spawnedAt"`
				TokenUsage *observedTokens `json:"tokenUsage"`
				observedInput
			} `json:"raw"`
		} `json:"sessions"`
	} `json:"daemons"`
}

// observedInput is botmux's preview of the last message that came into a session.
type observedInput struct {
	PreviewUserText     string      `json:"previewUserText"`
	PreviewUserFullText string      `json:"previewUserFullText"`
	PreviewUserAt       epochMillis `json:"previewUserAt"`
	LastInputFromBot    bool        `json:"lastInputFromBot"`
}

func (o *observedInput) toInput() *model.SessionInput {
	text := o.PreviewUserFullText
	if text == "" {
		text = o.PreviewUserText
	}
	if text == "" || o.PreviewUserAt == 0 {
		return nil
	}
	return &model.SessionInput{Text: text, At: time.UnixMilli(int64(o.PreviewUserAt)).UTC(), FromBot: o.LastInputFromBot}
}

// epochMillis is a time in milliseconds that botmux writes as a number or as a string of digits.
type epochMillis int64

func (m *epochMillis) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "" || text == "null" {
		*m = 0
		return nil
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		*m = 0
		return nil
	}
	*m = epochMillis(value)
	return nil
}

// observedTokens is what botmux counts a session used since it began; inputTokens leaves out the cache's tokens.
type observedTokens struct {
	InputTokens       int64  `json:"inputTokens"`
	OutputTokens      int64  `json:"outputTokens"`
	CacheReadTokens   int64  `json:"cacheReadTokens"`
	CacheCreateTokens int64  `json:"cacheCreateTokens"`
	Model             string `json:"model"`
	Turns             int64  `json:"turns"`
	Models            []struct {
		Model             string `json:"model"`
		InputTokens       int64  `json:"inputTokens"`
		OutputTokens      int64  `json:"outputTokens"`
		CacheReadTokens   int64  `json:"cacheReadTokens"`
		CacheCreateTokens int64  `json:"cacheCreateTokens"`
	} `json:"models"`
}

func (o *observedTokens) toUsage() *model.SessionTokenUsage {
	if o == nil {
		return nil
	}
	usage := &model.SessionTokenUsage{
		Model:  o.Model,
		Totals: model.TokenCounts{Input: o.InputTokens, Output: o.OutputTokens, CacheRead: o.CacheReadTokens, CacheCreate: o.CacheCreateTokens},
		Turns:  o.Turns,
	}
	for _, count := range o.Models {
		usage.ByModel = append(usage.ByModel, model.ModelTokens{
			Model:  count.Model,
			Tokens: model.TokenCounts{Input: count.InputTokens, Output: count.OutputTokens, CacheRead: count.CacheReadTokens, CacheCreate: count.CacheCreateTokens},
		})
	}
	return usage
}

const (
	observeTimeout        = 30 * time.Second
	observeSessionTimeout = 5 * time.Second
	stderrTailBytes       = 500
	observeProbeStatusOK  = "ok"
)

var ErrTimeout = errors.New("botmux call timed out")

type SessionLister struct {
	ProjectsDir string
	Timeout     time.Duration
	RunObserve  func(ctx context.Context) ([]byte, error)
}

func NewSessionLister() (*SessionLister, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home dir: %w", err)
	}
	return &SessionLister{
		ProjectsDir: filepath.Join(home, ".claude", "projects"),
		Timeout:     observeTimeout,
		RunObserve:  runBotmuxObserve,
	}, nil
}

func runBotmuxObserve(ctx context.Context) ([]byte, error) {
	return runObserve(ctx, "--include-task", "--include-raw")
}

func runObserve(ctx context.Context, args ...string) ([]byte, error) {
	data, err := newCommand(ctx, append([]string{"observe"}, args...)...).Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr := bytes.TrimSpace(exitErr.Stderr)
		return nil, fmt.Errorf("%w: %s", err, stderr[max(0, len(stderr)-stderrTailBytes):])
	}
	return data, err
}

func ParseObserve(data []byte) ([]*model.Session, []string, error) {
	var out observeOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, fmt.Errorf("parse observe output: %w", err)
	}
	var sessions []*model.Session
	var failedAppIDs []string
	for _, daemon := range out.Daemons {
		if daemon.Probe.Status != observeProbeStatusOK {
			failedAppIDs = append(failedAppIDs, daemon.LarkAppID)
			continue
		}
		for _, raw := range daemon.Sessions {
			link := raw.Identity.FeishuThreadLink
			if link == "" {
				link = raw.Identity.FeishuChatLink
			}
			sessions = append(sessions, &model.Session{
				ID:               raw.Identity.SessionID,
				CLI:              raw.CLI.ID,
				BotAppID:         raw.Identity.LarkAppID,
				BotName:          raw.Identity.BotName,
				ChatID:           raw.Identity.ChatID,
				ChatType:         raw.Identity.ChatType,
				ThreadID:         raw.Identity.ThreadID,
				RootMessageID:    raw.Identity.RootMessageID,
				HeadlessID:       raw.Raw.Headless.ID,
				Title:            raw.Raw.Title,
				Link:             link,
				WorkingDirectory: raw.WorkingDirectory,
				Liveness:         raw.Liveness,
				Closed:           raw.Closed,
				LastActivityAt:   parseEpochMillis(raw.LastActivityAt),
				Task: model.Task{
					Kind:    raw.Task.Kind,
					Reason:  raw.Task.Reason,
					Detail:  raw.Task.Detail,
					Summary: raw.Task.Summary,
					At:      parseEpochMillis(raw.Task.At),
				},
				SpawnedAt:  parseEpochMillis(raw.Raw.SpawnedAt),
				TokenUsage: raw.Raw.TokenUsage.toUsage(),
				LastInput:  raw.Raw.toInput(),
			})
		}
	}
	return sessions, failedAppIDs, nil
}

func parseEpochMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func FindTranscript(projectsDir, sessionID string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(projectsDir, "*", sessionID+".jsonl"))
	if err != nil {
		return "", fmt.Errorf("find transcript: %w", err)
	}
	if len(matches) == 0 {
		return "", nil
	}
	return matches[0], nil
}

func (l *SessionLister) List(ctx context.Context) ([]*model.Session, []string, error) {
	data, err := l.observe(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("run botmux observe: %w", err)
	}
	sessions, failedAppIDs, err := ParseObserve(data)
	if err != nil {
		return nil, nil, err
	}
	for _, s := range sessions {
		s.TranscriptPath, err = FindTranscript(l.ProjectsDir, s.ID)
		if err != nil {
			return nil, nil, err
		}
	}
	return sessions, failedAppIDs, nil
}

func (l *SessionLister) observe(ctx context.Context) ([]byte, error) {
	return runWithTimeout(ctx, l.Timeout, l.RunObserve)
}

// runWithTimeout runs botmux with a deadline when timeout is positive, and returns ErrTimeout when botmux ran past it.
func runWithTimeout(ctx context.Context, timeout time.Duration, run func(ctx context.Context) ([]byte, error)) ([]byte, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	data, err := run(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w after %s", ErrTimeout, timeout)
	}
	return data, err
}

// observedSession is what botmux observe --session prints: the one session itself, not the daemons with their
// sessions, and with closed "unknown" when botmux has no such session.
type observedSession struct {
	Probe struct {
		Status string `json:"status"`
	} `json:"probe"`
	Raw struct {
		TokenUsage *observedTokens `json:"tokenUsage"`
		observedInput
	} `json:"raw"`
}

// SessionTokenReader reads the tokens botmux counts for one session, which botmux observe of all sessions leaves out
// for the open ones.
type SessionTokenReader struct {
	Timeout           time.Duration
	RunObserveSession func(ctx context.Context, sessionID string) ([]byte, error)
}

func NewSessionTokenReader() *SessionTokenReader {
	return &SessionTokenReader{Timeout: observeSessionTimeout, RunObserveSession: runBotmuxObserveSession}
}

func runBotmuxObserveSession(ctx context.Context, sessionID string) ([]byte, error) {
	return runObserve(ctx, "--session", sessionID, "--include-raw")
}

// Read returns nil when botmux counts no tokens for the session, as for a session that has not called its model yet, or
// on the first read of an agy session, whose tokens botmux counts only after.
func (r *SessionTokenReader) Read(ctx context.Context, sessionID string) (*model.SessionTokenUsage, error) {
	observed, err := r.ReadSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return observed.TokenUsage, nil
}

// ReadSession returns the tokens botmux counts for the session, nil when it counts none, and its preview of the
// session's last input, nil when it shows none.
func (r *SessionTokenReader) ReadSession(ctx context.Context, sessionID string) (*model.ObservedSession, error) {
	data, err := runWithTimeout(ctx, r.Timeout, func(ctx context.Context) ([]byte, error) { return r.RunObserveSession(ctx, sessionID) })
	if err != nil {
		return nil, fmt.Errorf("run botmux observe --session %s: %w", sessionID, err)
	}
	var out observedSession
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse observe output of session %s: %w", sessionID, err)
	}
	if out.Probe.Status != observeProbeStatusOK {
		return nil, fmt.Errorf("botmux observe --session %s: probe status %q", sessionID, out.Probe.Status)
	}
	return &model.ObservedSession{TokenUsage: out.Raw.TokenUsage.toUsage(), LastInput: out.Raw.toInput()}, nil
}

// Version returns what botmux --version prints, empty when botmux does not say.
func Version(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, observeSessionTimeout)
	defer cancel()
	data, err := newCommand(ctx, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
