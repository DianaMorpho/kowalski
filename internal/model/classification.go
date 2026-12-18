package model

import (
	"fmt"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	lastMessageCount      = 3
	lastMessageMaxLetters = 200
)

type ClassifiedDirection struct {
	Name        string
	Description string
	SessionIDs  []string
}

type Classification struct {
	Directions           []*ClassifiedDirection
	Unassigned           []string
	UnreachableBotAppIDs []string
}

func (c *Classification) KeepKnownSessions(knownIDs []string) {
	isKnown := func(id string) bool { return slices.Contains(knownIDs, id) }
	for _, direction := range c.Directions {
		direction.SessionIDs = xslices.Uniq(xslices.Filter(direction.SessionIDs, isKnown))
	}
	c.Unassigned = xslices.Uniq(xslices.Filter(c.Unassigned, isKnown))
}

func (c *Classification) DropEmptyDirections() {
	c.Directions = slices.DeleteFunc(c.Directions, func(d *ClassifiedDirection) bool {
		return d.Name == "" || len(d.SessionIDs) == 0
	})
}

func (c *Classification) Validate() error {
	for i, direction := range c.Directions {
		for _, later := range c.Directions[i+1:] {
			if shared := xslices.Intersect(direction.SessionIDs, later.SessionIDs); len(shared) > 0 {
				return fmt.Errorf("session %q is listed under %q and %q: %w", shared[0], direction.Name, later.Name, ErrSessionInTwoDirections)
			}
		}
	}
	return nil
}

type SessionSummary struct {
	ID             string
	Title          string
	LastActivityAt time.Time
	LastMessages   []string
}

func NewSessionSummary(session *Session, transcript *Transcript) *SessionSummary {
	messages := transcript.HumanMessages
	if len(messages) > lastMessageCount {
		messages = messages[len(messages)-lastMessageCount:]
	}
	return &SessionSummary{
		ID:             session.ID,
		Title:          transcript.Title,
		LastActivityAt: session.LastActivityAt,
		LastMessages: xslices.Map(messages, func(message *HumanMessage) string {
			return string(xslices.Take([]rune(message.Text), lastMessageMaxLetters))
		}),
	}
}
