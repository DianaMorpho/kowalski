package botmux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	sessionCommandTimeout = 30 * time.Second
	// startWaitSeconds is how long botmux session start waits for the first turn. kow takes the session as soon as
	// botmux created it; the turn goes on after the wait ends.
	startWaitSeconds  = "1"
	promptFilePattern = "kow-prompt-*.txt"

	resultStateCompleted = "completed"
)

// SessionController replies to headless sessions and starts them through botmux session. botmux session reads the
// prompt only from a file: with --prompt-file - it reads nothing from stdin and refuses the empty prompt.
type SessionController struct {
	Timeout time.Duration
	// TempDir holds the prompt file while botmux reads it; empty for the system's.
	TempDir string
	// RunSession runs botmux session with the args and returns what it printed on stdout, also when it fails.
	RunSession func(ctx context.Context, args []string) ([]byte, error)
}

func NewSessionController() *SessionController {
	return &SessionController{Timeout: sessionCommandTimeout, RunSession: runBotmuxSession}
}

// botmuxAnswer is the JSON botmux session prints, which says whether the call failed.
type botmuxAnswer interface {
	failure() string
}

type sessionError struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error"`
	ErrorCode string `json:"errorCode"`
}

type sendOutput struct {
	sessionError
	Trigger struct {
		sessionError
		TriggerID string `json:"triggerId"`
	} `json:"trigger"`
}

type resultOutput struct {
	sessionError
	State     string `json:"state"`
	TriggerID string `json:"triggerId"`
	Output    struct {
		Content string `json:"content"`
	} `json:"output"`
	FinishedAt time.Time `json:"finishedAt"`
}

type startOutput struct {
	sessionError
	HeadlessID      string `json:"headlessId"`
	BotmuxSessionID string `json:"botmuxSessionId"`
	TriggerID       string `json:"triggerId"`
}

// Reply gives the headless session the text as its next turn, and returns once botmux queued the turn.
func (c *SessionController) Reply(ctx context.Context, headlessID, text string) (*model.ReplyReceipt, error) {
	var out sendOutput
	err := c.run(ctx, text, &out, func(promptFile string) []string {
		return []string{"send", headlessID, "--prompt-file", promptFile, "--json"}
	})
	if err != nil {
		return nil, fmt.Errorf("reply to headless session %s: %w", headlessID, err)
	}
	return &model.ReplyReceipt{SessionID: headlessID, TriggerID: out.Trigger.TriggerID}, nil
}

// Start creates a headless session with the prompt as its first turn, and returns once botmux created the session.
func (c *SessionController) Start(ctx context.Context, start *model.SessionStart, prompt string) (*model.StartedSession, error) {
	var out startOutput
	err := c.run(ctx, prompt, &out, func(promptFile string) []string {
		return []string{
			"start", "--headless", "--bot", start.BotAppID, "--working-dir", start.WorkingDir, "--name", start.Title,
			"--prompt-file", promptFile, "--timeout", startWaitSeconds, "--json",
		}
	})
	if err == nil && out.BotmuxSessionID == "" {
		err = fmt.Errorf("%w: its answer has no botmuxSessionId", model.ErrBotmuxCallFailed)
	}
	if err != nil {
		return nil, fmt.Errorf("start a headless session of bot %s: %w", start.BotAppID, err)
	}
	return &model.StartedSession{SessionID: out.BotmuxSessionID, HeadlessID: out.HeadlessID, TriggerID: out.TriggerID, StartedAt: time.Now()}, nil
}

// Result reads the final answer of the headless session's latest turn.
func (c *SessionController) Result(ctx context.Context, headlessID string) (*model.HeadlessResult, error) {
	var out resultOutput
	if err := c.call(ctx, []string{"result", headlessID, "--json"}, &out); err != nil {
		return nil, fmt.Errorf("read the result of headless session %s: %w", headlessID, err)
	}
	return &model.HeadlessResult{
		TriggerID:  out.TriggerID,
		Completed:  out.State == resultStateCompleted,
		Content:    out.Output.Content,
		FinishedAt: out.FinishedAt.UTC(),
	}, nil
}

// run writes the prompt to a file only the user can read and calls botmux session with the args built around that
// file.
func (c *SessionController) run(ctx context.Context, prompt string, out botmuxAnswer, buildArgs func(promptFile string) []string) error {
	promptFile, err := c.writePrompt(prompt)
	if err != nil {
		return err
	}
	defer os.Remove(promptFile)
	return c.call(ctx, buildArgs(promptFile), out)
}

// call runs botmux session with the args and reads its JSON answer into out. The answer of a failed call carries
// botmux's error, which call returns.
func (c *SessionController) call(ctx context.Context, args []string, out botmuxAnswer) error {
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	stdout, runErr := c.RunSession(ctx, args)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w after %s", model.ErrBotmuxCallFailed, ErrTimeout, c.Timeout)
	}
	parseErr := json.Unmarshal(bytes.TrimSpace(stdout), out)
	switch {
	case parseErr == nil && out.failure() != "":
		return fmt.Errorf("%w: %s", model.ErrBotmuxCallFailed, out.failure())
	case runErr != nil:
		return fmt.Errorf("%w: %w", model.ErrBotmuxCallFailed, runErr)
	case parseErr != nil:
		return fmt.Errorf("%w: read its answer: %w", model.ErrBotmuxCallFailed, parseErr)
	}
	return nil
}

func (c *SessionController) writePrompt(prompt string) (string, error) {
	file, err := os.CreateTemp(c.TempDir, promptFilePattern)
	if err != nil {
		return "", fmt.Errorf("create prompt file: %w", err)
	}
	_, err = file.WriteString(prompt)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(file.Name())
		return "", fmt.Errorf("write prompt file: %w", err)
	}
	return file.Name(), nil
}

// failure is botmux's error when it says the call failed, empty when it succeeded.
func (e *sessionError) failure() string {
	switch {
	case e.OK:
		return ""
	case e.Error != "" && e.ErrorCode != "":
		return e.ErrorCode + ": " + e.Error
	case e.Error != "" || e.ErrorCode != "":
		return e.Error + e.ErrorCode
	default:
		return "botmux answered ok: false"
	}
}

// failure of a send is also the failure of its trigger, where botmux puts the error when it refuses the turn, such as
// session_not_found for a closed session.
func (o *sendOutput) failure() string {
	switch {
	case o.OK && o.Trigger.OK:
		return ""
	case o.Error != "" || o.ErrorCode != "":
		return o.sessionError.failure()
	default:
		return o.Trigger.failure()
	}
}

func runBotmuxSession(ctx context.Context, args []string) ([]byte, error) {
	stdout, err := newCommand(ctx, append([]string{"session"}, args...)...).Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr := bytes.TrimSpace(exitErr.Stderr)
		return stdout, fmt.Errorf("%w: %s", err, stderr[max(0, len(stderr)-stderrTailBytes):])
	}
	return stdout, err
}
