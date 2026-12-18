package model

import "time"

type EventType string

const (
	EventQueueUpdated     EventType = "queue.updated"
	EventNotesUpdated     EventType = "notes.updated"
	EventDirectionUpdated EventType = "direction.updated"
	EventRoundFinished    EventType = "round.finished"
	EventUrgentRaised     EventType = "urgent.raised"
	EventTasksUpdated     EventType = "tasks.updated"
)

// Event tells the dashboard that something it shows changed; the dashboard reads the new state itself.
type Event struct {
	Type EventType
	At   time.Time
	// Direction is the direction a notes or direction event is about; empty when it is about all of them.
	Direction string
	// Round is the kind of round a round event is about.
	Round RoundKind
	// Count is how many urgent items an urgent event told the user about.
	Count int
}

func NewEvent(eventType EventType) *Event {
	return &Event{Type: eventType, At: time.Now()}
}

func NewDirectionEvent(eventType EventType, direction string) *Event {
	event := NewEvent(eventType)
	event.Direction = direction
	return event
}

func NewRoundFinishedEvent(report *RoundReport) *Event {
	event := NewEvent(EventRoundFinished)
	event.Round = report.Kind
	return event
}

func NewUrgentRaisedEvent(count int) *Event {
	event := NewEvent(EventUrgentRaised)
	event.Count = count
	return event
}
