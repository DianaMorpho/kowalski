package botmux

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const fakeBotmuxScript = `#!/bin/sh
if env | grep -q '^BOTMUX_'; then
  echo "session $BOTMUX_SESSION_ID is closed" >&2
  exit 1
fi
case "$1" in
  observe) echo '{"daemons":[{"larkAppId":"cli_a","probe":{"status":"ok"},"sessions":[{"identity":{"sessionId":"s1"}}]}]}' ;;
  post) cat >/dev/null; echo '{"ok":true}' ;;
esac
`

func useFakeBotmux(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "botmux"), []byte(fakeBotmuxScript), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BOTMUX_SESSION_ID", "closed-session")
	t.Setenv("BOTMUX_LARK_APP_ID", "cli_a")
}

// TestBotmuxCommandsOutsideSession covers:
// - when kow was started inside a botmux session, lists sessions without that session's BOTMUX_ variables
// - when kow was started inside a botmux session, posts private messages without that session's BOTMUX_ variables
func TestBotmuxCommandsOutsideSession(t *testing.T) {
	t.Run("when kow was started inside a botmux session, lists sessions without that session's BOTMUX_ variables", func(t *testing.T) {
		useFakeBotmux(t)
		lister, err := botmux.NewSessionLister()
		require.NoError(t, err)

		sessions, _, err := lister.List(context.Background())

		require.NoError(t, err)
		require.Len(t, sessions, 1)
		assert.Equal(t, "s1", sessions[0].ID)
	})
	t.Run("when kow was started inside a botmux session, posts private messages without that session's BOTMUX_ variables", func(t *testing.T) {
		useFakeBotmux(t)
		notice := &model.UrgentNotice{Headline: "hi", RequestID: "kow-1"}

		err := botmux.NewPrivateMessageSender("cli_a", "ou_user").Notify(context.Background(), notice)

		assert.NoError(t, err)
	})
}
