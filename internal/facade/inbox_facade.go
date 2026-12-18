package facade

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

const (
	topicNewEvent    = "topic.new"
	threadReplyEvent = "thread.reply"
	botSenderType    = "bot"
)

type receivedHookInput struct {
	Event        string    `json:"event"`
	EmittedAt    time.Time `json:"emittedAt"`
	MessageID    string    `json:"messageId"`
	SessionID    string    `json:"sessionId"`
	SenderOpenID string    `json:"senderOpenId"`
	SenderType   string    `json:"senderType"`
	Content      string    `json:"content"`
}

type InboxFacade struct {
	InboxService service.InboxService
}

func (f *InboxFacade) RecordReceived(ctx context.Context, input []byte) error {
	var hook receivedHookInput
	if err := json.Unmarshal(input, &hook); err != nil {
		return fmt.Errorf("decode botmux hook event: %w", err)
	}
	message, ok := hook.toReceivedMessage()
	if !ok {
		return nil
	}
	return f.InboxService.RecordReceived(ctx, message)
}

func (h *receivedHookInput) toReceivedMessage() (*model.ReceivedMessage, bool) {
	opensSession := h.Event == topicNewEvent
	inSession := h.Event == threadReplyEvent && h.SessionID != ""
	if h.MessageID == "" || !(opensSession || inSession) {
		return nil, false
	}
	sender := model.SenderHuman
	if h.SenderType == botSenderType {
		sender = model.SenderBot
	}
	return &model.ReceivedMessage{
		Message: model.Message{
			SessionID:         h.SessionID,
			ID:                h.MessageID,
			Sender:            sender,
			At:                h.EmittedAt,
			Text:              strings.TrimSpace(h.Content),
			ExternalMessageID: h.MessageID,
		},
		SenderOpenID: h.SenderOpenID,
		SenderType:   h.SenderType,
		OpensSession: opensSession,
	}, true
}

// RecordSent answers a CLI's PostToolUse hook: it records the messages a finished shell call sent with botmux send, so kow sync
// gets their USER_ACTION, mentions and --attention, which botmux does not keep. It returns how many it recorded.
func (f *InboxFacade) RecordSent(ctx context.Context, runtime string, input []byte) (int, error) {
	protocol, err := protocolFor(runtime)
	if err != nil {
		return 0, err
	}
	call, err := protocol.readShellCall(input)
	if err != nil {
		return 0, err
	}
	if call.Command == "" || call.Failed {
		return 0, nil
	}
	return f.InboxService.RecordSent(ctx, &model.ShellCall{ID: call.ID, Command: call.Command, Output: call.Output, WorkingDirectory: call.WorkingDirectory})
}
