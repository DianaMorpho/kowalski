package model

import (
	"fmt"
	"slices"
	"strings"
)

const (
	QueueGroupUrgent = "urgent"

	queueStatusDone = "done"
	queueStatusAll  = "all"
)

// QueueGroups are the groups the decision queue shows, in order: urgent items first, whatever they need, then the
// others by what they need from the user.
func QueueGroups() []string {
	return append([]string{QueueGroupUrgent}, DecisionItemNeeds()...)
}

// QueueQuery picks the decision items the dashboard shows.
type QueueQuery struct {
	Statuses []string
	// Group is one of QueueGroups, empty for all of them.
	Group string
	// Direction is the name of the direction whose sessions' items to show, empty for all directions.
	Direction string
	// Unassigned shows only the items of sessions in no direction.
	Unassigned bool
	// Text is what the headline, the summary, the message, the session title or the direction must contain.
	Text string
}

// NewQueueQuery reads the status filter as pending (the default), handled, closed, done for handled and closed, or all.
func NewQueueQuery(status, group, direction string, unassigned bool, text string) (*QueueQuery, error) {
	statuses, err := queueStatuses(status)
	if err != nil {
		return nil, err
	}
	if group != "" && !slices.Contains(QueueGroups(), group) {
		return nil, fmt.Errorf("%w: group %q", ErrUnknownFilter, group)
	}
	return &QueueQuery{
		Statuses:   statuses,
		Group:      group,
		Direction:  strings.TrimSpace(direction),
		Unassigned: unassigned,
		Text:       strings.TrimSpace(text),
	}, nil
}

func queueStatuses(status string) ([]string, error) {
	switch status {
	case "", DecisionItemPending:
		return []string{DecisionItemPending}, nil
	case DecisionItemHandled, DecisionItemClosed:
		return []string{status}, nil
	case queueStatusDone:
		return []string{DecisionItemHandled, DecisionItemClosed}, nil
	case queueStatusAll:
		return []string{DecisionItemPending, DecisionItemHandled, DecisionItemClosed}, nil
	default:
		return nil, fmt.Errorf("%w: status %q", ErrUnknownFilter, status)
	}
}

// QueueEntry is a decision item with what the queue shows about it.
type QueueEntry struct {
	Item         *DecisionItem
	MessageText  string
	SessionTitle string
	// Session is nil when botmux did not list the session.
	Session *Session
	// Direction is nil when the session is in no direction.
	Direction   *Direction
	ObsidianURL string
	// Task is the open task the session runs, nil for a session the user runs.
	Task *ManagedThread
}

func (e *QueueEntry) Group() string {
	if e.Item.Urgent {
		return QueueGroupUrgent
	}
	return e.Item.Needs
}

func (e *QueueEntry) Headline() string {
	return e.Item.Headline(e.MessageText)
}

func (e *QueueEntry) ReplyChannel() ReplyChannel {
	if e.Task != nil && e.Task.IsOpen() {
		return ManagedThreadReplyChannel()
	}
	return ReplyChannelOf(e.Session)
}

func (e *QueueEntry) DirectionName() string {
	if e.Direction == nil {
		return ""
	}
	return e.Direction.Name
}

func (e *QueueEntry) matchesStatus(query *QueueQuery) bool {
	return slices.Contains(query.Statuses, e.Item.Status)
}

func (e *QueueEntry) matchesGroup(query *QueueQuery) bool {
	return query.Group == "" || e.Group() == query.Group
}

func (e *QueueEntry) matchesDirection(query *QueueQuery) bool {
	switch {
	case query.Unassigned:
		return e.Direction == nil
	case query.Direction != "":
		return e.DirectionName() == query.Direction
	default:
		return true
	}
}

func (e *QueueEntry) matchesText(query *QueueQuery) bool {
	if query.Text == "" {
		return true
	}
	fields := []string{e.Headline(), e.MessageText, e.SessionTitle, e.DirectionName(), e.Item.SessionID}
	if e.Item.Summary != nil {
		fields = append(fields, e.Item.Summary.Text())
	}
	text := strings.ToLower(query.Text)
	return slices.ContainsFunc(fields, func(field string) bool { return strings.Contains(strings.ToLower(field), text) })
}

// DecisionQueue is what the dashboard shows of the decision items: the items the query picks, and how many items each
// group and each direction would show, so the filters can show their counts.
type DecisionQueue struct {
	Entries []*QueueEntry
	// GroupCounts counts the entries the query picks when it does not filter by group.
	GroupCounts map[string]int
	// DirectionCounts counts by direction name the entries the query picks when it does not filter by direction; the
	// empty name counts the entries of sessions in no direction.
	DirectionCounts map[string]int
	// SessionsErr says why the entries have no botmux session, when botmux could not list them.
	SessionsErr error
}

func NewDecisionQueue(entries []*QueueEntry, query *QueueQuery) *DecisionQueue {
	queue := &DecisionQueue{Entries: []*QueueEntry{}, GroupCounts: map[string]int{}, DirectionCounts: map[string]int{}}
	for _, entry := range entries {
		if !entry.matchesStatus(query) || !entry.matchesText(query) {
			continue
		}
		if entry.matchesDirection(query) {
			queue.GroupCounts[entry.Group()]++
		}
		if entry.matchesGroup(query) {
			queue.DirectionCounts[entry.DirectionName()]++
		}
		if entry.matchesDirection(query) && entry.matchesGroup(query) {
			queue.Entries = append(queue.Entries, entry)
		}
	}
	return queue
}
