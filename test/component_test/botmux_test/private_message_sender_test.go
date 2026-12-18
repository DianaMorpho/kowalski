package botmux

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakePost struct {
	output string
	err    error
	args   []string
	text   string
}

func (f *fakePost) run(ctx context.Context, args []string, text string) ([]byte, error) {
	f.args, f.text = args, text
	return []byte(f.output), f.err
}

// TestPrivateMessageSenderNotify covers:
// - when called, posts the text of the notice from stdin as the bot to the user's private chat
// - when botmux post fails, returns ErrPostFailed with what botmux printed
// - when botmux post runs past the timeout, stops it and returns ErrTimeout
// - when made by NewPrivateMessageSender, gives botmux post a deadline
func TestPrivateMessageSenderNotify(t *testing.T) {
	ctx := context.Background()
	notice := &model.UrgentNotice{Headline: "Pick a store", SessionTitle: "proj", RequestID: "kow-urgent-1"}

	t.Run("when called, posts the text of the notice from stdin as the bot to the user's private chat", func(t *testing.T) {
		f := &fakePost{output: `{"ok":true,"messageId":"om_msg1"}`}

		err := (&botmux.PrivateMessageSender{BotAppID: "cli_bot1", UserOpenID: "ou_user1", RunPost: f.run}).Notify(ctx, notice)

		require.NoError(t, err)
		assert.Equal(t, []string{"--bot", "cli_bot1", "--user-open-id", "ou_user1", "--request-id", "kow-urgent-1", "--text-file", "-"}, f.args)
		assert.Equal(t, "Pick a store\n会话：proj", f.text)
	})
	t.Run("when botmux post fails, returns ErrPostFailed with what botmux printed", func(t *testing.T) {
		f := &fakePost{output: `{"ok":false,"error":"daemon_offline","retryable":true}` + "\n", err: errors.New("exit status 1")}

		err := (&botmux.PrivateMessageSender{BotAppID: "cli_bot1", UserOpenID: "ou_user1", RunPost: f.run}).Notify(ctx, notice)

		assert.ErrorIs(t, err, botmux.ErrPostFailed)
		assert.ErrorContains(t, err, "daemon_offline")
	})
	t.Run("when botmux post runs past the timeout, stops it and returns ErrTimeout", func(t *testing.T) {
		sender := &botmux.PrivateMessageSender{BotAppID: "cli_bot1", UserOpenID: "ou_user1", Timeout: 10 * time.Millisecond, RunPost: func(ctx context.Context, args []string, text string) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}

		err := sender.Notify(ctx, notice)

		assert.ErrorIs(t, err, botmux.ErrTimeout)
	})
	t.Run("when made by NewPrivateMessageSender, gives botmux post a deadline", func(t *testing.T) {
		sender := botmux.NewPrivateMessageSender("cli_bot1", "ou_user1")
		hasDeadline := false
		sender.RunPost = func(ctx context.Context, args []string, text string) ([]byte, error) {
			_, hasDeadline = ctx.Deadline()
			return nil, nil
		}

		require.NoError(t, sender.Notify(ctx, notice))

		assert.True(t, hasDeadline)
	})
}
