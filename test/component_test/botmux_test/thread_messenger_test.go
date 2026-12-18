package botmux

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type botmuxCall struct {
	args  []string
	stdin string
}

// fakeBotmux answers each botmux call with the next answer for its subcommand.
type fakeBotmux struct {
	calls      []botmuxCall
	answerMap  map[string][]fakeAnswer
	answerUsed map[string]int
}

type fakeAnswer struct {
	stdout, stderr string
	err            error
}

func newFakeBotmux(answerMap map[string][]fakeAnswer) *fakeBotmux {
	return &fakeBotmux{answerMap: answerMap, answerUsed: map[string]int{}}
}

func (f *fakeBotmux) run(ctx context.Context, args []string, stdin string) ([]byte, []byte, error) {
	f.calls = append(f.calls, botmuxCall{args: args, stdin: stdin})
	answers := f.answerMap[args[0]]
	used := f.answerUsed[args[0]]
	f.answerUsed[args[0]]++
	if used >= len(answers) {
		used = len(answers) - 1
	}
	answer := answers[used]
	return []byte(answer.stdout), []byte(answer.stderr), answer.err
}

func (f *fakeBotmux) callsOf(subcommand string) []botmuxCall {
	var calls []botmuxCall
	for _, call := range f.calls {
		if call.args[0] == subcommand {
			calls = append(calls, call)
		}
	}
	return calls
}

const grantOK = `{"ok":true,"operation":"grant","permissionSource":"chatGrant","talkOnly":true,"grantsTalk":true,"subjects":[]}`

func newMessenger(fake *fakeBotmux) *botmux.ThreadMessenger {
	return &botmux.ThreadMessenger{RunBotmux: fake.run, NewRequestID: func() string { return "kow-req-1" }}
}

func threadPost(root string) *model.ThreadPost {
	return &model.ThreadPost{
		SenderBotAppID: "cli_kowalski",
		ChatID:         "oc_work",
		RootMessageID:  root,
		Worker:         &model.BotProfile{BotAppID: "cli_worker", Name: "Codex <bot>", OpenID: "ou_worker"},
		Text:           " 【Kowalski 托管任务】补单测 ",
	}
}

// TestThreadMessenger covers:
// - when a thread starts, grants the Kowalski bot talk on the worker's side in the chat, then posts as the Kowalski bot without --into and returns the message as the thread's root
// - when the post goes out, the text mentions the worker by the open id in the Kowalski bot's app, with its name escaped, then the text
// - when a message goes to a thread, posts with --into the thread's root and returns the message id
// - when botmux does not know whether the post went out and says to retry, posts again once with the same request id
// - when botmux refuses the post, returns ErrBotmuxCallFailed with botmux's error and does not retry
// - when the grant fails, returns ErrBotmuxCallFailed and posts nothing
// - when the worker's profile skips the grant, posts without granting
// - when the worker has no open id, or the text with the mention is over 8192 bytes, returns why and runs nothing
// - when a message goes to a thread without its root, returns an error and runs nothing
func TestThreadMessenger(t *testing.T) {
	ctx := context.Background()
	t.Run("when a thread starts, grants the Kowalski bot talk on the worker's side in the chat, then posts as the Kowalski bot without --into and returns the message as the thread's root", func(t *testing.T) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"grant": {{stdout: grantOK}}, "post": {{stdout: `{"ok":true,"messageId":"om_root"}`}}})

		started, err := newMessenger(fake).StartThread(ctx, threadPost(""))

		require.NoError(t, err)
		assert.Equal(t, &model.ThreadStart{RootMessageID: "om_root"}, started)
		require.Len(t, fake.calls, 2)
		assert.Equal(t, []string{"grant", "chat", "--bot", "cli_worker", "--chat-id", "oc_work", "--subject-bot", "cli_kowalski"}, fake.calls[0].args)
		assert.Equal(t, []string{"post", "--bot", "cli_kowalski", "--chat-id", "oc_work", "--request-id", "kow-req-1", "--text-file", "-"}, fake.calls[1].args)
	})
	t.Run("when the worker's profile skips the grant, posts without granting", func(t *testing.T) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"post": {{stdout: `{"ok":true,"messageId":"om_msg"}`}}})
		post := threadPost("om_root")
		post.Worker.SkipGrant = true

		messageID, err := newMessenger(fake).SendToThread(ctx, post)

		require.NoError(t, err)
		assert.Equal(t, "om_msg", messageID)
		require.Len(t, fake.calls, 1)
		assert.Equal(t, "post", fake.calls[0].args[0])
	})
	t.Run("when the post goes out, the text mentions the worker by the open id in the Kowalski bot's app, with its name escaped, then the text", func(t *testing.T) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"grant": {{stdout: grantOK}}, "post": {{stdout: `{"ok":true,"messageId":"om_root"}`}}})

		_, err := newMessenger(fake).StartThread(ctx, threadPost(""))

		require.NoError(t, err)
		assert.Equal(t, `<at user_id="ou_worker">Codex &lt;bot&gt;</at> 【Kowalski 托管任务】补单测`, fake.callsOf("post")[0].stdin)
	})
	t.Run("when a message goes to a thread, posts with --into the thread's root and returns the message id", func(t *testing.T) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"grant": {{stdout: grantOK}}, "post": {{stdout: "note\n" + `{"ok":true,"messageId":"om_msg"}`}}})

		messageID, err := newMessenger(fake).SendToThread(ctx, threadPost("om_root"))

		require.NoError(t, err)
		assert.Equal(t, "om_msg", messageID)
		assert.Equal(t, []string{"post", "--bot", "cli_kowalski", "--chat-id", "oc_work", "--into", "om_root", "--request-id", "kow-req-1", "--text-file", "-"}, fake.callsOf("post")[0].args)
	})
	t.Run("when botmux does not know whether the post went out and says to retry, posts again once with the same request id", func(t *testing.T) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"grant": {{stdout: grantOK}}, "post": {
			{stderr: `{"ok":false,"error":"outcome_unknown","requestId":"kow-req-1","retryable":true}`, err: errors.New("exit 1")},
			{stdout: `{"ok":true,"messageId":"om_root"}`},
		}})

		started, err := newMessenger(fake).StartThread(ctx, threadPost(""))

		require.NoError(t, err)
		assert.Equal(t, "om_root", started.RootMessageID)
		posts := fake.callsOf("post")
		require.Len(t, posts, 2)
		assert.Equal(t, posts[0], posts[1])
	})
	t.Run("when botmux refuses the post, returns ErrBotmuxCallFailed with botmux's error and does not retry", func(t *testing.T) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"grant": {{stdout: grantOK}}, "post": {
			{stderr: `{"ok":false,"error":"daemon_offline","retryable":true}`, err: errors.New("exit 1")},
		}})

		_, err := newMessenger(fake).StartThread(ctx, threadPost(""))

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "daemon_offline")
		assert.Len(t, fake.callsOf("post"), 1)
	})
	t.Run("when the grant fails, returns ErrBotmuxCallFailed and posts nothing", func(t *testing.T) {
		for _, answer := range []fakeAnswer{
			{stderr: "Kowalski is not in the chat", err: errors.New("exit 1")},
			{stdout: `{"ok":true,"grantsTalk":false}`},
		} {
			fake := newFakeBotmux(map[string][]fakeAnswer{"grant": {answer}})

			_, err := newMessenger(fake).StartThread(ctx, threadPost(""))

			assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
			assert.Empty(t, fake.callsOf("post"))
		}
	})
	t.Run("when the worker has no open id, or the text with the mention is over 8192 bytes, returns why and runs nothing", func(t *testing.T) {
		fake := newFakeBotmux(nil)
		noOpenID := threadPost("")
		noOpenID.Worker.OpenID = ""
		tooLong := threadPost("")
		tooLong.Text = strings.Repeat("x", 8192)

		_, err := newMessenger(fake).StartThread(ctx, noOpenID)
		assert.ErrorIs(t, err, model.ErrNoOpenID)
		_, err = newMessenger(fake).StartThread(ctx, tooLong)
		assert.ErrorIs(t, err, model.ErrTaskMessageTooLong)
		assert.Empty(t, fake.calls)
	})
	t.Run("when a message goes to a thread without its root, returns an error and runs nothing", func(t *testing.T) {
		fake := newFakeBotmux(nil)

		_, err := newMessenger(fake).SendToThread(ctx, threadPost(""))

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.Empty(t, fake.calls)
	})
}

// TestSessionRecycler covers:
// - when botmux closes the session, runs botmux delete with the full id and returns true
// - when botmux runs no session with the id, returns false and no error
// - when botmux fails otherwise, returns ErrBotmuxCallFailed with its output
// - when the id is not a full session id, returns ErrBadSessionID and runs nothing, since botmux delete closes every session the prefix matches
func TestSessionRecycler(t *testing.T) {
	ctx := context.Background()
	const sessionID = "11111111-2222-3333-4444-555555555555"
	newRecycler := func(answer fakeAnswer) (*botmux.SessionRecycler, *fakeBotmux) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"delete": {answer}})
		return &botmux.SessionRecycler{RunBotmux: fake.run}, fake
	}
	t.Run("when botmux closes the session, runs botmux delete with the full id and returns true", func(t *testing.T) {
		recycler, fake := newRecycler(fakeAnswer{stdout: "✓ 11111111 task\n\n已关闭 1 个会话"})

		closed, err := recycler.CloseSession(ctx, sessionID)

		require.NoError(t, err)
		assert.True(t, closed)
		assert.Equal(t, []string{"delete", sessionID}, fake.calls[0].args)
	})
	t.Run("when botmux runs no session with the id, returns false and no error", func(t *testing.T) {
		recycler, _ := newRecycler(fakeAnswer{stderr: "❌ 未找到匹配 \"" + sessionID + "\" 的活跃会话\n   使用 botmux list 查看所有会话", err: errors.New("exit 1")})

		closed, err := recycler.CloseSession(ctx, sessionID)

		require.NoError(t, err)
		assert.False(t, closed)
	})
	t.Run("when botmux fails otherwise, returns ErrBotmuxCallFailed with its output", func(t *testing.T) {
		recycler, _ := newRecycler(fakeAnswer{stderr: "daemon offline", err: errors.New("exit 1")})

		_, err := recycler.CloseSession(ctx, sessionID)

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "daemon offline")
	})
	t.Run("when the id is not a full session id, returns ErrBadSessionID and runs nothing, since botmux delete closes every session the prefix matches", func(t *testing.T) {
		for _, id := range []string{"11111111", "all", "stopped", ""} {
			recycler, fake := newRecycler(fakeAnswer{})

			_, err := recycler.CloseSession(ctx, id)

			assert.ErrorIs(t, err, model.ErrBadSessionID)
			assert.Empty(t, fake.calls)
		}
	})
}

// TestSessionRecyclerResumeSession covers:
// - when botmux resumes the closed session, runs botmux resume with the full id and returns true
// - when botmux has no closed session with the id, as when it runs the session or no longer has it, returns false and no error
// - when botmux fails otherwise, such as a new session holding the thread, returns ErrBotmuxCallFailed with its output
// - when botmux resume runs past the timeout, stops it and returns ErrTimeout as ErrBotmuxCallFailed
// - when the id is not a full session id, returns ErrBadSessionID and runs nothing, since botmux resume takes any prefix
func TestSessionRecyclerResumeSession(t *testing.T) {
	ctx := context.Background()
	const sessionID = "11111111-2222-3333-4444-555555555555"
	newRecycler := func(answer fakeAnswer) (*botmux.SessionRecycler, *fakeBotmux) {
		fake := newFakeBotmux(map[string][]fakeAnswer{"resume": {answer}})
		return &botmux.SessionRecycler{RunBotmux: fake.run}, fake
	}
	t.Run("when botmux resumes the closed session, runs botmux resume with the full id and returns true", func(t *testing.T) {
		recycler, fake := newRecycler(fakeAnswer{stdout: "✅ 会话已恢复: 111111112222  task\n   下一条消息会以 --resume 拉起 CLI；已在原话题留通知。"})

		resumed, err := recycler.ResumeSession(ctx, sessionID)

		require.NoError(t, err)
		assert.True(t, resumed)
		assert.Equal(t, []string{"resume", sessionID}, fake.calls[0].args)
	})
	t.Run("when botmux has no closed session with the id, as when it runs the session or no longer has it, returns false and no error", func(t *testing.T) {
		for _, stderr := range []string{
			"❌ 未找到匹配 \"" + sessionID + "\" 的已关闭会话",
			"没有已关闭的会话可恢复。",
			"❌ 会话当前不是 closed 状态，无需 resume。",
		} {
			recycler, _ := newRecycler(fakeAnswer{stderr: stderr, err: errors.New("exit 1")})

			resumed, err := recycler.ResumeSession(ctx, sessionID)

			require.NoError(t, err, stderr)
			assert.False(t, resumed, stderr)
		}
	})
	t.Run("when botmux fails otherwise, such as a new session holding the thread, returns ErrBotmuxCallFailed with its output", func(t *testing.T) {
		recycler, _ := newRecycler(fakeAnswer{stderr: "❌ 当前话题已有新的活跃会话 (占用者: 999999999999)，无法 resume 旧会话。", err: errors.New("exit 1")})

		_, err := recycler.ResumeSession(ctx, sessionID)

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "当前话题已有新的活跃会话")
	})
	t.Run("when botmux resume runs past the timeout, stops it and returns ErrTimeout as ErrBotmuxCallFailed", func(t *testing.T) {
		recycler := &botmux.SessionRecycler{
			Timeout: 10 * time.Millisecond,
			RunBotmux: func(ctx context.Context, args []string, stdin string) ([]byte, []byte, error) {
				<-ctx.Done()
				return nil, nil, ctx.Err()
			},
		}

		_, err := recycler.ResumeSession(ctx, sessionID)

		assert.ErrorIs(t, err, botmux.ErrTimeout)
		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
	})
	t.Run("when the id is not a full session id, returns ErrBadSessionID and runs nothing, since botmux resume takes any prefix", func(t *testing.T) {
		for _, id := range []string{"11111111", "--help", ""} {
			recycler, fake := newRecycler(fakeAnswer{})

			_, err := recycler.ResumeSession(ctx, id)

			assert.ErrorIs(t, err, model.ErrBadSessionID)
			assert.Empty(t, fake.calls)
		}
	})
}

// TestOpenIDReaderReadBotOpenIDs covers:
// - when botmux recorded the bots the app has seen, returns their open ids by name
// - when botmux recorded none for the app, returns an empty map
func TestOpenIDReaderReadBotOpenIDs(t *testing.T) {
	t.Run("when botmux recorded the bots the app has seen, returns their open ids by name", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"bot-openids-cli_kowalski.json": `{"Claude":"ou_claude_in_kowalski"}`,
			"bot-openids-cli_claude.json":   `{"Kowalski":"ou_kowalski_in_claude"}`,
		})

		openIDMap, err := reader.ReadBotOpenIDs("cli_kowalski")

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"Claude": "ou_claude_in_kowalski"}, openIDMap)
	})
	t.Run("when botmux recorded none for the app, returns an empty map", func(t *testing.T) {
		openIDMap, err := writeDataFiles(t, nil).ReadBotOpenIDs("cli_kowalski")

		require.NoError(t, err)
		assert.Empty(t, openIDMap)
	})
}

// TestOpenIDReaderReadAppUserOpenID covers:
// - when the app lists the user under the email another app lists the given open id under, returns the app's open id
// - when the app lists the user under a union id linked through identities, returns the app's open id
// - when the given open id is the app's own, returns it
// - when no open id is given and the app has one allowed user, returns that user
// - when no open id is given and the app has several allowed users, or botmux has no cache of the app, returns empty
func TestOpenIDReaderReadAppUserOpenID(t *testing.T) {
	t.Run("when the app lists the user under the email another app lists the given open id under, returns the app's open id", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_urgent.json":   `{"map":{"user@example.com":"ou_user_in_urgent"}}`,
			"allowed-users-cache-cli_kowalski.json": `{"map":{"user@example.com":"ou_user_in_kowalski","other@example.com":"ou_other_in_kowalski"}}`,
		})

		openID, err := reader.ReadAppUserOpenID("cli_kowalski", "ou_user_in_urgent")

		require.NoError(t, err)
		assert.Equal(t, "ou_user_in_kowalski", openID)
	})
	t.Run("when the app lists the user under a union id linked through identities, returns the app's open id", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_urgent.json":   `{"map":{"user@example.com":"ou_user_in_urgent"}}`,
			"identities-cli_kowalski.json":          `[{"openId":"ou_user_in_kowalski","type":"user","email":"user@example.com"}]`,
			"allowed-users-cache-cli_kowalski.json": `{"map":{"on_union":"ou_user_in_kowalski"}}`,
		})

		openID, err := reader.ReadAppUserOpenID("cli_kowalski", "ou_user_in_urgent")

		require.NoError(t, err)
		assert.Equal(t, "ou_user_in_kowalski", openID)
	})
	t.Run("when the given open id is the app's own, returns it", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{"allowed-users-cache-cli_kowalski.json": `{"map":{"user@example.com":"ou_user_in_kowalski"}}`})

		openID, err := reader.ReadAppUserOpenID("cli_kowalski", "ou_user_in_kowalski")

		require.NoError(t, err)
		assert.Equal(t, "ou_user_in_kowalski", openID)
	})
	t.Run("when no open id is given and the app has one allowed user, returns that user", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{"allowed-users-cache-cli_kowalski.json": `{"map":{"user@example.com":"ou_user_in_kowalski"}}`})

		openID, err := reader.ReadAppUserOpenID("cli_kowalski", "")

		require.NoError(t, err)
		assert.Equal(t, "ou_user_in_kowalski", openID)
	})
	t.Run("when no open id is given and the app has several allowed users, or botmux has no cache of the app, returns empty", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{"allowed-users-cache-cli_kowalski.json": `{"map":{"a@example.com":"ou_a","b@example.com":"ou_b"}}`})

		several, err := reader.ReadAppUserOpenID("cli_kowalski", "")
		require.NoError(t, err)
		none, err := reader.ReadAppUserOpenID("cli_other", "ou_a")
		require.NoError(t, err)

		assert.Empty(t, several)
		assert.Empty(t, none)
	})
}
