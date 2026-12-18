package facade

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeSendCheckService struct {
	values               []string
	mentionsUser         bool
	asksUserWithoutFinal bool
	command              string
}

func (s *fakeSendCheckService) CheckSend(ctx context.Context, command string) *model.SendNeedsCheck {
	s.command = command
	return &model.SendNeedsCheck{Values: s.values, MentionsUser: s.mentionsUser, AsksUserWithoutFinal: s.asksUserWithoutFinal}
}

func (s *fakeSendCheckService) SendNeedsRule() string {
	return "rule\n"
}

const (
	claudeBashCall      = `{"session_id":"s1","transcript_path":"/t/s1.jsonl","cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"botmux send hi","description":"Send"},"tool_use_id":"toolu_1"}`
	codexBashCall       = `{"session_id":"c1","turn_id":"t1","cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"USER_ACTION=urgent botmux send hi"},"tool_use_id":"exec-1"}`
	antigravityShellRun = `{"conversationId":"c1","cwd":"/w","hookEventName":"PreToolUse","toolCall":{"id":"call_1","name":"run_command","args":{"CommandLine":"USER_ACTION=urgent botmux send hi","WaitMsBeforeAsync":5000}},"stepIdx":3}`
	cursorShellCall     = `{"conversation_id":"c1","generation_id":"g1","model":"auto","tool_name":"Shell","tool_input":{"command":"USER_ACTION=urgent botmux send hi","cwd":""},"tool_use_id":"tool_1","cwd":"","session_id":"c1","hook_event_name":"preToolUse","cursor_version":"2026.12.15","workspace_roots":["/w"]}`
	blockedReason       = "这条 botmux send 没有声明要不要用户处理，所以没有发出去。\nrule\n"
)

// TestSendCheckFacadeCheckToolCall covers:
// - when a Claude Code Bash call has a send without USER_ACTION, blocks it with exit code 2 and the reason and rule on stderr
// - when a Codex Bash call has a send with an unknown USER_ACTION, blocks it like Claude Code and lists the unknown values
// - when an Antigravity run_command has a send with an unknown USER_ACTION, denies it with a JSON decision on stdout and exit code 0
// - when a Cursor Shell call has a send with an unknown USER_ACTION, denies it with permission deny and the reason as the user and agent message on stdout, and exit code 0
// - when Cursor runs Claude Code's PreToolUse hook for its Shell tool, the claude runtime leaves the call to Cursor's own hook
// - when the session of a task mentions the user, blocks it saying only Kowalski mentions the user, with the needs rule when a value is also missing
// - when the session of a task asks the user to act without --response-kind final, blocks it saying to send it as final or as info
// - when every send declares its needs, prints nothing
// - when the tool is not a shell tool, prints nothing and does not check it
// - when the runtime is unknown, returns ErrUnknownRuntime
// - when the input is not JSON, returns an error
func TestSendCheckFacadeCheckToolCall(t *testing.T) {
	t.Run("when a Claude Code Bash call has a send without USER_ACTION, blocks it with exit code 2 and the reason and rule on stderr", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{"info", ""}}
		f := &facade.SendCheckFacade{SendCheckService: service}

		output, err := f.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(claudeBashCall))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{Stderr: blockedReason, ExitCode: 2}, output)
		assert.Equal(t, "botmux send hi", service.command)
	})
	t.Run("when a Codex Bash call has a send with an unknown USER_ACTION, blocks it like Claude Code and lists the unknown values", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{"urgent", "later", ""}}
		f := &facade.SendCheckFacade{SendCheckService: service}

		output, err := f.CheckToolCall(context.Background(), facade.RuntimeCodex, []byte(codexBashCall))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{Stderr: blockedReason + "不认识的值：urgent、later\n", ExitCode: 2}, output)
		assert.Equal(t, "USER_ACTION=urgent botmux send hi", service.command)
	})
	t.Run("when the session of a task mentions the user, blocks it saying only Kowalski mentions the user, with the needs rule when a value is also missing", func(t *testing.T) {
		mention := &facade.SendCheckFacade{SendCheckService: &fakeSendCheckService{values: []string{"info"}, mentionsUser: true}}
		both := &facade.SendCheckFacade{SendCheckService: &fakeSendCheckService{values: []string{""}, mentionsUser: true}}

		mentionOutput, err := mention.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(claudeBashCall))
		require.NoError(t, err)
		bothOutput, err := both.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(claudeBashCall))
		require.NoError(t, err)

		assert.Equal(t, 2, mentionOutput.ExitCode)
		assert.Contains(t, mentionOutput.Stderr, "只有 Kowalski 有 @用户的权利")
		assert.Contains(t, mentionOutput.Stderr, "--no-mention")
		assert.NotContains(t, mentionOutput.Stderr, "rule")
		assert.Contains(t, bothOutput.Stderr, "只有 Kowalski 有 @用户的权利")
		assert.Contains(t, bothOutput.Stderr, blockedReason)
	})
	t.Run("when the session of a task asks the user to act without --response-kind final, blocks it saying to send it as final or as info", func(t *testing.T) {
		f := &facade.SendCheckFacade{SendCheckService: &fakeSendCheckService{values: []string{"decide"}, asksUserWithoutFinal: true}}

		output, err := f.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(claudeBashCall))

		require.NoError(t, err)
		assert.Equal(t, 2, output.ExitCode)
		assert.Contains(t, output.Stderr, "--response-kind final 重发")
		assert.Contains(t, output.Stderr, "USER_ACTION=info")
		assert.NotContains(t, output.Stderr, "只有 Kowalski 有 @用户的权利")
		assert.NotContains(t, output.Stderr, "rule")
	})
	t.Run("when an Antigravity run_command has a send with an unknown USER_ACTION, denies it with a JSON decision on stdout and exit code 0", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{"urgent"}}
		f := &facade.SendCheckFacade{SendCheckService: service}

		output, err := f.CheckToolCall(context.Background(), facade.RuntimeAntigravity, []byte(antigravityShellRun))

		require.NoError(t, err)
		assert.JSONEq(t, `{"decision":"deny","reason":"这条 botmux send 没有声明要不要用户处理，所以没有发出去。\nrule\n不认识的值：urgent\n"}`, output.Stdout)
		assert.Empty(t, output.Stderr)
		assert.Zero(t, output.ExitCode)
		assert.Equal(t, "USER_ACTION=urgent botmux send hi", service.command)
	})
	t.Run("when a Cursor Shell call has a send with an unknown USER_ACTION, denies it with permission deny and the reason as the user and agent message on stdout, and exit code 0", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{"urgent"}}
		f := &facade.SendCheckFacade{SendCheckService: service}

		output, err := f.CheckToolCall(context.Background(), facade.RuntimeCursor, []byte(cursorShellCall))

		require.NoError(t, err)
		reason := "这条 botmux send 没有声明要不要用户处理，所以没有发出去。\nrule\n不认识的值：urgent\n"
		assert.JSONEq(t, `{"permission":"deny","user_message":"`+jsonText(reason)+`","agent_message":"`+jsonText(reason)+`"}`, output.Stdout)
		assert.Empty(t, output.Stderr)
		assert.Zero(t, output.ExitCode)
		assert.Equal(t, "USER_ACTION=urgent botmux send hi", service.command)
	})
	t.Run("when Cursor runs Claude Code's PreToolUse hook for its Shell tool, the claude runtime leaves the call to Cursor's own hook", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{"urgent"}}
		f := &facade.SendCheckFacade{SendCheckService: service}

		output, err := f.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(cursorShellCall))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{}, output)
		assert.Empty(t, service.command)
	})
	t.Run("when every send declares its needs, prints nothing", func(t *testing.T) {
		f := &facade.SendCheckFacade{SendCheckService: &fakeSendCheckService{values: []string{"review"}}}

		claude, err := f.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(claudeBashCall))
		require.NoError(t, err)
		antigravity, err := f.CheckToolCall(context.Background(), facade.RuntimeAntigravity, []byte(antigravityShellRun))
		require.NoError(t, err)
		cursor, err := f.CheckToolCall(context.Background(), facade.RuntimeCursor, []byte(cursorShellCall))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{}, claude)
		assert.Equal(t, &facade.HookOutput{}, antigravity)
		assert.Equal(t, &facade.HookOutput{}, cursor)
	})
	t.Run("when the tool is not a shell tool, prints nothing and does not check it", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{""}}
		f := &facade.SendCheckFacade{SendCheckService: service}
		claudeRead := `{"session_id":"s1","cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"/w/a.go"},"tool_use_id":"toolu_2"}`
		antigravityView := `{"conversationId":"c1","cwd":"/w","hookEventName":"PreToolUse","toolCall":{"id":"call_2","name":"view_file","args":{"AbsolutePath":"/w/a.go"}},"stepIdx":4}`
		cursorRead := `{"conversation_id":"c1","tool_name":"Read","tool_input":{"path":"/w/a.go"},"tool_use_id":"tool_2","hook_event_name":"preToolUse"}`

		claude, err := f.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte(claudeRead))
		require.NoError(t, err)
		antigravity, err := f.CheckToolCall(context.Background(), facade.RuntimeAntigravity, []byte(antigravityView))
		require.NoError(t, err)
		cursor, err := f.CheckToolCall(context.Background(), facade.RuntimeCursor, []byte(cursorRead))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{}, claude)
		assert.Equal(t, &facade.HookOutput{}, antigravity)
		assert.Equal(t, &facade.HookOutput{}, cursor)
		assert.Empty(t, service.command)
	})
	t.Run("when the runtime is unknown, returns ErrUnknownRuntime", func(t *testing.T) {
		service := &fakeSendCheckService{values: []string{""}}

		_, err := (&facade.SendCheckFacade{SendCheckService: service}).CheckToolCall(context.Background(), "kiro", []byte(claudeBashCall))

		assert.ErrorIs(t, err, facade.ErrUnknownRuntime)
		assert.Empty(t, service.command)
	})
	t.Run("when the input is not JSON, returns an error", func(t *testing.T) {
		f := &facade.SendCheckFacade{SendCheckService: &fakeSendCheckService{}}

		_, claudeErr := f.CheckToolCall(context.Background(), facade.RuntimeClaude, []byte("nope"))
		_, antigravityErr := f.CheckToolCall(context.Background(), facade.RuntimeAntigravity, []byte("nope"))
		_, cursorErr := f.CheckToolCall(context.Background(), facade.RuntimeCursor, []byte("nope"))

		assert.Error(t, claudeErr)
		assert.Error(t, antigravityErr)
		assert.Error(t, cursorErr)
	})
}

// jsonText escapes text for a JSON string.
func jsonText(text string) string {
	encoded, _ := json.Marshal(text)
	return string(encoded[1 : len(encoded)-1])
}
