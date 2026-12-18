package model

import (
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	ConfidenceHigh = "high"
	ConfidenceLow  = "low"

	unassignedMessageMaxLetters = 300
)

// ClassifyCursor is the newest message of a session that kow had read when it last tried to put the session in a direction.
type ClassifyCursor struct {
	SessionID string
	SeenUntil MessagePosition
	TriedAt   time.Time
}

// UnassignedSession is an open session in no direction, with its title and its newest messages, oldest first.
type UnassignedSession struct {
	ID       string
	Title    string
	Messages []*Message
}

// ListUnassignedOpenSessions leaves out agent sub-sessions, which Kowalski does not read.
func ListUnassignedOpenSessions(sessions []*Session, directions []*Direction) []*Session {
	assigned := xslices.FlatMap(directions, func(d *Direction) []string { return d.SessionIDs })
	return xslices.Filter(sessions, func(s *Session) bool {
		return !s.Closed && !s.IsAgentSubSession() && !slices.Contains(assigned, s.ID)
	})
}

func (s *UnassignedSession) IsBlank() bool {
	return strings.TrimSpace(s.Title) == "" && len(s.Messages) == 0
}

// HasNewsSince says whether the session has a message the cursor has not seen; a session kow never tried has a nil cursor.
func (s *UnassignedSession) HasNewsSince(cursor *ClassifyCursor) bool {
	if cursor == nil {
		return true
	}
	newest, found := xslices.Last(s.Messages)
	return found && newest.Position().Compare(cursor.SeenUntil) > 0
}

func (s *UnassignedSession) Cursor() *ClassifyCursor {
	cursor := &ClassifyCursor{SessionID: s.ID, TriedAt: time.Now()}
	if newest, found := xslices.Last(s.Messages); found {
		cursor.SeenUntil = newest.Position()
	}
	return cursor
}

// MessageLines gives each message as one line that starts with its sender, cut to a few hundred letters.
func (s *UnassignedSession) MessageLines() []string {
	return xslices.Map(s.Messages, func(m *Message) string {
		return "[" + m.Sender + "] " + string(xslices.Take([]rune(m.Text), unassignedMessageMaxLetters))
	})
}

// DirectionMatch is where the LLM puts one unassigned session; DirectionName is empty when no direction fits.
type DirectionMatch struct {
	Session       *UnassignedSession
	DirectionName string
	Confidence    string
	Reason        string
	Assigned      bool
}

func (m *DirectionMatch) ShouldAssign() bool {
	return m.DirectionName != "" && m.Confidence == ConfidenceHigh
}

type AutoClassification struct {
	Matches              []*DirectionMatch
	UnreachableBotAppIDs []string
}

func (c *AutoClassification) AssignedCount() int {
	return xslices.CountBy(c.Matches, func(m *DirectionMatch) bool { return m.Assigned })
}
