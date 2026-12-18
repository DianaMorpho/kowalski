package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

func newContinuationTranscript() *model.Transcript {
	return &model.Transcript{
		BotMessages: []*model.BotMessage{{
			Message:      model.Message{ID: "b1", Sender: model.SenderBot, At: time.Unix(100, 0), Text: "[来自 Antigravity 的 @mention]\n@Claude\\"},
			SenderOpenID: "ou_bot",
		}},
		HumanMessages: []*model.HumanMessage{
			{Message: model.Message{ID: "h1", Sender: model.SenderHuman, At: time.Unix(118, 0), Text: "# 任务：修复丢数"}},
			{Message: model.Message{ID: "h2", Sender: model.SenderHuman, At: time.Unix(300, 0), Text: "真人回复"}},
		},
	}
}

// TestTranscriptTakeBotContinuations covers:
// - when a bot message ends with a line continuation, records the next message as the bot's and keeps later human messages
// - when the bot message was stored before the transcript, records the first message of the transcript as the bot's
// - when the message after the continuation names its sender, keeps it as the human's
// - when the bot message does not end with a line continuation, keeps the next message as the human's
// - when the transcript received nothing, changes nothing
func TestTranscriptTakeBotContinuations(t *testing.T) {
	t.Run("when a bot message ends with a line continuation, records the next message as the bot's and keeps later human messages", func(t *testing.T) {
		transcript := newContinuationTranscript()

		transcript.TakeBotContinuations(nil)

		require.Len(t, transcript.BotMessages, 2)
		assert.Equal(t, &model.BotMessage{
			Message:      model.Message{ID: "h1", Sender: model.SenderBot, At: time.Unix(118, 0), Text: "# 任务：修复丢数"},
			SenderOpenID: "ou_bot",
		}, transcript.BotMessages[1])
		require.Len(t, transcript.HumanMessages, 1)
		assert.Equal(t, "h2", transcript.HumanMessages[0].ID)
	})
	t.Run("when the bot message was stored before the transcript, records the first message of the transcript as the bot's", func(t *testing.T) {
		transcript := newContinuationTranscript()
		stored := transcript.BotMessages[0].Message
		transcript.BotMessages = []*model.BotMessage{}

		transcript.TakeBotContinuations(&stored)

		require.Len(t, transcript.BotMessages, 1)
		assert.Equal(t, "h1", transcript.BotMessages[0].ID)
		assert.Equal(t, model.SenderBot, transcript.BotMessages[0].Sender)
		assert.Equal(t, []string{"h2"}, humanIDs(transcript))
	})
	t.Run("when the message after the continuation names its sender, keeps it as the human's", func(t *testing.T) {
		transcript := newContinuationTranscript()
		transcript.HumanMessages[0].SenderOpenID = "ou_user"

		transcript.TakeBotContinuations(nil)

		assert.Len(t, transcript.BotMessages, 1)
		assert.Equal(t, []string{"h1", "h2"}, humanIDs(transcript))
	})
	t.Run("when the bot message does not end with a line continuation, keeps the next message as the human's", func(t *testing.T) {
		transcript := newContinuationTranscript()
		transcript.BotMessages[0].Text = "[来自 Antigravity 的 @mention]\\ 任务在下面"

		transcript.TakeBotContinuations(nil)

		assert.Len(t, transcript.BotMessages, 1)
		assert.Equal(t, []string{"h1", "h2"}, humanIDs(transcript))
	})
	t.Run("when the transcript received nothing, changes nothing", func(t *testing.T) {
		transcript := &model.Transcript{}

		transcript.TakeBotContinuations(&model.Message{Sender: model.SenderBot, Text: "a\\"})

		assert.Empty(t, transcript.BotMessages)
		assert.Nil(t, transcript.FirstReceived())
	})
}

// TestTranscriptFirstReceived covers:
// - when the transcript received human and bot messages, returns the earliest
func TestTranscriptFirstReceived(t *testing.T) {
	t.Run("when the transcript received human and bot messages, returns the earliest", func(t *testing.T) {
		assert.Equal(t, "b1", newContinuationTranscript().FirstReceived().ID)
	})
}

func humanIDs(transcript *model.Transcript) []string {
	return xslices.Map(transcript.HumanMessages, func(message *model.HumanMessage) string { return message.ID })
}
