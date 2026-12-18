package botmux

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// fakeSession records the args of each botmux session call and the prompt file's text and mode while the call runs.
type fakeSession struct {
	stdout     string
	err        error
	block      bool
	args       []string
	prompt     string
	promptMode os.FileMode
	promptFile string
}

func (f *fakeSession) run(ctx context.Context, args []string) ([]byte, error) {
	f.args = args
	for i, arg := range args {
		if arg == "--prompt-file" && i+1 < len(args) {
			f.promptFile = args[i+1]
			data, _ := os.ReadFile(f.promptFile)
			f.prompt = string(data)
			if info, err := os.Stat(f.promptFile); err == nil {
				f.promptMode = info.Mode().Perm()
			}
		}
	}
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return []byte(f.stdout), f.err
}

func newController(t *testing.T, session *fakeSession) *botmux.SessionController {
	return &botmux.SessionController{Timeout: time.Second, TempDir: t.TempDir(), RunSession: session.run}
}

// TestSessionControllerReply covers:
// - when botmux queues the turn, runs session send with the prompt in a file only the user can read, removes the file and returns the trigger
// - when botmux answers ok: false, returns its error as ErrBotmuxCallFailed
// - when the trigger is not ok, returns its error as ErrBotmuxCallFailed
// - when botmux refuses the turn with the error only in the trigger, returns the trigger's error code and error
// - when botmux exits with an error and prints nothing, returns the exit error as ErrBotmuxCallFailed
// - when botmux prints something that is not JSON, returns ErrBotmuxCallFailed
// - when botmux does not answer in time, returns ErrTimeout as ErrBotmuxCallFailed
func TestSessionControllerReply(t *testing.T) {
	t.Run("when botmux queues the turn, runs session send with the prompt in a file only the user can read, removes the file and returns the trigger", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":true,"trigger":{"ok":true,"triggerId":"trg_2","action":"queued"}}` + "\n"}

		receipt, err := newController(t, session).Reply(context.Background(), "hl_1", "用 B\n多行")

		require.NoError(t, err)
		assert.Equal(t, &model.ReplyReceipt{SessionID: "hl_1", TriggerID: "trg_2"}, receipt)
		assert.Equal(t, []string{"send", "hl_1", "--prompt-file", session.promptFile, "--json"}, session.args)
		assert.Equal(t, "用 B\n多行", session.prompt)
		assert.Equal(t, os.FileMode(0o600), session.promptMode)
		assert.NoFileExists(t, session.promptFile)
	})
	t.Run("when botmux answers ok: false, returns its error as ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":false,"error":"headless session not found: hl_1"}`, err: errors.New("exit status 1")}

		_, err := newController(t, session).Reply(context.Background(), "hl_1", "text")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "headless session not found")
		assert.NoFileExists(t, session.promptFile)
	})
	t.Run("when the trigger is not ok, returns its error as ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":true,"trigger":{"ok":false,"error":"session_busy"}}`}

		_, err := newController(t, session).Reply(context.Background(), "hl_1", "text")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "session_busy")
	})
	t.Run("when botmux refuses the turn with the error only in the trigger, returns the trigger's error code and error", func(t *testing.T) {
		session := &fakeSession{
			stdout: `{"ok":false,"trigger":{"ok":false,"errorCode":"session_not_found","error":"active session not found: s-1"}}`,
			err:    errors.New("exit status 1"),
		}

		_, err := newController(t, session).Reply(context.Background(), "hl_1", "text")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "session_not_found: active session not found: s-1")
	})
	t.Run("when botmux exits with an error and prints nothing, returns the exit error as ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{err: errors.New("exit status 127: botmux: command not found")}

		_, err := newController(t, session).Reply(context.Background(), "hl_1", "text")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "command not found")
	})
	t.Run("when botmux prints something that is not JSON, returns ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{stdout: "Usage: botmux session"}

		_, err := newController(t, session).Reply(context.Background(), "hl_1", "text")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
	})
	t.Run("when botmux does not answer in time, returns ErrTimeout as ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{block: true}
		controller := newController(t, session)
		controller.Timeout = 20 * time.Millisecond

		_, err := controller.Reply(context.Background(), "hl_1", "text")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorIs(t, err, botmux.ErrTimeout)
		assert.NoFileExists(t, session.promptFile)
	})
}

// TestSessionControllerStart covers:
// - when botmux creates the session, runs session start headless with the bot, directory, title and prompt file, waits one second for the turn and returns the botmux session id and when it started
// - when botmux answers without a botmux session id, returns ErrBotmuxCallFailed
// - when botmux refuses the start, returns its error as ErrBotmuxCallFailed
func TestSessionControllerStart(t *testing.T) {
	start := &model.SessionStart{BotAppID: "app-1", WorkingDir: "/work", Title: "延迟排查", Task: "task"}

	t.Run("when botmux creates the session, runs session start headless with the bot, directory, title and prompt file, waits one second for the turn and returns the botmux session id and when it started", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":true,"sessionId":"hl_1","headlessId":"hl_1","botmuxSessionId":"s-1","triggerId":"trg_1","state":"running"}`}

		started, err := newController(t, session).Start(context.Background(), start, "prompt text")

		require.NoError(t, err)
		assert.WithinDuration(t, time.Now(), started.StartedAt, time.Minute)
		started.StartedAt = time.Time{}
		assert.Equal(t, &model.StartedSession{SessionID: "s-1", HeadlessID: "hl_1", TriggerID: "trg_1"}, started)
		assert.Equal(t, []string{
			"start", "--headless", "--bot", "app-1", "--working-dir", "/work", "--name", "延迟排查",
			"--prompt-file", session.promptFile, "--timeout", "1", "--json",
		}, session.args)
		assert.Equal(t, "prompt text", session.prompt)
		assert.NoFileExists(t, session.promptFile)
	})
	t.Run("when botmux answers without a botmux session id, returns ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":true,"headlessId":"hl_1"}`}

		_, err := newController(t, session).Start(context.Background(), start, "prompt")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
	})
	t.Run("when botmux refuses the start, returns its error as ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":false,"error":"working dir does not exist"}`, err: errors.New("exit status 2")}

		_, err := newController(t, session).Start(context.Background(), start, "prompt")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "working dir does not exist")
	})
}

// TestSessionControllerResult covers:
// - when the latest turn completed, runs session result and returns its trigger, answer and finish time
// - when the latest turn still runs, returns it as not completed
// - when botmux does not know the session, returns its error as ErrBotmuxCallFailed
func TestSessionControllerResult(t *testing.T) {
	t.Run("when the latest turn completed, runs session result and returns its trigger, answer and finish time", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":true,"state":"completed","triggerId":"trg_1","output":{"content":"结论"},"finishedAt":"2026-12-03T22:55:38.751Z"}`}

		result, err := newController(t, session).Result(context.Background(), "hl_1")

		require.NoError(t, err)
		assert.Equal(t, []string{"result", "hl_1", "--json"}, session.args)
		assert.Equal(t, &model.HeadlessResult{
			TriggerID: "trg_1", Completed: true, Content: "结论", FinishedAt: time.Date(2026, 12, 3, 22, 55, 38, 751000000, time.UTC),
		}, result)
	})
	t.Run("when the latest turn still runs, returns it as not completed", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":true,"state":"running","triggerId":"trg_2","action":"queued"}`}

		result, err := newController(t, session).Result(context.Background(), "hl_1")

		require.NoError(t, err)
		assert.False(t, result.Completed)
		assert.Equal(t, "trg_2", result.TriggerID)
	})
	t.Run("when botmux does not know the session, returns its error as ErrBotmuxCallFailed", func(t *testing.T) {
		session := &fakeSession{stdout: `{"ok":false,"error":"headless session not found: hl_1"}`, err: errors.New("exit status 1")}

		_, err := newController(t, session).Result(context.Background(), "hl_1")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
	})
}
