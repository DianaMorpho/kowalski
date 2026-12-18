package model

import (
	"slices"
	"strings"
)

// lineContinuation ends the first part of a bot's message that botmux typed into the CLI as two prompts: the rest comes
// as the next prompt, with nothing that names the bot.
const lineContinuation = `\`

type inboundMessage struct {
	*Message
	senderOpenID string
	// human is nil for a bot message.
	human *HumanMessage
}

// FirstReceived returns the first human or bot message of the transcript, nil when there is none.
func (t *Transcript) FirstReceived() *Message {
	received := t.listReceived()
	if len(received) == 0 {
		return nil
	}
	return received[0].Message
}

// TakeBotContinuations records as the bot's a human message that names no sender and comes right after a bot message
// ending with a line continuation, since it is the rest of that bot message. previous is the last human or bot message
// stored before the transcript, nil when there is none.
func (t *Transcript) TakeBotContinuations(previous *Message) {
	last := inboundMessage{Message: previous}
	var continuations []*HumanMessage
	for _, message := range t.listReceived() {
		if message.human != nil && message.senderOpenID == "" && last.continues() {
			continuations = append(continuations, message.human)
			message.Sender = SenderBot
			message.senderOpenID = last.senderOpenID
			t.BotMessages = append(t.BotMessages, &BotMessage{Message: *message.Message, SenderOpenID: message.senderOpenID})
		}
		last = message
	}
	if len(continuations) == 0 {
		return
	}
	t.HumanMessages = slices.DeleteFunc(t.HumanMessages, func(m *HumanMessage) bool { return slices.Contains(continuations, m) })
	slices.SortStableFunc(t.BotMessages, func(a, b *BotMessage) int { return a.Position().Compare(b.Position()) })
}

func (m inboundMessage) continues() bool {
	return m.Message != nil && m.Sender == SenderBot && strings.HasSuffix(strings.TrimSpace(m.Text), lineContinuation)
}

func (t *Transcript) listReceived() []inboundMessage {
	received := make([]inboundMessage, 0, len(t.HumanMessages)+len(t.BotMessages))
	for _, m := range t.HumanMessages {
		received = append(received, inboundMessage{Message: &m.Message, senderOpenID: m.SenderOpenID, human: m})
	}
	for _, m := range t.BotMessages {
		received = append(received, inboundMessage{Message: &m.Message, senderOpenID: m.SenderOpenID})
	}
	slices.SortStableFunc(received, func(a, b inboundMessage) int { return a.Position().Compare(b.Position()) })
	return received
}
