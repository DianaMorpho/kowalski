package model

import (
	"cmp"
	"slices"
	"time"
)

const (
	SenderHuman   = "human"
	SenderBot     = "bot"
	SenderSession = "session"
	SenderSystem  = "system"

	NeedsDecide  = "decide"
	NeedsReview  = "review"
	NeedsOperate = "operate"
	NeedsTrack   = "track"
	NeedsInfo    = "info"
)

func IsNeeds(value string) bool {
	return slices.Contains([]string{NeedsDecide, NeedsReview, NeedsOperate, NeedsTrack, NeedsInfo}, value)
}

type Message struct {
	SessionID         string    `json:"sessionId"`
	ID                string    `json:"id"`
	Sender            string    `json:"sender"`
	At                time.Time `json:"at"`
	Text              string    `json:"text"`
	ExternalMessageID string    `json:"externalMessageId,omitempty"`
}

func (m *Message) Position() MessagePosition {
	return MessagePosition{At: m.At, SessionID: m.SessionID, MessageID: m.ID}
}

// MessagePosition orders messages by send time, then by session id and message id, so messages sent at the same time keep one order.
type MessagePosition struct {
	At        time.Time
	SessionID string
	MessageID string
}

func (p MessagePosition) Compare(other MessagePosition) int {
	return cmp.Or(p.At.Compare(other.At), cmp.Compare(p.SessionID, other.SessionID), cmp.Compare(p.MessageID, other.MessageID))
}

type HumanMessage struct {
	Message
	SenderOpenID string `json:"senderOpenId"`
}

type BotMessage struct {
	Message
	SenderOpenID string `json:"senderOpenId"`
}

type SessionMessage struct {
	Message
	MentionOpenIDs []string `json:"mentionOpenIds,omitempty"`
	MentionBack    bool     `json:"mentionBack"`
	ResponseKind   string   `json:"responseKind"`
	ContentFile    string   `json:"contentFile,omitempty"`
	Needs          string   `json:"needs,omitempty"`
	RaisedHand     bool     `json:"raisedHand,omitempty"`
}

type ReceivedMessage struct {
	Message
	SenderOpenID string
	SenderType   string
	OpensSession bool
}

// TakeRecordedSend takes what the session's hook read from the botmux send command, keeping botmux's id, time and response kind.
func (m *SessionMessage) TakeRecordedSend(recorded *SessionMessage) {
	m.Text = cmp.Or(recorded.Text, m.Text)
	m.MentionOpenIDs = recorded.MentionOpenIDs
	m.MentionBack = recorded.MentionBack
	m.ContentFile = recorded.ContentFile
	m.Needs = recorded.Needs
	m.RaisedHand = recorded.RaisedHand
}

type Transcript struct {
	Title                string            `json:"title"`
	HumanMessages        []*HumanMessage   `json:"humanMessages"`
	BotMessages          []*BotMessage     `json:"botMessages"`
	SessionMessages      []*SessionMessage `json:"sessionMessages"`
	SystemMessages       []*Message        `json:"systemMessages"`
	ExternalMessageIDMap map[string]string `json:"externalMessageIdMap"`
}

// AssignSession makes every message of the transcript one of the session.
func (t *Transcript) AssignSession(sessionID string) {
	for _, message := range t.HumanMessages {
		message.SessionID = sessionID
	}
	for _, message := range t.BotMessages {
		message.SessionID = sessionID
	}
	for _, message := range t.SessionMessages {
		message.SessionID = sessionID
	}
	for _, message := range t.SystemMessages {
		message.SessionID = sessionID
	}
}

// Count is how many messages the transcript holds.
func (t *Transcript) Count() int {
	return len(t.HumanMessages) + len(t.BotMessages) + len(t.SessionMessages) + len(t.SystemMessages)
}
