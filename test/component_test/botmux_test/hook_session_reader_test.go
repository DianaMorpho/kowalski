package botmux

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestHookSessionReaderRead covers:
// - when botmux started the session in a thread, returns the botmux session id, the thread's root message and the bot
// - when botmux did not start the session, returns no botmux session id
func TestHookSessionReaderRead(t *testing.T) {
	t.Run("when botmux started the session in a thread, returns the botmux session id, the thread's root message and the bot", func(t *testing.T) {
		t.Setenv("BOTMUX_SESSION_ID", "session-1")
		t.Setenv("BOTMUX_ROOT_MESSAGE_ID", "om_root")
		t.Setenv("BOTMUX_LARK_APP_ID", "cli_worker")

		assert.Equal(t, model.HookSession{BotmuxSessionID: "session-1", RootMessageID: "om_root", BotAppID: "cli_worker"}, botmux.HookSessionReader{}.Read())
	})
	t.Run("when botmux did not start the session, returns no botmux session id", func(t *testing.T) {
		t.Setenv("BOTMUX_SESSION_ID", "")
		t.Setenv("BOTMUX_ROOT_MESSAGE_ID", "")
		t.Setenv("BOTMUX_LARK_APP_ID", "")

		assert.Equal(t, model.HookSession{}, botmux.HookSessionReader{}.Read())
	})
}
