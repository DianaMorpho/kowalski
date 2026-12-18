package botmux

import (
	"os"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// The variables botmux sets for the CLI of each session it runs, which the CLI's hooks inherit.
const (
	sessionIDVariable     = "BOTMUX_SESSION_ID"
	rootMessageIDVariable = "BOTMUX_ROOT_MESSAGE_ID"
	larkAppIDVariable     = "BOTMUX_LARK_APP_ID"
)

type HookSessionReader struct{}

func (HookSessionReader) Read() model.HookSession {
	return model.HookSession{
		BotmuxSessionID: os.Getenv(sessionIDVariable),
		RootMessageID:   os.Getenv(rootMessageIDVariable),
		BotAppID:        os.Getenv(larkAppIDVariable),
	}
}
