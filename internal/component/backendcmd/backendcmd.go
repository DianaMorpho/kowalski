// Package backendcmd runs the user-configured command that reports and switches Kowalski's LLM backend profiles
// without a shell, so kow itself stays decoupled from host-specific process managers and CLI wrappers.
package backendcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	// DefaultStatusTimeout is how long a backend status query may take.
	DefaultStatusTimeout = 10 * time.Second
	// DefaultSwitchTimeout is how long a backend switch call may take before returning its result.
	DefaultSwitchTimeout = 20 * time.Second
	waitDelay            = time.Second
)

var errNoCommand = errors.New("the command line names no program")

// Runner invokes backend_switch_cmd without a shell. It writes {"action":"status"} or
// {"action":"switch","profile":"<id>"} to stdin and reads JSON from stdout.
type Runner struct {
	Args          []string
	StatusTimeout time.Duration
	SwitchTimeout time.Duration
}

func New(line string) *Runner {
	return &Runner{
		Args:          strings.Fields(line),
		StatusTimeout: DefaultStatusTimeout,
		SwitchTimeout: DefaultSwitchTimeout,
	}
}

type requestPayload struct {
	Action  string `json:"action"`
	Profile string `json:"profile,omitempty"`
}

type statusAnswer struct {
	Active   string           `json:"active"`
	Daemon   string           `json:"daemon"`
	Deputy   string           `json:"deputy"`
	Note     string           `json:"note"`
	Profiles []*profileAnswer `json:"profiles"`
}

type profileAnswer struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type switchAnswer struct {
	OK         bool   `json:"ok"`
	Active     string `json:"active"`
	Restarting bool   `json:"restarting"`
	Message    string `json:"message"`
}

func (r *Runner) Status(ctx context.Context) (*model.BackendStatus, error) {
	output, err := run(ctx, "backend switch command", r.Args, r.StatusTimeout, requestPayload{Action: "status"})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrBackendSwitchFailed, err)
	}
	var answer statusAnswer
	if err := json.Unmarshal(output, &answer); err != nil {
		return nil, fmt.Errorf("%w: %s printed unreadable status: %w", model.ErrBackendSwitchFailed, r.Args[0], err)
	}
	profiles := make([]*model.BackendProfile, 0, len(answer.Profiles))
	for _, p := range answer.Profiles {
		if p == nil || strings.TrimSpace(p.ID) == "" {
			continue
		}
		profiles = append(profiles, &model.BackendProfile{
			ID:          strings.TrimSpace(p.ID),
			Label:       strings.TrimSpace(p.Label),
			Description: strings.TrimSpace(p.Description),
		})
	}
	return &model.BackendStatus{
		Active:   strings.TrimSpace(answer.Active),
		Daemon:   strings.TrimSpace(answer.Daemon),
		Deputy:   strings.TrimSpace(answer.Deputy),
		Note:     strings.TrimSpace(answer.Note),
		Profiles: profiles,
	}, nil
}

func (r *Runner) Switch(ctx context.Context, profile string) (*model.BackendSwitchResult, error) {
	output, err := run(ctx, "backend switch command", r.Args, r.SwitchTimeout, requestPayload{
		Action:  "switch",
		Profile: profile,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrBackendSwitchFailed, err)
	}
	var answer switchAnswer
	if err := json.Unmarshal(output, &answer); err != nil {
		return nil, fmt.Errorf("%w: %s printed unreadable switch result: %w", model.ErrBackendSwitchFailed, r.Args[0], err)
	}
	return &model.BackendSwitchResult{
		OK:         answer.OK,
		Active:     strings.TrimSpace(answer.Active),
		Restarting: answer.Restarting,
		Message:    strings.TrimSpace(answer.Message),
	}, nil
}

func run(ctx context.Context, name string, args []string, timeout time.Duration, request any) ([]byte, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%s: %w", name, errNoCommand)
	}
	input, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = bytes.NewReader(input), &stdout, &stderr, waitDelay
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s %s did not finish within %s", name, args[0], timeout)
		}
		return nil, fmt.Errorf("%s %s: %w: %s", name, args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}
