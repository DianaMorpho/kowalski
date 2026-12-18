package botmux

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func buildSendLine(t *testing.T, toolUseID string, command string) string {
	t.Helper()
	return buildSendLineInDir(t, toolUseID, command, "")
}

func buildSendLineInDir(t *testing.T, toolUseID string, command string, cwd string) string {
	t.Helper()
	line := map[string]any{
		"type":      "assistant",
		"timestamp": "2026-01-02T03:04:05.000Z",
		"cwd":       cwd,
		"message": map[string]any{
			"content": []any{
				map[string]any{"type": "text", "text": "thinking"},
				map[string]any{"type": "tool_use", "id": toolUseID, "name": "Bash", "input": map[string]any{"command": command}},
			},
		},
	}
	data, err := json.Marshal(line)
	require.NoError(t, err)
	return string(data) + "\n"
}

func buildResultLine(t *testing.T, toolUseID string, output string) string {
	t.Helper()
	line := map[string]any{
		"type":      "user",
		"timestamp": "2026-01-02T03:04:06.000Z",
		"message": map[string]any{
			"content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": toolUseID, "content": output, "is_error": false},
			},
		},
	}
	data, err := json.Marshal(line)
	require.NoError(t, err)
	return string(data) + "\n"
}

func buildSentLines(t *testing.T, toolUseID string, command string) string {
	t.Helper()
	return buildSendLine(t, toolUseID, command) + buildResultLine(t, toolUseID, "ok")
}

func buildInboundLine(t *testing.T, uuid string, content string) string {
	t.Helper()
	line := map[string]any{
		"type":      "user",
		"uuid":      uuid,
		"timestamp": "2026-01-02T03:04:05.000Z",
		"origin":    map[string]any{"kind": "human"},
		"message":   map[string]any{"role": "user", "content": content},
	}
	data, err := json.Marshal(line)
	require.NoError(t, err)
	return string(data) + "\n"
}

func buildMidTurnLine(t *testing.T, uuid string, originKind string, prompt string) string {
	t.Helper()
	line := map[string]any{
		"type":      "attachment",
		"uuid":      uuid,
		"timestamp": "2026-01-02T03:04:05.000Z",
		"attachment": map[string]any{
			"type":   "queued_command",
			"prompt": prompt,
			"origin": map[string]any{"kind": originKind},
		},
	}
	data, err := json.Marshal(line)
	require.NoError(t, err)
	return string(data) + "\n"
}

func parseCommandInDir(t *testing.T, command string, cwd string) *model.SessionMessage {
	t.Helper()
	input := buildSendLineInDir(t, "tool1", command, cwd) + buildResultLine(t, "tool1", "ok")
	result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)
	require.NoError(t, err)
	require.Len(t, result.SessionMessages, 1)
	return result.SessionMessages[0]
}

func writeContentFile(t *testing.T, dir string, text string) string {
	t.Helper()
	path := filepath.Join(dir, "body.md")
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func parseCommands(t *testing.T, commands ...string) []*model.SessionMessage {
	t.Helper()
	var input strings.Builder
	for i, command := range commands {
		input.WriteString(buildSentLines(t, "tool"+string(rune('1'+i)), command))
	}
	result, _, err := botmux.ParseTranscript(strings.NewReader(input.String()), false)
	require.NoError(t, err)
	return result.SessionMessages
}

// TestParseTranscript covers:
// - when the file has several titles, returns the latest one
// - when a human message has user_message and sender tags, returns trimmed text and sender open_id
// - when a human message has a message_location tag, returns its external message id
// - when a message_location tag only appears inside the user_message, takes no external message id
// - when the sender tag says a bot sent the message, returns it as a bot message with the bot's open_id and external message id
// - when a message starts with [来自 <bot> 的 @mention], returns it as a bot message
// - when a message queued while the session is working starts with [来自 <bot> 的 @mention], returns it as a bot message
// - when lines about quoted messages come before [来自 <bot> 的 @mention], returns it as a bot message
// - when a quoted-message line is followed by the user's own text, returns it as a human message
// - when [来自 <bot> 的 @mention] is not at the start of the message, returns it as a human message
// - when a human message has no user_message tag, returns the whole content
// - when a message has a user_message tag but no sender tag, returns it as a system message
// - when a message without tags starts with [BOTMUX_, returns it as a system message
// - when the user sends a message while the session is working, returns it as a human message
// - when a message queued while the session is working is not from the user, ignores it
// - when an entry is not a human string message, ignores it
// - when a line is not valid JSON, skips it
// - when the last line has no newline, does not parse or consume it
// - when a line is several MB long, still parses it
// - when a tool_result reports sent messages, maps each send of its tool_use to its external message id in order
// - when a pipe kept only the JSON line of a send, still takes its external message id
// - when a tool_result reports no sent message, maps nothing
// - when a send has no result yet, leaves it out and stops the offset before it
// - when a later response starts before a send has its result, keeps the send
// - when a hook blocked the command, leaves its sends out
// - when botmux refused a send, keeps only the sends that got a external message id
func TestParseTranscript(t *testing.T) {
	t.Run("when the file has several titles, returns the latest one", func(t *testing.T) {
		file, err := os.Open("testdata/session.jsonl")
		require.NoError(t, err)
		defer file.Close()

		result, _, err := botmux.ParseTranscript(file, false)

		require.NoError(t, err)
		assert.Equal(t, "New title", result.Title)
	})

	t.Run("when a human message has user_message and sender tags, returns trimmed text and sender open_id", func(t *testing.T) {
		file, err := os.Open("testdata/session.jsonl")
		require.NoError(t, err)
		defer file.Close()

		result, _, err := botmux.ParseTranscript(file, false)

		require.NoError(t, err)
		require.NotEmpty(t, result.HumanMessages)
		assert.Equal(t, &model.HumanMessage{
			Message: model.Message{
				ID:     "u1",
				Sender: model.SenderHuman,
				At:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Text:   "hello there",
			},
			SenderOpenID: "ou_user1",
		}, result.HumanMessages[0])
	})

	t.Run("when a human message has a message_location tag, returns its external message id", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "<message_location message_id=\"om_m1\" placement=\"thread\" />\n<user_message>\nhi\n</user_message>\n<sender type=\"user\" open_id=\"ou_user1\" />")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		require.Len(t, result.HumanMessages, 1)
		assert.Equal(t, "om_m1", result.HumanMessages[0].ExternalMessageID)
	})

	t.Run("when a message_location tag only appears inside the user_message, takes no external message id", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "<user_message>\nsee <message_location message_id=\"om_quoted\" />\n</user_message>\n<sender type=\"user\" open_id=\"ou_user1\" />")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		require.Len(t, result.HumanMessages, 1)
		assert.Empty(t, result.HumanMessages[0].ExternalMessageID)
	})

	t.Run("when the sender tag says a bot sent the message, returns it as a bot message with the bot's open_id and external message id", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "<message_location message_id=\"om_b1\" placement=\"thread\" />\n<user_message>\n build passed \n</user_message>\n<sender type=\"bot\" open_id=\"ou_bot1\" />")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		assert.Empty(t, result.SystemMessages)
		assert.Equal(t, []*model.BotMessage{{
			Message: model.Message{
				ID:                "u1",
				Sender:            model.SenderBot,
				At:                time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Text:              "build passed",
				ExternalMessageID: "om_b1",
			},
			SenderOpenID: "ou_bot1",
		}}, result.BotMessages)
	})

	t.Run("when a message starts with [来自 <bot> 的 @mention], returns it as a bot message", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "[来自 Antigravity 的 @mention]\n请复核 MR !61 \n")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		assert.Equal(t, []*model.BotMessage{{
			Message: model.Message{
				ID:     "u1",
				Sender: model.SenderBot,
				At:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Text:   "[来自 Antigravity 的 @mention]\n请复核 MR !61",
			},
		}}, result.BotMessages)
	})

	t.Run("when a message queued while the session is working starts with [来自 <bot> 的 @mention], returns it as a bot message", func(t *testing.T) {
		input := buildMidTurnLine(t, "a1", "human", "[来自 Codex - OpenAI 的 @mention]\n按你的方案推进即可")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		require.Len(t, result.BotMessages, 1)
		assert.Equal(t, "a1", result.BotMessages[0].ID)
		assert.Equal(t, model.SenderBot, result.BotMessages[0].Sender)
		assert.Equal(t, "[来自 Codex - OpenAI 的 @mention]\n按你的方案推进即可", result.BotMessages[0].Text)
	})

	t.Run("when lines about quoted messages come before [来自 <bot> 的 @mention], returns it as a bot message", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "[用户引用了消息 用 botmux quoted om_q1 查看]\n[用户引用了消息 用 botmux quoted om_q2 查看]\n[来自 Helper Bot 的 @mention]\n查到了")
		midTurn := buildMidTurnLine(t, "a1", "human", "[用户引用了消息 用 botmux quoted om_q3 查看]\r\n[来自 Antigravity 的 @mention]\n复核通过")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input+midTurn), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		require.Len(t, result.BotMessages, 2)
		assert.Equal(t, []string{"u1", "a1"}, []string{result.BotMessages[0].ID, result.BotMessages[1].ID})
		assert.Equal(t, model.SenderBot, result.BotMessages[1].Sender)
	})

	t.Run("when a quoted-message line is followed by the user's own text, returns it as a human message", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "[用户引用了消息 用 botmux quoted om_q1 查看]\n这条说的 [来自 Antigravity 的 @mention] 要怎么判")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.BotMessages)
		require.Len(t, result.HumanMessages, 1)
	})

	t.Run("when [来自 <bot> 的 @mention] is not at the start of the message, returns it as a human message", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "转给你看：[来自 Antigravity 的 @mention] 这条怎么判")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.BotMessages)
		require.Len(t, result.HumanMessages, 1)
		assert.Equal(t, model.SenderHuman, result.HumanMessages[0].Sender)
	})

	t.Run("when a human message has no user_message tag, returns the whole content", func(t *testing.T) {
		file, err := os.Open("testdata/session.jsonl")
		require.NoError(t, err)
		defer file.Close()

		result, _, err := botmux.ParseTranscript(file, false)

		require.NoError(t, err)
		require.Len(t, result.HumanMessages, 2)
		assert.Equal(t, "plain text without tags", result.HumanMessages[1].Text)
		assert.Empty(t, result.HumanMessages[1].SenderOpenID)
	})

	t.Run("when a message has a user_message tag but no sender tag, returns it as a system message", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "<botmux_reminder>reply</botmux_reminder>\n<user_message>\n daily report: check alerts \n</user_message>")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		assert.Equal(t, []*model.Message{{
			ID:     "u1",
			Sender: model.SenderSystem,
			At:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			Text:   "daily report: check alerts",
		}}, result.SystemMessages)
	})

	t.Run("when a message without tags starts with [BOTMUX_, returns it as a system message", func(t *testing.T) {
		input := buildInboundLine(t, "u1", "[BOTMUX_RECOVERY] continue from the last checkpoint")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		require.Len(t, result.SystemMessages, 1)
		assert.Equal(t, model.SenderSystem, result.SystemMessages[0].Sender)
		assert.Equal(t, "[BOTMUX_RECOVERY] continue from the last checkpoint", result.SystemMessages[0].Text)
	})

	t.Run("when the user sends a message while the session is working, returns it as a human message", func(t *testing.T) {
		input := buildMidTurnLine(t, "a1", "human", "<botmux_reminder>reply</botmux_reminder>\n<user_message>\n split them all \n</user_message>\n<sender type=\"user\" open_id=\"ou_user1\" />")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Equal(t, []*model.HumanMessage{{
			Message: model.Message{
				ID:     "a1",
				Sender: model.SenderHuman,
				At:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Text:   "split them all",
			},
			SenderOpenID: "ou_user1",
		}}, result.HumanMessages)
	})

	t.Run("when a message queued while the session is working is not from the user, ignores it", func(t *testing.T) {
		input := buildMidTurnLine(t, "a1", "task-notification", "<task-notification>done</task-notification>")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.HumanMessages)
		assert.Empty(t, result.SystemMessages)
	})

	t.Run("when an entry is not a human string message, ignores it", func(t *testing.T) {
		file, err := os.Open("testdata/session.jsonl")
		require.NoError(t, err)
		defer file.Close()

		result, _, err := botmux.ParseTranscript(file, false)

		require.NoError(t, err)
		assert.Len(t, result.HumanMessages, 2)
		assert.Empty(t, result.SessionMessages)
	})

	t.Run("when a line is not valid JSON, skips it", func(t *testing.T) {
		input := "{broken\n" + buildSentLines(t, "tool1", "botmux send hi")

		result, offset, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Len(t, result.SessionMessages, 1)
		assert.Equal(t, int64(len(input)), offset)
	})

	t.Run("when the last line has no newline, does not parse or consume it", func(t *testing.T) {
		complete := buildSentLines(t, "tool1", "botmux send first")
		partial := strings.TrimSuffix(buildSendLine(t, "tool2", "botmux send second"), "\n")

		result, offset, err := botmux.ParseTranscript(strings.NewReader(complete+partial), false)

		require.NoError(t, err)
		assert.Len(t, result.SessionMessages, 1)
		assert.Equal(t, int64(len(complete)), offset)
	})

	t.Run("when a line is several MB long, still parses it", func(t *testing.T) {
		input := buildSentLines(t, "tool1", "botmux send '"+strings.Repeat("x", 5<<20)+"'")

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		require.Len(t, result.SessionMessages, 1)
		assert.Len(t, result.SessionMessages[0].Text, 5<<20)
	})

	t.Run("when a tool_result reports sent messages, maps each send of its tool_use to its external message id in order", func(t *testing.T) {
		output := "✓ 已发送 om_msg1 ｜ 未引用 ｜ 未@任何人\n本次发送已完成。\n" +
			`{"success":true,"messageId":"om_msg1","quotedMessageId":null}` + "\n" +
			"✓ 已发送 om_msg2 ｜ 引用 om_msg0 ｜ @ou_user1\n" +
			`{"success":true,"messageId":"om_msg2","quotedMessageId":"om_msg0"}` + "\n"
		input := buildSendLine(t, "tool1", "botmux send one && botmux send two") + buildResultLine(t, "tool1", output)

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"tool1:0": "om_msg1", "tool1:1": "om_msg2"}, result.ExternalMessageIDMap)
	})

	t.Run("when a pipe kept only the JSON line of a send, still takes its external message id", func(t *testing.T) {
		output := `{"success":true,"messageId":"om_msg1","quotedMessageId":null}` + "\n"

		result, _, err := botmux.ParseTranscript(strings.NewReader(buildResultLine(t, "tool1", output)), false)

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"tool1:0": "om_msg1"}, result.ExternalMessageIDMap)
	})

	t.Run("when a tool_result reports no sent message, maps nothing", func(t *testing.T) {
		file, err := os.Open("testdata/session.jsonl")
		require.NoError(t, err)
		defer file.Close()

		result, _, err := botmux.ParseTranscript(file, false)

		require.NoError(t, err)
		assert.Empty(t, result.ExternalMessageIDMap)
	})
	t.Run("when a send has no result yet, leaves it out and stops the offset before it", func(t *testing.T) {
		sent := buildSentLines(t, "tool1", "botmux send first")
		input := sent + buildSendLine(t, "tool2", "botmux send second") + buildInboundLine(t, "u1", "hi")

		result, offset, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		require.Len(t, result.SessionMessages, 1)
		assert.Equal(t, "tool1:0", result.SessionMessages[0].ID)
		assert.Len(t, result.HumanMessages, 1)
		assert.Equal(t, int64(len(sent)), offset)
	})
	t.Run("when a later response starts before a send has its result, keeps the send", func(t *testing.T) {
		later := map[string]any{"type": "assistant", "message": map[string]any{"id": "msg_2", "content": []any{map[string]any{"type": "text", "text": "done"}}}}
		data, err := json.Marshal(later)
		require.NoError(t, err)
		input := buildSendLine(t, "tool1", "botmux send first") + string(data) + "\n"

		result, offset, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		require.Len(t, result.SessionMessages, 1)
		assert.Equal(t, "tool1:0", result.SessionMessages[0].ID)
		assert.Equal(t, int64(len(input)), offset)
	})
	t.Run("when a hook blocked the command, leaves its sends out", func(t *testing.T) {
		output := "PreToolUse:Bash hook error: [kow check-send]: blocked"
		input := buildSendLine(t, "tool1", "botmux send one; botmux send two") + buildResultLine(t, "tool1", output)

		result, offset, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		assert.Empty(t, result.SessionMessages)
		assert.Equal(t, int64(len(input)), offset)
	})
	t.Run("when botmux refused a send, keeps only the sends that got a external message id", func(t *testing.T) {
		output := "✓ 已发送 om_msg1 ｜ 未引用 ｜ 未@任何人\nbotmux send refused: 本轮 final 已完成，不能再发送 progress\n"
		input := buildSendLine(t, "tool1", "botmux send one; botmux send two") + buildResultLine(t, "tool1", output)

		result, _, err := botmux.ParseTranscript(strings.NewReader(input), false)

		require.NoError(t, err)
		require.Len(t, result.SessionMessages, 1)
		assert.Equal(t, "tool1:0", result.SessionMessages[0].ID)
	})
}

// TestParseSendCommand covers:
// - when the command has a quoted positional argument, returns it as text with progress kind
// - when the command has a heredoc, returns the heredoc body as text
// - when the heredoc uses a dash and tabs, strips the leading tabs
// - when the heredoc is empty, returns the send with empty text
// - when the command is a chain with cd, finds the send
// - when the command is in a subshell, finds the send
// - when the command has several sends, returns each one
// - when the command has several sends, numbers the IDs from the tool_use id in order
// - when the command uses a path ending in /botmux, finds the send
// - when the command has a relative --content-file, reads the file from the cwd of the tool_use
// - when the command has an absolute --content-file, reads that file
// - when the content file is gone, keeps the path and leaves text empty
// - when the tool_use has no cwd and --content-file is relative, leaves text empty
// - when the command has inline text and --content-file, keeps the inline text
// - when the command has a heredoc and --content-file, keeps the heredoc body
// - when the command has several --mention, returns all open_ids without names
// - when the command has --mention-back, sets MentionBack
// - when the command has --no-mention, sets neither mention field
// - when the command has --response-kind, returns it
// - when the send starts with USER_ACTION, returns its value as the needs
// - when the command has --attention with or without a kind, marks the session as raising its hand and keeps the text
// - when the command has no --attention, does not mark a raised hand
// - when the command has --images, --files or --videos, skips their values
// - when the command has an unknown flag, skips only the flag
// - when the send asks for help, ignores it
// - when the command is not a botmux send, ignores it
// - when the command cannot be parsed, skips it
// - when the tool_use is not Bash, ignores it
func TestParseSendCommand(t *testing.T) {
	t.Run("when the command has a quoted positional argument, returns it as text with progress kind", func(t *testing.T) {
		messages := parseCommands(t, `botmux send "hello world"`)

		require.Len(t, messages, 1)
		assert.Equal(t, &model.SessionMessage{
			Message: model.Message{
				ID:     "tool1:0",
				Sender: model.SenderSession,
				At:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Text:   "hello world",
			},
			ResponseKind: "progress",
		}, messages[0])
	})

	t.Run("when the command has a heredoc, returns the heredoc body as text", func(t *testing.T) {
		messages := parseCommands(t,
			"botmux send --response-kind final <<'EOF'\nline one\n$notexpanded\nEOF",
			"botmux send <<EOF\nplain body\nEOF",
		)

		require.Len(t, messages, 2)
		assert.Equal(t, "line one\n$notexpanded\n", messages[0].Text)
		assert.Equal(t, "plain body\n", messages[1].Text)
	})

	t.Run("when the heredoc uses a dash and tabs, strips the leading tabs", func(t *testing.T) {
		messages := parseCommands(t, "botmux send <<-EOF\n\tindented\n\tEOF")

		require.Len(t, messages, 1)
		assert.Equal(t, "indented\n", messages[0].Text)
	})

	t.Run("when the heredoc is empty, returns the send with empty text", func(t *testing.T) {
		messages := parseCommands(t, "botmux send <<'EOF'\nEOF", "botmux send <<-EOF\n\tEOF")

		require.Len(t, messages, 2)
		assert.Empty(t, messages[0].Text)
		assert.Empty(t, messages[1].Text)
	})

	t.Run("when the command is a chain with cd, finds the send", func(t *testing.T) {
		messages := parseCommands(t, `cd /work && echo start && botmux send "after cd"`)

		require.Len(t, messages, 1)
		assert.Equal(t, "after cd", messages[0].Text)
	})

	t.Run("when the command is in a subshell, finds the send", func(t *testing.T) {
		messages := parseCommands(t, `(cd /work; botmux send "in subshell")`)

		require.Len(t, messages, 1)
		assert.Equal(t, "in subshell", messages[0].Text)
	})

	t.Run("when the command has several sends, returns each one", func(t *testing.T) {
		messages := parseCommands(t, `botmux send one; botmux send two`)

		require.Len(t, messages, 2)
		assert.Equal(t, "one", messages[0].Text)
		assert.Equal(t, "two", messages[1].Text)
		assert.Equal(t, "tool1:1", messages[1].ID)
	})

	t.Run("when the command has several sends, numbers the IDs from the tool_use id in order", func(t *testing.T) {
		messages := parseCommands(t, `botmux send one && botmux send two && botmux send three`)

		require.Len(t, messages, 3)
		assert.Equal(t, "tool1:0", messages[0].ID)
		assert.Equal(t, "tool1:1", messages[1].ID)
		assert.Equal(t, "tool1:2", messages[2].ID)
	})

	t.Run("when the command uses a path ending in /botmux, finds the send", func(t *testing.T) {
		messages := parseCommands(t, `/usr/local/bin/botmux send hi`)

		require.Len(t, messages, 1)
		assert.Equal(t, "hi", messages[0].Text)
	})

	t.Run("when the command has a relative --content-file, reads the file from the cwd of the tool_use", func(t *testing.T) {
		dir := t.TempDir()
		writeContentFile(t, dir, "周报正文\n")

		message := parseCommandInDir(t, `USER_ACTION=info botmux send --content-file body.md`, dir)

		assert.Equal(t, "周报正文\n", message.Text)
		assert.Equal(t, "body.md", message.ContentFile)
	})
	t.Run("when the command has an absolute --content-file, reads that file", func(t *testing.T) {
		path := writeContentFile(t, t.TempDir(), "absolute body")

		message := parseCommandInDir(t, `botmux send --content-file=`+path, t.TempDir())

		assert.Equal(t, "absolute body", message.Text)
		assert.Equal(t, path, message.ContentFile)
	})
	t.Run("when the content file is gone, keeps the path and leaves text empty", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.md")

		message := parseCommandInDir(t, `botmux send --content-file `+path, t.TempDir())

		assert.Equal(t, path, message.ContentFile)
		assert.Empty(t, message.Text)
	})
	t.Run("when the tool_use has no cwd and --content-file is relative, leaves text empty", func(t *testing.T) {
		message := parseCommandInDir(t, `botmux send --content-file body.md`, "")

		assert.Equal(t, "body.md", message.ContentFile)
		assert.Empty(t, message.Text)
	})
	t.Run("when the command has inline text and --content-file, keeps the inline text", func(t *testing.T) {
		dir := t.TempDir()
		writeContentFile(t, dir, "file body")

		message := parseCommandInDir(t, `botmux send "inline" --content-file body.md`, dir)

		assert.Equal(t, "inline", message.Text)
	})
	t.Run("when the command has a heredoc and --content-file, keeps the heredoc body", func(t *testing.T) {
		dir := t.TempDir()
		writeContentFile(t, dir, "file body")

		message := parseCommandInDir(t, "botmux send --content-file body.md <<'EOF'\nheredoc body\nEOF", dir)

		assert.Equal(t, "heredoc body\n", message.Text)
	})

	t.Run("when the command has several --mention, returns all open_ids without names", func(t *testing.T) {
		messages := parseCommands(t, `botmux send --mention ou_user1:Fake --mention=ou_user2 hi`)

		require.Len(t, messages, 1)
		assert.Equal(t, []string{"ou_user1", "ou_user2"}, messages[0].MentionOpenIDs)
		assert.Equal(t, "hi", messages[0].Text)
	})

	t.Run("when the command has --mention-back, sets MentionBack", func(t *testing.T) {
		messages := parseCommands(t, `botmux send --mention-back hi`)

		require.Len(t, messages, 1)
		assert.True(t, messages[0].MentionBack)
		assert.Empty(t, messages[0].MentionOpenIDs)
	})

	t.Run("when the command has --no-mention, sets neither mention field", func(t *testing.T) {
		messages := parseCommands(t, `botmux send --no-mention hi`)

		require.Len(t, messages, 1)
		assert.False(t, messages[0].MentionBack)
		assert.Empty(t, messages[0].MentionOpenIDs)
	})

	t.Run("when the command has --response-kind, returns it", func(t *testing.T) {
		messages := parseCommands(t,
			`botmux send --response-kind final hi`,
			`botmux send --response-kind=auxiliary hi`,
		)

		require.Len(t, messages, 2)
		assert.Equal(t, "final", messages[0].ResponseKind)
		assert.Equal(t, "auxiliary", messages[1].ResponseKind)
	})

	t.Run("when the send starts with USER_ACTION, returns its value as the needs", func(t *testing.T) {
		messages := parseCommands(t, "cd /tmp && USER_ACTION=review botmux send --no-mention <<'EOF'\ndone\nEOF", `botmux send hi`)

		require.Len(t, messages, 2)
		assert.Equal(t, "review", messages[0].Needs)
		assert.Equal(t, "done\n", messages[0].Text)
		assert.Empty(t, messages[1].Needs)
	})

	t.Run("when the command has --attention with or without a kind, marks the session as raising its hand and keeps the text", func(t *testing.T) {
		messages := parseCommands(t,
			`USER_ACTION=decide botmux send --mention-back --attention "pick one"`,
			`USER_ACTION=operate botmux send --mention-back --attention=authz "open the link"`,
		)

		require.Len(t, messages, 2)
		assert.True(t, messages[0].RaisedHand)
		assert.Equal(t, "pick one", messages[0].Text)
		assert.True(t, messages[1].RaisedHand)
		assert.Equal(t, "open the link", messages[1].Text)
	})

	t.Run("when the command has no --attention, does not mark a raised hand", func(t *testing.T) {
		messages := parseCommands(t, `USER_ACTION=review botmux send --mention-back --urgent "look"`)

		require.Len(t, messages, 1)
		assert.False(t, messages[0].RaisedHand)
	})

	t.Run("when the command has --images, --files or --videos, skips their values", func(t *testing.T) {
		messages := parseCommands(t, `botmux send --images a.png --files b.txt --videos c.mp4 body`)

		require.Len(t, messages, 1)
		assert.Equal(t, "body", messages[0].Text)
	})

	t.Run("when the command has an unknown flag, skips only the flag", func(t *testing.T) {
		messages := parseCommands(t, `botmux send --top-level body`)

		require.Len(t, messages, 1)
		assert.Equal(t, "body", messages[0].Text)
	})

	t.Run("when the send asks for help, ignores it", func(t *testing.T) {
		assert.Empty(t, parseCommands(t, "botmux send --help | grep mention"))
	})
	t.Run("when the command is not a botmux send, ignores it", func(t *testing.T) {
		messages := parseCommands(t, `echo botmux send hi`, `botmux status`, `ls`)

		assert.Empty(t, messages)
	})

	t.Run("when the command cannot be parsed, skips it", func(t *testing.T) {
		messages := parseCommands(t, `botmux send "unterminated`, `botmux send ok`)

		require.Len(t, messages, 1)
		assert.Equal(t, "ok", messages[0].Text)
	})

	t.Run("when the tool_use is not Bash, ignores it", func(t *testing.T) {
		line := strings.Replace(buildSendLine(t, "tool1", "botmux send hi"), `"name":"Bash"`, `"name":"Read"`, 1)

		result, _, err := botmux.ParseTranscript(strings.NewReader(line), false)

		require.NoError(t, err)
		assert.Empty(t, result.SessionMessages)
	})
}
