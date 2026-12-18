package botmux

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	// postMaxBytes is the most botmux post sends in one message.
	postMaxBytes        = 8192
	threadCommandTimout = time.Minute
	errorOutcomeUnknown = "outcome_unknown"
	requestIDPrefix     = "kow-"
	requestIDBytes      = 12
)

// ThreadMessenger posts in the work chat as the Kowalski bot and mentions the worker bot, which wakes the bot's session
// in the thread.
//
// botmux dispatch, which opens a thread with a bot in it, runs only inside a session's turn, and kow run is no session,
// so the messenger does what dispatch does with the commands botmux gives the host shell: it grants the Kowalski bot
// talk in the chat on the worker's side with botmux grant chat, since a bot's daemon takes a message from another bot
// only when it allows that bot, then posts with botmux post. The grant stays, and granting again changes nothing.
type ThreadMessenger struct {
	Timeout time.Duration
	// RunBotmux runs botmux with the args and the input on stdin, and returns what it printed, also when it fails.
	RunBotmux func(ctx context.Context, args []string, stdin string) (stdout, stderr []byte, err error)
	// NewRequestID names a post, so a retry of a post whose outcome botmux did not know is not posted twice.
	NewRequestID func() string
}

func NewThreadMessenger() *ThreadMessenger {
	return &ThreadMessenger{Timeout: threadCommandTimout, RunBotmux: runBotmux, NewRequestID: newRequestID}
}

type postAnswer struct {
	OK        bool   `json:"ok"`
	MessageID string `json:"messageId"`
	Error     string `json:"error"`
	Detail    string `json:"detail"`
	Retryable bool   `json:"retryable"`
}

type grantAnswer struct {
	OK         bool `json:"ok"`
	GrantsTalk bool `json:"grantsTalk"`
}

// StartThread posts the first message of a new thread and returns the thread with its root message.
func (m *ThreadMessenger) StartThread(ctx context.Context, post *model.ThreadPost) (*model.ThreadStart, error) {
	messageID, err := m.deliver(ctx, post, "")
	if err != nil {
		return nil, fmt.Errorf("open a thread for bot %s in chat %s: %w", post.Worker.DisplayName(), post.ChatID, err)
	}
	return &model.ThreadStart{RootMessageID: messageID}, nil
}

// SendToThread posts a message in the thread and returns its id.
func (m *ThreadMessenger) SendToThread(ctx context.Context, post *model.ThreadPost) (string, error) {
	if post.RootMessageID == "" {
		return "", fmt.Errorf("%w: post to a thread without its root message", model.ErrBotmuxCallFailed)
	}
	messageID, err := m.deliver(ctx, post, post.RootMessageID)
	if err != nil {
		return "", fmt.Errorf("post to bot %s in thread %s: %w", post.Worker.DisplayName(), post.RootMessageID, err)
	}
	return messageID, nil
}

func (m *ThreadMessenger) deliver(ctx context.Context, post *model.ThreadPost, rootMessageID string) (string, error) {
	text, err := mentionText(post)
	if err != nil {
		return "", err
	}
	if err := m.grantTalk(ctx, post); err != nil {
		return "", err
	}
	args := []string{"post", "--bot", post.SenderBotAppID, "--chat-id", post.ChatID}
	if rootMessageID != "" {
		args = append(args, "--into", rootMessageID)
	}
	args = append(args, "--request-id", m.NewRequestID(), "--text-file", "-")
	answer, err := m.post(ctx, args, text)
	if err == nil || !answer.Retryable || answer.Error != errorOutcomeUnknown {
		return answer.MessageID, err
	}
	// botmux takes a retry with the same request id, destination and text within 50 minutes without posting twice.
	answer, err = m.post(ctx, args, text)
	return answer.MessageID, err
}

// mentionText puts the mention of the worker in front of the text; the open id must be the one the sender's app gives
// the worker.
func mentionText(post *model.ThreadPost) (string, error) {
	switch {
	case post.SenderBotAppID == "":
		return "", model.ErrNoKowalskiBot
	case post.ChatID == "":
		return "", model.ErrNoWorkChat
	case post.Worker == nil || post.Worker.BotAppID == "":
		return "", model.ErrNoBot
	case post.Worker.OpenID == "":
		return "", fmt.Errorf("%w: %s", model.ErrNoOpenID, post.Worker.DisplayName())
	}
	text := fmt.Sprintf(`<at user_id="%s">%s</at> %s`, post.Worker.OpenID, html.EscapeString(post.Worker.DisplayName()), strings.TrimSpace(post.Text))
	if len(text) > postMaxBytes {
		return "", fmt.Errorf("%w: %d bytes, botmux post takes at most %d", model.ErrTaskMessageTooLong, len(text), postMaxBytes)
	}
	return text, nil
}

// grantTalk lets the Kowalski bot talk to the worker bot in the chat, on the worker's side; the worker's daemon looks
// up the Kowalski bot among the chat's bots, so both must be in the chat. A worker whose daemon runs on another host
// skips it, since only that host's botmux can grant it.
func (m *ThreadMessenger) grantTalk(ctx context.Context, post *model.ThreadPost) error {
	if post.Worker.SkipGrant {
		return nil
	}
	args := []string{"grant", "chat", "--bot", post.Worker.BotAppID, "--chat-id", post.ChatID, "--subject-bot", post.SenderBotAppID}
	stdout, stderr, err := m.run(ctx, args, "")
	if err != nil {
		return fmt.Errorf("%w: let the Kowalski bot talk to %s in chat %s: %w%s", model.ErrBotmuxCallFailed, post.Worker.DisplayName(), post.ChatID, err, tail(stderr))
	}
	var answer grantAnswer
	if json.Unmarshal(lastJSONLine(stdout), &answer) != nil || !answer.OK || !answer.GrantsTalk {
		return fmt.Errorf("%w: botmux did not let the Kowalski bot talk to %s in chat %s: %s", model.ErrBotmuxCallFailed, post.Worker.DisplayName(), post.ChatID, strings.TrimSpace(string(stdout)))
	}
	return nil
}

// post runs botmux post, which prints its receipt on stdout and its error as JSON on stderr.
func (m *ThreadMessenger) post(ctx context.Context, args []string, text string) (*postAnswer, error) {
	stdout, stderr, err := m.run(ctx, args, text)
	answer := &postAnswer{}
	if err == nil {
		if json.Unmarshal(lastJSONLine(stdout), answer) != nil || !answer.OK || answer.MessageID == "" {
			return &postAnswer{}, fmt.Errorf("%w: botmux post answered %s", model.ErrBotmuxCallFailed, strings.TrimSpace(string(stdout)))
		}
		return answer, nil
	}
	if json.Unmarshal(lastJSONLine(stderr), answer) == nil && answer.Error != "" {
		return answer, fmt.Errorf("%w: botmux post: %s%s", model.ErrBotmuxCallFailed, answer.Error, prefixed(answer.Detail))
	}
	return &postAnswer{}, fmt.Errorf("%w: botmux post: %w%s", model.ErrBotmuxCallFailed, err, tail(stderr))
}

func (m *ThreadMessenger) run(ctx context.Context, args []string, stdin string) ([]byte, []byte, error) {
	if m.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.Timeout)
		defer cancel()
	}
	stdout, stderr, err := m.RunBotmux(ctx, args, stdin)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return stdout, stderr, fmt.Errorf("%w after %s", ErrTimeout, m.Timeout)
	}
	return stdout, stderr, err
}

// SessionRecycler closes botmux sessions with botmux delete and resumes closed ones with botmux resume.
type SessionRecycler struct {
	Timeout   time.Duration
	RunBotmux func(ctx context.Context, args []string, stdin string) (stdout, stderr []byte, err error)
}

func NewSessionRecycler() *SessionRecycler {
	return &SessionRecycler{Timeout: threadCommandTimout, RunBotmux: runBotmux}
}

// notRunningMark is how botmux delete says it runs no session with the id; it prints it in Chinese whatever language
// botmux is set to.
const notRunningMark = "未找到匹配"

// notClosedMarks are how botmux resume says it has no closed session with the id, which botmux runs or no longer has:
// no closed session matches the id, botmux has no closed session at all, or the session is no longer closed.
var notClosedMarks = []string{"未找到匹配", "没有已关闭的会话", "不是 closed 状态"}

// CloseSession closes the session and returns false when botmux runs no session with the id, which counts as closed.
// botmux delete closes every session whose id starts with what it gets, and every session for all or stopped, so
// CloseSession takes only a full session id.
func (r *SessionRecycler) CloseSession(ctx context.Context, sessionID string) (bool, error) {
	if !model.IsFullSessionID(sessionID) {
		return false, fmt.Errorf("%w: %q", model.ErrBadSessionID, sessionID)
	}
	stderr, err := r.run(ctx, "delete", sessionID)
	switch {
	case errors.Is(err, ErrTimeout):
		return false, fmt.Errorf("%w: close session %s: %w", model.ErrBotmuxCallFailed, sessionID, err)
	case err == nil:
		return true, nil
	case bytes.Contains(stderr, []byte(notRunningMark)):
		return false, nil
	}
	return false, fmt.Errorf("%w: close session %s: %w%s", model.ErrBotmuxCallFailed, sessionID, err, tail(stderr))
}

// ResumeSession resumes the closed session, which botmux runs again with --resume on the next message in its thread,
// and returns false when botmux has no closed session with the id: it runs the session, or no longer has it. botmux
// resume takes any prefix of an id, so ResumeSession takes only a full session id.
func (r *SessionRecycler) ResumeSession(ctx context.Context, sessionID string) (bool, error) {
	if !model.IsFullSessionID(sessionID) {
		return false, fmt.Errorf("%w: %q", model.ErrBadSessionID, sessionID)
	}
	stderr, err := r.run(ctx, "resume", sessionID)
	switch {
	case errors.Is(err, ErrTimeout):
		return false, fmt.Errorf("%w: resume session %s: %w", model.ErrBotmuxCallFailed, sessionID, err)
	case err == nil:
		return true, nil
	case slices.ContainsFunc(notClosedMarks, func(mark string) bool { return bytes.Contains(stderr, []byte(mark)) }):
		return false, nil
	}
	return false, fmt.Errorf("%w: resume session %s: %w%s", model.ErrBotmuxCallFailed, sessionID, err, tail(stderr))
}

// run runs botmux within the timeout and returns what it printed on stderr, where it says why it failed.
func (r *SessionRecycler) run(ctx context.Context, args ...string) ([]byte, error) {
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	_, stderr, err := r.RunBotmux(ctx, args, "")
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return stderr, fmt.Errorf("%w after %s", ErrTimeout, r.Timeout)
	}
	return stderr, err
}

func runBotmux(ctx context.Context, args []string, stdin string) ([]byte, []byte, error) {
	cmd := newCommand(ctx, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		err = fmt.Errorf("botmux %s exited with %d", args[0], exitErr.ExitCode())
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

func newRequestID() string {
	data := make([]byte, requestIDBytes)
	_, _ = rand.Read(data)
	return requestIDPrefix + hex.EncodeToString(data)
}

// lastJSONLine is the last line that looks like a JSON object, since botmux may print notes before its answer.
func lastJSONLine(output []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(output), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if line := bytes.TrimSpace(lines[i]); bytes.HasPrefix(line, []byte("{")) {
			return line
		}
	}
	return bytes.TrimSpace(output)
}

func tail(stderr []byte) string {
	text := bytes.TrimSpace(stderr)
	if len(text) == 0 {
		return ""
	}
	return ": " + string(text[max(0, len(text)-stderrTailBytes):])
}

func prefixed(detail string) string {
	if detail == "" {
		return ""
	}
	return ": " + detail
}
