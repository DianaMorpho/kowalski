package botmux

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const headlessPrompt = "<botmux_reminder>本轮是程序发起的请求-应答</botmux_reminder>\n\n<user_message>\n" +
	"<botmux_headless_session trusted=\"true\">\nYou are running in a headless Botmux session.\n</botmux_headless_session>\n\n" +
	"<botmux_task trusted=\"true\">\n查清楚延迟\n多行任务\n</botmux_task>\n\n" +
	"<botmux_headless_request>\n{\"triggerId\":\"trg_1\"}\n</botmux_headless_request>\n</user_message>"

const chatPrompt = "<sender type=\"user\" open_id=\"ou_user\" name=\"User\" />\n<user_message>\n后续问题\n</user_message>"

func buildAnswerLine(t *testing.T, uuid, stopReason string, texts ...string) string {
	t.Helper()
	blocks := []any{}
	for _, text := range texts {
		blocks = append(blocks, map[string]any{"type": "text", "text": text})
	}
	line := map[string]any{
		"type":      "assistant",
		"uuid":      uuid,
		"timestamp": "2026-01-02T03:05:00.000Z",
		"message":   map[string]any{"id": "msg_" + uuid, "role": "assistant", "content": blocks, "stop_reason": stopReason},
	}
	data, err := json.Marshal(line)
	require.NoError(t, err)
	return string(data) + "\n"
}

// TestParseTranscriptHeadless covers:
// - when botmux sends a headless turn, takes its task as the user's message
// - when a headless turn ends with text, takes the text as the session's final message
// - when a headless turn's assistant text does not end the turn, leaves it out
// - when a headless turn ends with nothing to send, leaves it out
// - when the transcript part starts inside a headless turn, takes the text that ends it
// - when a chat message follows the headless turns, leaves out the text that ends the turns after it
// - when the session is a chat session, leaves out the text that ends its turns
func TestParseTranscriptHeadless(t *testing.T) {
	parse := func(t *testing.T, headless bool, lines ...string) *model.Transcript {
		t.Helper()
		transcript, _, err := botmux.ParseTranscript(strings.NewReader(strings.Join(lines, "")), headless)
		require.NoError(t, err)
		return transcript
	}

	t.Run("when botmux sends a headless turn, takes its task as the user's message", func(t *testing.T) {
		transcript := parse(t, false, buildInboundLine(t, "u1", headlessPrompt))

		require.Len(t, transcript.HumanMessages, 1)
		assert.Equal(t, model.Message{
			ID: "u1", Sender: model.SenderHuman, At: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "查清楚延迟\n多行任务",
		}, transcript.HumanMessages[0].Message)
		assert.Empty(t, transcript.SystemMessages)
	})
	t.Run("when a headless turn ends with text, takes the text as the session's final message", func(t *testing.T) {
		transcript := parse(t, false, buildInboundLine(t, "u1", headlessPrompt), buildAnswerLine(t, "a1", "end_turn", "结论一", " 结论二 "))

		require.Len(t, transcript.SessionMessages, 1)
		assert.Equal(t, &model.SessionMessage{
			Message:      model.Message{ID: "a1", Sender: model.SenderSession, At: time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC), Text: "结论一\n\n结论二"},
			ResponseKind: "final",
		}, transcript.SessionMessages[0])
	})
	t.Run("when a headless turn's assistant text does not end the turn, leaves it out", func(t *testing.T) {
		transcript := parse(t, false, buildInboundLine(t, "u1", headlessPrompt), buildAnswerLine(t, "a1", "tool_use", "checking"))

		assert.Empty(t, transcript.SessionMessages)
	})
	t.Run("when a headless turn ends with nothing to send, leaves it out", func(t *testing.T) {
		transcript := parse(t, false, buildInboundLine(t, "u1", headlessPrompt), buildAnswerLine(t, "a1", "end_turn", "BOTMUX_NOTHING_TO_SEND"))

		assert.Empty(t, transcript.SessionMessages)
	})
	t.Run("when the transcript part starts inside a headless turn, takes the text that ends it", func(t *testing.T) {
		transcript := parse(t, true, buildAnswerLine(t, "a1", "end_turn", "结论"))

		require.Len(t, transcript.SessionMessages, 1)
		assert.Equal(t, "结论", transcript.SessionMessages[0].Text)
	})
	t.Run("when a chat message follows the headless turns, leaves out the text that ends the turns after it", func(t *testing.T) {
		transcript := parse(t, true, buildInboundLine(t, "u2", chatPrompt), buildAnswerLine(t, "a2", "end_turn", "chat answer"))

		assert.Empty(t, transcript.SessionMessages)
		require.Len(t, transcript.HumanMessages, 1)
		assert.Equal(t, "后续问题", transcript.HumanMessages[0].Text)
	})
	t.Run("when the session is a chat session, leaves out the text that ends its turns", func(t *testing.T) {
		transcript := parse(t, false, buildAnswerLine(t, "a1", "end_turn", "answer"))

		assert.Empty(t, transcript.SessionMessages)
	})
}
