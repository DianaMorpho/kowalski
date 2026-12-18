// Package messagelink finds the links that open messages in their chat app through a command the user configures, so
// kow itself knows no chat app.
package messagelink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	// DefaultTimeout is how long one call of the command may take.
	DefaultTimeout = 15 * time.Second
	// waitDelay is how long kow waits for the output of a command it stopped, such as one whose child holds stdout.
	waitDelay = time.Second
)

// Command runs the message link command without a shell: the first field of the line is the program, found on PATH
// unless it is a path, and the others are its arguments. It writes {"message_ids": ["<id>", ...]} to the command's
// stdin and reads the links from its stdout, as {"links": {"<id>": "<link>"}} or as the plain {"<id>": "<link>"}.
type Command struct {
	Args    []string
	Timeout time.Duration
}

type request struct {
	MessageIDs []string `json:"message_ids"`
}

func NewCommand(line string) *Command {
	return &Command{Args: strings.Fields(line), Timeout: DefaultTimeout}
}

// ResolveLinks returns the links the command found by message id; a message it found no link for is missing. It runs
// nothing for a command without fields or for no ids.
func (c *Command) ResolveLinks(ctx context.Context, messageIDs []string) (map[string]string, error) {
	if len(c.Args) == 0 || len(messageIDs) == 0 {
		return map[string]string{}, nil
	}
	input, err := json.Marshal(request{MessageIDs: messageIDs})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = bytes.NewReader(input), &stdout, &stderr, waitDelay
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("message link command %s did not finish within %s", c.Args[0], c.Timeout)
		}
		return nil, fmt.Errorf("message link command %s: %w: %s", c.Args[0], err, strings.TrimSpace(stderr.String()))
	}
	links, err := parseLinks(stdout.Bytes())
	if err != nil {
		return nil, fmt.Errorf("message link command %s printed no links: %w", c.Args[0], err)
	}
	return links, nil
}

// parseLinks reads {"links": {...}}, else the plain map; blank output finds no link.
func parseLinks(output []byte) (map[string]string, error) {
	if len(bytes.TrimSpace(output)) == 0 {
		return map[string]string{}, nil
	}
	var wrapped struct {
		Links map[string]string `json:"links"`
	}
	if err := json.Unmarshal(output, &wrapped); err == nil && wrapped.Links != nil {
		return wrapped.Links, nil
	}
	links := map[string]string{}
	if err := json.Unmarshal(output, &links); err != nil {
		return nil, err
	}
	return links, nil
}
