package botmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const postTimeout = time.Minute

var ErrPostFailed = errors.New("botmux post failed")

// PrivateMessageSender sends urgent notices to the user's private chat with a bot botmux runs.
type PrivateMessageSender struct {
	BotAppID   string
	UserOpenID string
	Timeout    time.Duration
	RunPost    func(ctx context.Context, args []string, text string) ([]byte, error)
}

func NewPrivateMessageSender(botAppID, userOpenID string) *PrivateMessageSender {
	return &PrivateMessageSender{BotAppID: botAppID, UserOpenID: userOpenID, Timeout: postTimeout, RunPost: runBotmuxPost}
}

func (s *PrivateMessageSender) Notify(ctx context.Context, notice *model.UrgentNotice) error {
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	args := []string{"--bot", s.BotAppID, "--user-open-id", s.UserOpenID, "--request-id", notice.RequestID, "--text-file", "-"}
	output, err := s.RunPost(ctx, args, notice.Text())
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("send private message to %s as bot %s: %w after %s", s.UserOpenID, s.BotAppID, ErrTimeout, s.Timeout)
	}
	if err != nil {
		return fmt.Errorf("send private message to %s as bot %s: %w: %v: %s", s.UserOpenID, s.BotAppID, ErrPostFailed, err, bytes.TrimSpace(output))
	}
	return nil
}

func runBotmuxPost(ctx context.Context, args []string, text string) ([]byte, error) {
	cmd := newCommand(ctx, append([]string{"post"}, args...)...)
	cmd.Stdin = strings.NewReader(text)
	return cmd.CombinedOutput()
}

// UserMessenger sends the user private messages as any bot botmux runs.
type UserMessenger struct {
	Timeout time.Duration
	RunPost func(ctx context.Context, args []string, text string) ([]byte, error)
}

func NewUserMessenger() *UserMessenger {
	return &UserMessenger{Timeout: postTimeout, RunPost: runBotmuxPost}
}

// SendToUser sends the notice to the user's private chat with the bot; botmux posts a request id it saw within 50
// minutes once.
func (m *UserMessenger) SendToUser(ctx context.Context, botAppID, userOpenID string, notice *model.UrgentNotice) error {
	sender := &PrivateMessageSender{BotAppID: botAppID, UserOpenID: userOpenID, Timeout: m.Timeout, RunPost: m.RunPost}
	return sender.Notify(ctx, notice)
}
