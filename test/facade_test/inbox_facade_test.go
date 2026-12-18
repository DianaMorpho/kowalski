package facade

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeInboxService struct {
	recorded  []*model.ReceivedMessage
	calls     []*model.ShellCall
	sentCount int
	err       error
}

func (s *fakeInboxService) RecordReceived(ctx context.Context, message *model.ReceivedMessage) error {
	s.recorded = append(s.recorded, message)
	return s.err
}

func (s *fakeInboxService) RecordSent(ctx context.Context, call *model.ShellCall) (int, error) {
	s.calls = append(s.calls, call)
	if s.err != nil {
		return 0, s.err
	}
	return s.sentCount, nil
}

// TestInboxFacadeRecordReceived covers:
// - when botmux reports a reply in a session, records it as a human message of that session
// - when botmux reports a reply from a bot, records it as a bot message
// - when botmux reports the message that opens a topic, records it as opening a session
// - when botmux reports a reply in a topic that has no session, records nothing
// - when botmux reports another event, records nothing
// - when the event has no message id, records nothing
// - when the input is not JSON, returns an error
// - when recording fails, returns the error
func TestInboxFacadeRecordReceived(t *testing.T) {
	ctx := context.Background()
	const reply = `{"event":"thread.reply","emittedAt":"2026-11-30T22:19:00.930Z","chatId":"oc_1","messageId":"om_r1","rootId":"om_root","sessionId":"a1","senderOpenId":"ou_user","senderType":"user","msgType":"text","content":" 后续文档可以直接给这个群开权限 ","contentLength":17,"contentTruncated":false}`

	t.Run("when botmux reports a reply in a session, records it as a human message of that session", func(t *testing.T) {
		service := &fakeInboxService{}

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(reply))

		require.NoError(t, err)
		require.Len(t, service.recorded, 1)
		assert.Equal(t, &model.ReceivedMessage{
			Message: model.Message{
				SessionID:         "a1",
				ID:                "om_r1",
				Sender:            model.SenderHuman,
				At:                time.Date(2026, 11, 30, 22, 19, 0, 930_000_000, time.UTC),
				Text:              "后续文档可以直接给这个群开权限",
				ExternalMessageID: "om_r1",
			},
			SenderOpenID: "ou_user",
			SenderType:   "user",
		}, service.recorded[0])
	})
	t.Run("when botmux reports a reply from a bot, records it as a bot message", func(t *testing.T) {
		service := &fakeInboxService{}
		input := `{"event":"thread.reply","emittedAt":"2026-11-30T22:20:00Z","messageId":"om_b1","sessionId":"a1","senderOpenId":"ou_bot","senderType":"bot","content":"已部署"}`

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(input))

		require.NoError(t, err)
		require.Len(t, service.recorded, 1)
		assert.Equal(t, model.SenderBot, service.recorded[0].Sender)
		assert.Equal(t, "bot", service.recorded[0].SenderType)
		assert.Equal(t, "ou_bot", service.recorded[0].SenderOpenID)
	})
	t.Run("when botmux reports the message that opens a topic, records it as opening a session", func(t *testing.T) {
		service := &fakeInboxService{}
		input := `{"event":"topic.new","emittedAt":"2026-11-30T22:10:16.186Z","messageId":"om_root","senderOpenId":"ou_user","content":"开工"}`

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(input))

		require.NoError(t, err)
		require.Len(t, service.recorded, 1)
		assert.True(t, service.recorded[0].OpensSession)
		assert.Equal(t, "om_root", service.recorded[0].ID)
		assert.Empty(t, service.recorded[0].SessionID)
	})
	t.Run("when botmux reports a reply in a topic that has no session, records nothing", func(t *testing.T) {
		service := &fakeInboxService{}
		input := `{"event":"thread.reply","messageId":"om_r1","content":"hi"}`

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(input))

		require.NoError(t, err)
		assert.Empty(t, service.recorded)
	})
	t.Run("when botmux reports another event, records nothing", func(t *testing.T) {
		service := &fakeInboxService{}
		input := `{"event":"outbound.send","messageId":"om_s1","sessionId":"a1","content":"hi"}`

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(input))

		require.NoError(t, err)
		assert.Empty(t, service.recorded)
	})
	t.Run("when the event has no message id, records nothing", func(t *testing.T) {
		service := &fakeInboxService{}
		input := `{"event":"thread.reply","sessionId":"a1","content":"hi"}`

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(input))

		require.NoError(t, err)
		assert.Empty(t, service.recorded)
	})
	t.Run("when the input is not JSON, returns an error", func(t *testing.T) {
		err := (&facade.InboxFacade{InboxService: &fakeInboxService{}}).RecordReceived(ctx, []byte("not json"))

		assert.Error(t, err)
	})
	t.Run("when recording fails, returns the error", func(t *testing.T) {
		service := &fakeInboxService{err: errors.New("disk full")}

		err := (&facade.InboxFacade{InboxService: service}).RecordReceived(ctx, []byte(reply))

		assert.ErrorContains(t, err, "disk full")
	})
}

const (
	codexSendCall       = `{"session_id":"c1","turn_id":"t1","cwd":"/w","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"USER_ACTION=info botmux send hi"},"tool_response":"✓ 已发送 om_1\n","tool_use_id":"exec-1"}`
	antigravitySendCall = `{"conversationId":"c1","cwd":"/w","hookEventName":"PostToolUse","error":"","toolCall":{"id":"call_1","name":"run_command","args":{"CommandLine":"USER_ACTION=info botmux send hi","WaitMsBeforeAsync":5000}},"stepIdx":3}`
)

// TestInboxFacadeRecordSent covers:
// - when Codex reports a finished Bash call, records the call with its id, command, output and working directory and returns the count
// - when Claude Code reports a finished Bash call, reads the output from the stdout of the tool response
// - when Antigravity reports a finished run_command, records the call with its id, command and working directory and no output
// - when Antigravity reports a run_command that failed, records nothing
// - when Cursor reports a finished Shell call, reads the output from the JSON of its tool output, and takes the command's directory, else the workspace's
// - when Cursor reports a Shell call that exited non-zero, records nothing
// - when the tool is not a shell tool, records nothing
// - when the runtime is unknown, returns ErrUnknownRuntime
// - when the input is not JSON, returns an error
// - when recording fails, returns the error
func TestInboxFacadeRecordSent(t *testing.T) {
	ctx := context.Background()

	t.Run("when Codex reports a finished Bash call, records the call with its id, command, output and working directory and returns the count", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}

		count, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, facade.RuntimeCodex, []byte(codexSendCall))

		require.NoError(t, err)
		assert.Equal(t, 1, count)
		assert.Equal(t, []*model.ShellCall{{
			ID:               "exec-1",
			Command:          "USER_ACTION=info botmux send hi",
			Output:           "✓ 已发送 om_1\n",
			WorkingDirectory: "/w",
		}}, service.calls)
	})
	t.Run("when Claude Code reports a finished Bash call, reads the output from the stdout of the tool response", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}
		input := `{"session_id":"s1","transcript_path":"/t/s1.jsonl","cwd":"/w","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"USER_ACTION=info botmux send hi","description":"Send"},"tool_response":{"stdout":"✓ 已发送 om_1\n","stderr":"","interrupted":false,"isImage":false},"tool_use_id":"toolu_1"}`

		_, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, facade.RuntimeClaude, []byte(input))

		require.NoError(t, err)
		assert.Equal(t, []*model.ShellCall{{
			ID:               "toolu_1",
			Command:          "USER_ACTION=info botmux send hi",
			Output:           "✓ 已发送 om_1\n",
			WorkingDirectory: "/w",
		}}, service.calls)
	})
	t.Run("when Antigravity reports a finished run_command, records the call with its id, command and working directory and no output", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}

		count, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, facade.RuntimeAntigravity, []byte(antigravitySendCall))

		require.NoError(t, err)
		assert.Equal(t, 1, count)
		assert.Equal(t, []*model.ShellCall{{ID: "call_1", Command: "USER_ACTION=info botmux send hi", WorkingDirectory: "/w"}}, service.calls)
	})
	t.Run("when Antigravity reports a run_command that failed, records nothing", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}
		input := `{"conversationId":"c1","cwd":"/w","hookEventName":"PostToolUse","error":"command timed out","toolCall":{"id":"call_1","name":"run_command","args":{"CommandLine":"USER_ACTION=info botmux send hi"}},"stepIdx":3}`

		count, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, facade.RuntimeAntigravity, []byte(input))

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Empty(t, service.calls)
	})
	t.Run("when Cursor reports a finished Shell call, reads the output from the JSON of its tool output, and takes the command's directory, else the workspace's", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}
		f := &facade.InboxFacade{InboxService: service}
		inWorkspace := `{"conversation_id":"c1","tool_name":"Shell","tool_input":{"command":"USER_ACTION=info botmux send hi","cwd":""},"tool_output":"{\"output\":\"✓ 已发送 om_1\\n\",\"exitCode\":0}","duration":812,"tool_use_id":"tool_1","cwd":"","hook_event_name":"postToolUse","workspace_roots":["/w"]}`
		inSubdirectory := `{"conversation_id":"c1","tool_name":"Shell","tool_input":{"command":"USER_ACTION=info botmux send --content-file r.md","cwd":"/w/docs"},"tool_output":"{\"output\":\"✓ 已发送 om_2\\n\",\"exitCode\":0}","tool_use_id":"tool_2","cwd":"/w/docs","hook_event_name":"postToolUse","workspace_roots":["/w"]}`

		count, err := f.RecordSent(ctx, facade.RuntimeCursor, []byte(inWorkspace))
		require.NoError(t, err)
		_, err = f.RecordSent(ctx, facade.RuntimeCursor, []byte(inSubdirectory))

		require.NoError(t, err)
		assert.Equal(t, 1, count)
		assert.Equal(t, []*model.ShellCall{
			{ID: "tool_1", Command: "USER_ACTION=info botmux send hi", Output: "✓ 已发送 om_1\n", WorkingDirectory: "/w"},
			{ID: "tool_2", Command: "USER_ACTION=info botmux send --content-file r.md", Output: "✓ 已发送 om_2\n", WorkingDirectory: "/w/docs"},
		}, service.calls)
	})
	t.Run("when Cursor reports a Shell call that exited non-zero, records nothing", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}
		input := `{"conversation_id":"c1","tool_name":"Shell","tool_input":{"command":"USER_ACTION=info botmux send hi","cwd":"/w"},"tool_output":"{\"output\":\"error: not in a session\",\"exitCode\":1}","tool_use_id":"tool_1","cwd":"/w","hook_event_name":"postToolUse"}`

		count, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, facade.RuntimeCursor, []byte(input))

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Empty(t, service.calls)
	})
	t.Run("when the tool is not a shell tool, records nothing", func(t *testing.T) {
		service := &fakeInboxService{sentCount: 1}
		f := &facade.InboxFacade{InboxService: service}
		codexPatch := `{"session_id":"c1","turn_id":"t1","cwd":"/w","hook_event_name":"PostToolUse","tool_name":"apply_patch","tool_input":{"input":"*** Begin Patch"},"tool_response":"Done","tool_use_id":"exec-2"}`
		antigravityView := `{"conversationId":"c1","cwd":"/w","hookEventName":"PostToolUse","error":"","toolCall":{"id":"call_2","name":"view_file","args":{"AbsolutePath":"/w/a.go"}},"stepIdx":4}`

		cursorEdit := `{"conversation_id":"c1","tool_name":"Write","tool_input":{"path":"/w/a.go"},"tool_output":"{}","tool_use_id":"tool_3","hook_event_name":"postToolUse"}`

		codexCount, err := f.RecordSent(ctx, facade.RuntimeCodex, []byte(codexPatch))
		require.NoError(t, err)
		antigravityCount, err := f.RecordSent(ctx, facade.RuntimeAntigravity, []byte(antigravityView))
		require.NoError(t, err)
		cursorCount, err := f.RecordSent(ctx, facade.RuntimeCursor, []byte(cursorEdit))

		require.NoError(t, err)
		assert.Zero(t, codexCount)
		assert.Zero(t, antigravityCount)
		assert.Zero(t, cursorCount)
		assert.Empty(t, service.calls)
	})
	t.Run("when the runtime is unknown, returns ErrUnknownRuntime", func(t *testing.T) {
		service := &fakeInboxService{}

		_, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, "kiro", []byte(codexSendCall))

		assert.ErrorIs(t, err, facade.ErrUnknownRuntime)
		assert.Empty(t, service.calls)
	})
	t.Run("when the input is not JSON, returns an error", func(t *testing.T) {
		_, err := (&facade.InboxFacade{InboxService: &fakeInboxService{}}).RecordSent(ctx, facade.RuntimeCodex, []byte("not json"))

		assert.Error(t, err)
	})
	t.Run("when recording fails, returns the error", func(t *testing.T) {
		service := &fakeInboxService{err: errors.New("disk full")}

		_, err := (&facade.InboxFacade{InboxService: service}).RecordSent(ctx, facade.RuntimeCodex, []byte(codexSendCall))

		assert.ErrorContains(t, err, "disk full")
	})
}
