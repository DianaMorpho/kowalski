package model

import (
	"cmp"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type SessionState string

const (
	SessionWorking  SessionState = "working"
	SessionNeedsYou SessionState = "needs_you"
	SessionIdle     SessionState = "idle"
	SessionClosed   SessionState = "closed"
	// SessionUnknown is a session botmux did not list, which Kowalski knows only from the messages it read.
	SessionUnknown SessionState = "unknown"

	taskKindWorking = "working"
	taskKindClosed  = "closed"

	sessionMessagesDefault = 40
	sessionMessagesMax     = 200
)

func (s *Session) State() SessionState {
	switch {
	case s.Closed || s.Task.Kind == taskKindClosed:
		return SessionClosed
	case s.Task.Kind == TaskNeedsYou:
		return SessionNeedsYou
	case s.Task.Kind == taskKindWorking:
		return SessionWorking
	default:
		return SessionIdle
	}
}

// KnownSession is a session Kowalski has read messages of.
type KnownSession struct {
	ID       string
	Title    string
	SyncedAt time.Time
}

type SessionBoardEntry struct {
	ID    string
	Title string
	// Session is nil when botmux did not list the session.
	Session *Session
	// Direction is nil when the session is in no direction.
	Direction    *Direction
	PendingItems int
	UrgentItems  int
	SyncedAt     time.Time
}

func (e *SessionBoardEntry) State() SessionState {
	if e.Session == nil {
		return SessionUnknown
	}
	return e.Session.State()
}

func (e *SessionBoardEntry) LastActivityAt() time.Time {
	if e.Session != nil && !e.Session.LastActivityAt.IsZero() {
		return e.Session.LastActivityAt
	}
	return e.SyncedAt
}

// SessionBoard is the sessions the dashboard shows: the ones botmux lists, then the ones it does not list but that are
// in a direction or have pending items; when botmux could not list them, every session Kowalski knows.
type SessionBoard struct {
	Entries              []*SessionBoardEntry
	UnreachableBotAppIDs []string
	SessionsErr          error
}

type SessionBoardSources struct {
	Sessions             []*Session
	UnreachableBotAppIDs []string
	SessionsErr          error
	Known                []*KnownSession
	Directions           []*Direction
	PendingItems         []*DecisionItem
}

func NewSessionBoard(sources *SessionBoardSources) *SessionBoard {
	knownMap := xslices.ToMap(sources.Known, func(known *KnownSession) (string, *KnownSession) { return known.ID, known })
	directionMap := map[string]*Direction{}
	for _, direction := range sources.Directions {
		for _, id := range direction.SessionIDs {
			directionMap[id] = direction
		}
	}
	itemsMap := xslices.GroupBy(sources.PendingItems, func(item *DecisionItem) string { return item.SessionID })
	newEntry := func(id string, session *Session) *SessionBoardEntry {
		entry := &SessionBoardEntry{
			ID:           id,
			Session:      session,
			Direction:    directionMap[id],
			PendingItems: len(itemsMap[id]),
			UrgentItems:  xslices.CountBy(itemsMap[id], func(item *DecisionItem) bool { return item.Urgent }),
		}
		if known, found := knownMap[id]; found {
			entry.Title, entry.SyncedAt = known.Title, known.SyncedAt
		}
		if session != nil {
			entry.Title = cmp.Or(entry.Title, session.Title)
		}
		return entry
	}
	board := &SessionBoard{UnreachableBotAppIDs: sources.UnreachableBotAppIDs, SessionsErr: sources.SessionsErr}
	listed := map[string]bool{}
	for _, session := range sources.Sessions {
		listed[session.ID] = true
		board.Entries = append(board.Entries, newEntry(session.ID, session))
	}
	for _, known := range sources.Known {
		tracked := directionMap[known.ID] != nil || len(itemsMap[known.ID]) > 0
		if !listed[known.ID] && (sources.SessionsErr != nil || tracked) {
			board.Entries = append(board.Entries, newEntry(known.ID, nil))
		}
	}
	slices.SortStableFunc(board.Entries, func(a, b *SessionBoardEntry) int {
		aClosed, bClosed := a.State() == SessionClosed, b.State() == SessionClosed
		if aClosed != bClosed {
			if aClosed {
				return 1
			}
			return -1
		}
		return b.LastActivityAt().Compare(a.LastActivityAt())
	})
	if board.Entries == nil {
		board.Entries = []*SessionBoardEntry{}
	}
	return board
}

// MessageWindow picks the messages of one session the dashboard shows: the newest ones, or those around one message.
type MessageWindow struct {
	SessionID string
	// AroundMessageID is the message to show with the messages before and after it; empty for the newest messages.
	AroundMessageID string
	Before          int
	After           int
}

// NewMessageWindow shows up to limit messages: the newest ones, or the message with about as many before it as after it.
func NewMessageWindow(sessionID, aroundMessageID string, limit int) *MessageWindow {
	if limit <= 0 {
		limit = sessionMessagesDefault
	}
	limit = min(limit, sessionMessagesMax)
	if aroundMessageID == "" {
		return &MessageWindow{SessionID: sessionID, Before: limit}
	}
	before := (limit - 1) / 2
	return &MessageWindow{SessionID: sessionID, AroundMessageID: aroundMessageID, Before: before, After: limit - 1 - before}
}

type SessionMessages struct {
	SessionID string
	Title     string
	// TargetID is the message the window is around; empty for the newest messages.
	TargetID string
	Messages []*Message
}
