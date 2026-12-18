package model

import (
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type Direction struct {
	ID          int64
	Name        string
	Description string
	SessionIDs  []string
	// NotesFile is the slug of the direction's notes file in the notes vault, empty until Kowalski first writes it.
	NotesFile         string
	NotesCoveredUntil MessagePosition
	// ExternalRef ties the direction to an item outside Kowalski, such as a project in a tracker; empty ties it to
	// nothing.
	ExternalRef ExternalRef
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func NewDirection(name, description string) (*Direction, error) {
	if name == "" {
		return nil, ErrEmptyName
	}
	now := time.Now()
	return &Direction{
		Name:        name,
		Description: description,
		SessionIDs:  []string{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func (d *Direction) Rename(name string) error {
	if name == "" {
		return ErrEmptyName
	}
	d.Name = name
	d.UpdatedAt = time.Now()
	return nil
}

func (d *Direction) Describe(description string) {
	d.Description = description
	d.UpdatedAt = time.Now()
}

// Refer ties the direction to the item outside Kowalski, or to none with an empty ref.
func (d *Direction) Refer(ref ExternalRef) {
	d.ExternalRef = ref
	d.UpdatedAt = time.Now()
}

func (d *Direction) Assign(sessionIDs ...string) {
	d.SessionIDs = append(d.SessionIDs, sessionIDs...)
	slices.Sort(d.SessionIDs)
	d.SessionIDs = slices.Compact(d.SessionIDs)
	d.UpdatedAt = time.Now()
}

func (d *Direction) Unassign(sessionIDs ...string) {
	d.SessionIDs = slices.DeleteFunc(d.SessionIDs, func(id string) bool {
		return slices.Contains(sessionIDs, id)
	})
	d.UpdatedAt = time.Now()
}

type SessionMove struct {
	SessionID     string
	FromDirection string
}

type Assignment struct {
	Direction         *Direction
	MovedSessions     []*SessionMove
	ChangedDirections []*Direction
}

func MoveSessions(sessionIDs []string, from []*Direction, to *Direction) *Assignment {
	assignment := &Assignment{Direction: to, ChangedDirections: []*Direction{to}}
	for _, direction := range from {
		moved := xslices.Intersect(direction.SessionIDs, sessionIDs)
		if direction.ID == to.ID || len(moved) == 0 {
			continue
		}
		direction.Unassign(moved...)
		assignment.ChangedDirections = append(assignment.ChangedDirections, direction)
		assignment.MovedSessions = append(assignment.MovedSessions, xslices.Map(moved, func(id string) *SessionMove {
			return &SessionMove{SessionID: id, FromDirection: direction.Name}
		})...)
	}
	to.Assign(sessionIDs...)
	return assignment
}

func (d *Direction) NotesMessageQuery() *NotesMessageQuery {
	return &NotesMessageQuery{
		SessionIDs: d.SessionIDs,
		After:      d.NotesCoveredUntil,
		Limit:      notesItemLimit,
	}
}

// AssignNotesFile gives the direction the slug of its notes file, once.
func (d *Direction) AssignNotesFile(slug string) {
	if d.NotesFile != "" {
		return
	}
	d.NotesFile = slug
	d.UpdatedAt = time.Now()
}

// NotesCoverageAfter is how far the notes cover once they take in the messages.
func (d *Direction) NotesCoverageAfter(messages []*Message) MessagePosition {
	positions := xslices.Map(messages, (*Message).Position)
	isBefore := func(a, b MessagePosition) bool { return a.Compare(b) < 0 }
	if last, found := xslices.MaxBy(positions, isBefore); found && isBefore(d.NotesCoveredUntil, last) {
		return last
	}
	return d.NotesCoveredUntil
}

func (d *Direction) RecordNotesWritten(messages []*Message) {
	d.NotesCoveredUntil = d.NotesCoverageAfter(messages)
	d.UpdatedAt = time.Now()
}
