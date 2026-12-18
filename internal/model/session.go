package model

import (
	"regexp"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	TaskNeedsYou        = "needs_you"
	TaskReasonAttention = "attention"
)

var fullSessionIDRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsFullSessionID says whether id is a whole botmux session id, a UUID, rather than a prefix of one.
func IsFullSessionID(id string) bool {
	return fullSessionIDRegexp.MatchString(id)
}

type Task struct {
	Kind    string    `json:"kind"`
	Reason  string    `json:"reason,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	Summary string    `json:"summary,omitempty"`
	At      time.Time `json:"at,omitzero"`
}

type Session struct {
	ID            string `json:"id"`
	CLI           string `json:"cli"`
	BotAppID      string `json:"botAppId"`
	BotName       string `json:"botName"`
	ChatID        string `json:"chatId"`
	ChatType      string `json:"chatType"`
	ThreadID      string `json:"threadId,omitempty"`
	RootMessageID string `json:"rootMessageId,omitempty"`
	// HeadlessID is botmux's id of a session that runs without a chat, empty for a chat session.
	HeadlessID string `json:"headlessId,omitempty"`
	// StartedInKowalski is set on a headless session the user started from the dashboard.
	StartedInKowalski bool      `json:"startedInKowalski,omitempty"`
	Title             string    `json:"title,omitempty"`
	Link              string    `json:"link,omitempty"`
	WorkingDirectory  string    `json:"workingDirectory"`
	Liveness          string    `json:"liveness"`
	Closed            bool      `json:"closed"`
	LastActivityAt    time.Time `json:"lastActivityAt"`
	Task              Task      `json:"task"`
	TranscriptPath    string    `json:"transcriptPath"`
	// SpawnedAt is when botmux started the session; zero when botmux does not say.
	SpawnedAt time.Time `json:"-"`
	// TokenUsage is what botmux counts the session used since it began; nil when botmux counts nothing for it.
	TokenUsage *SessionTokenUsage `json:"-"`
	// NodeID is the kow node whose machine runs the session, empty for a session of this machine.
	NodeID string `json:"nodeId,omitempty"`
	// LastInput is botmux's preview of the last message that came into the session; nil when botmux shows none.
	LastInput *SessionInput `json:"-"`
}

// IsAgentSubSession says whether the session is a headless session the user did not start from Kowalski: another agent
// started it through botmux for its own work, so Kowalski neither reads it nor puts it on the user's queue.
func (s *Session) IsAgentSubSession() bool {
	return s.HeadlessID != "" && !s.StartedInKowalski
}

// MarkStartedInKowalski returns the sessions with the ones of startedIDs marked as started from the dashboard. It marks
// copies, so sessions a cache hands to several callers stay as they are.
func MarkStartedInKowalski(sessions []*Session, startedIDs []string) []*Session {
	return xslices.Map(sessions, func(session *Session) *Session {
		if session.StartedInKowalski || !slices.Contains(startedIDs, session.ID) {
			return session
		}
		marked := *session
		marked.StartedInKowalski = true
		return &marked
	})
}

func (s *Session) RaisedHandAt() time.Time {
	if s.Task.Kind == TaskNeedsYou && s.Task.Reason == TaskReasonAttention {
		return s.Task.At
	}
	return time.Time{}
}
