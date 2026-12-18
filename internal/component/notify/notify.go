// Package notify tells the user about urgent decisions on the desktop.
package notify

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	notifyTimeout = 10 * time.Second
	noticeTitle   = "Kowalski · 紧急决策"
	noticeSound   = "Glass"
)

// macOSScript shows a notification with its title, subtitle and message passed as arguments, so no text of a notice
// is ever parsed as AppleScript.
var macOSScript = []string{
	"on run argv",
	`display notification (item 3 of argv) with title (item 1 of argv) subtitle (item 2 of argv) sound name "` + noticeSound + `"`,
	"end run",
}

type RunFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// MacOS shows a notification in the macOS Notification Center through osascript.
type MacOS struct {
	Run RunFunc
}

func NewMacOS() *MacOS {
	return &MacOS{Run: runCommand}
}

func (n *MacOS) Notify(ctx context.Context, notice *model.UrgentNotice) error {
	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	args := make([]string, 0, 2*len(macOSScript)+3)
	for _, line := range macOSScript {
		args = append(args, "-e", line)
	}
	args = append(args, noticeTitle, notice.SessionTitle, notice.Headline)
	if output, err := n.Run(ctx, "osascript", args...); err != nil {
		return fmt.Errorf("show macOS notification: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// Log writes the notice as a line to a writer, such as the log of kow run, on a host without desktop notifications.
type Log struct {
	Writer io.Writer
}

func (n *Log) Notify(ctx context.Context, notice *model.UrgentNotice) error {
	lines := strings.FieldsFunc(notice.Text(), func(r rune) bool { return r == '\n' })
	_, err := fmt.Fprintf(n.Writer, "%s: %s\n", noticeTitle, strings.Join(lines, " | "))
	return err
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}
