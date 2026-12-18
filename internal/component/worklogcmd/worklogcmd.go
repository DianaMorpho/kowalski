// Package worklogcmd runs the commands the user configures to measure effort outside Kowalski and to record the
// worklog outside Kowalski, such as in an issue tracker, so kow itself knows no tracker.
package worklogcmd

import (
	"bytes"
	"cmp"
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
	// DefaultSourceTimeout is how long one call of the worklog source command may take.
	DefaultSourceTimeout = 15 * time.Second
	// DefaultSyncTimeout is how long one call of the worklog sync command may take.
	DefaultSyncTimeout = 30 * time.Second
	// waitDelay is how long kow waits for the output of a command it stopped, such as one whose child holds stdout.
	waitDelay = time.Second
)

var errNoCommand = errors.New("the command line names no program")

// Source runs the worklog source command without a shell: the first field of the line is the program, found on PATH
// unless it is a path, and the others are its arguments. It writes {"from":"YYYY-MM-DD","to":"YYYY-MM-DD"} to the
// command's stdin and reads {"entries":[{"date","sessionId","userDurationMs","agentDurationMs","interactions",
// "workName"}]} from its stdout.
type Source struct {
	Args    []string
	Timeout time.Duration
}

func NewSource(line string) *Source {
	return &Source{Args: strings.Fields(line), Timeout: DefaultSourceTimeout}
}

type sourceRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type sourceAnswer struct {
	Entries []*sourceEntry `json:"entries"`
}

type sourceEntry struct {
	Date            string `json:"date"`
	SessionID       string `json:"sessionId"`
	UserDurationMs  int64  `json:"userDurationMs"`
	AgentDurationMs int64  `json:"agentDurationMs"`
	Interactions    int    `json:"interactions"`
	WorkName        string `json:"workName"`
}

// Read returns what the command measured on the local days from firstDay to lastDay, both included. Output kow can not
// read, or an entry without a session, with a day other than YYYY-MM-DD or with a negative number, fails the whole
// read, so a broken command never shows as half its measures.
func (s *Source) Read(ctx context.Context, firstDay, lastDay string) ([]*model.ExternalEffort, error) {
	output, err := run(ctx, "worklog source command", s.Args, s.Timeout, sourceRequest{From: firstDay, To: lastDay})
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(output)) == 0 {
		return nil, nil
	}
	var answer sourceAnswer
	if err := json.Unmarshal(output, &answer); err != nil {
		return nil, fmt.Errorf("worklog source command %s printed no entries kow can read: %w", s.Args[0], err)
	}
	efforts := make([]*model.ExternalEffort, 0, len(answer.Entries))
	for i, entry := range answer.Entries {
		effort, err := entry.effort()
		if err != nil {
			return nil, fmt.Errorf("worklog source command %s, entry %d: %w", s.Args[0], i+1, err)
		}
		efforts = append(efforts, effort)
	}
	return efforts, nil
}

func (e *sourceEntry) effort() (*model.ExternalEffort, error) {
	sessionID := strings.TrimSpace(e.SessionID)
	if sessionID == "" {
		return nil, errors.New("no sessionId")
	}
	if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
		return nil, fmt.Errorf("date %q is not YYYY-MM-DD", e.Date)
	}
	if e.UserDurationMs < 0 || e.AgentDurationMs < 0 || e.Interactions < 0 {
		return nil, errors.New("a negative duration or interaction count")
	}
	return &model.ExternalEffort{
		Day:       e.Date,
		SessionID: sessionID,
		EffortTotals: model.EffortTotals{
			User:         time.Duration(e.UserDurationMs) * time.Millisecond,
			Agent:        time.Duration(e.AgentDurationMs) * time.Millisecond,
			Interactions: e.Interactions,
		},
		WorkName: strings.TrimSpace(e.WorkName),
	}, nil
}

// Sync runs the worklog sync command without a shell, as Source does. It writes {"mode":"preview"|"apply",
// "worklog":<worklog>} to the command's stdin and reads {"ok","mode","summary","items":[{"direction","externalRef",
// "action","detail","status","error"}]} from its stdout.
type Sync struct {
	Args    []string
	Timeout time.Duration
}

func NewSync(line string) *Sync {
	return &Sync{Args: strings.Fields(line), Timeout: DefaultSyncTimeout}
}

type syncRequest struct {
	Mode    model.WorklogSyncMode `json:"mode"`
	Worklog json.RawMessage       `json:"worklog"`
}

type syncAnswer struct {
	OK      bool        `json:"ok"`
	Mode    string      `json:"mode"`
	Summary string      `json:"summary"`
	Items   []*syncItem `json:"items"`
}

type syncItem struct {
	Direction   string `json:"direction"`
	ExternalRef string `json:"externalRef"`
	Action      string `json:"action"`
	Detail      string `json:"detail"`
	Status      string `json:"status"`
	Error       string `json:"error"`
}

// Sync hands the worklog to the command; in preview mode the command only says what it would change.
func (s *Sync) Sync(ctx context.Context, mode model.WorklogSyncMode, worklog json.RawMessage) (*model.WorklogSyncResult, error) {
	output, err := run(ctx, "worklog sync command", s.Args, s.Timeout, syncRequest{Mode: mode, Worklog: worklog})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrWorklogSyncFailed, err)
	}
	var answer syncAnswer
	if err := json.Unmarshal(output, &answer); err != nil {
		return nil, fmt.Errorf("%w: %s printed no result kow can read: %w", model.ErrWorklogSyncFailed, s.Args[0], err)
	}
	result := &model.WorklogSyncResult{
		OK:      answer.OK,
		Mode:    model.WorklogSyncMode(cmp.Or(answer.Mode, string(mode))),
		Summary: answer.Summary,
		Items:   make([]*model.WorklogSyncItem, 0, len(answer.Items)),
	}
	for _, item := range answer.Items {
		result.Items = append(result.Items, &model.WorklogSyncItem{
			Direction:   item.Direction,
			ExternalRef: item.ExternalRef,
			Action:      item.Action,
			Detail:      item.Detail,
			Status:      item.Status,
			Error:       item.Error,
		})
	}
	return result, nil
}

// run writes the request to the command's stdin as JSON and returns its stdout, failing when the command fails or
// outlives the timeout.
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
