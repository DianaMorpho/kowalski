package dal

import (
	"encoding/json"
	"time"
)

const (
	InboxReceived = "received"
	InboxSent     = "sent"
)

// InboxMessage is one line of a session's inbox. Lines written before the inbox kept sent messages have no kind and are received.
type InboxMessage struct {
	Kind              string    `json:"kind,omitempty"`
	MessageID         string    `json:"messageId"`
	SessionID         string    `json:"sessionId,omitempty"`
	OpensSession      bool      `json:"opensSession,omitempty"`
	Sender            string    `json:"sender,omitempty"`
	SenderOpenID      string    `json:"senderOpenId,omitempty"`
	SenderType        string    `json:"senderType,omitempty"`
	SentAt            time.Time `json:"sentAt"`
	Text              string    `json:"text"`
	ExternalMessageID string    `json:"externalMessageId,omitempty"`
	MentionOpenIDs    []string  `json:"mentionOpenIds,omitempty"`
	MentionBack       bool      `json:"mentionBack,omitempty"`
	ResponseKind      string    `json:"responseKind,omitempty"`
	ContentFile       string    `json:"contentFile,omitempty"`
	Needs             string    `json:"needs,omitempty"`
	RaisedHand        bool      `json:"raisedHand,omitempty"`
}

func (m *InboxMessage) IsSent() bool {
	return m.Kind == InboxSent
}

// UnmarshalJSON also reads the message id from lines an older kow wrote under larkMessageId.
func (m *InboxMessage) UnmarshalJSON(data []byte) error {
	type inboxMessage InboxMessage
	var line struct {
		inboxMessage
		OldExternalMessageID string `json:"larkMessageId"`
	}
	if err := json.Unmarshal(data, &line); err != nil {
		return err
	}
	*m = InboxMessage(line.inboxMessage)
	if m.ExternalMessageID == "" {
		m.ExternalMessageID = line.OldExternalMessageID
	}
	return nil
}
