package repo

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// ImpactEventRepo keeps what Kowalski did in the user's place: what it did with the messages of the tasks' bots, and
// where it routed tasks.
type ImpactEventRepo interface {
	SaveTriageEvent(ctx context.Context, event *model.TriageEvent) error

	SaveRouteEvent(ctx context.Context, event *model.RouteEvent) error

	// ListTriageEvents returns the events of the span, oldest first.
	ListTriageEvents(ctx context.Context, span model.TimeSpan) ([]*model.TriageEvent, error)

	// FirstTriageEventAt returns when the first event was recorded, zero before.
	FirstTriageEventAt(ctx context.Context) (time.Time, error)

	// ListRouteEvents returns the events of the span, oldest first.
	ListRouteEvents(ctx context.Context, span model.TimeSpan) ([]*model.RouteEvent, error)
}

// WorklogRepo reads what a worklog counts from what Kowalski stored.
type WorklogRepo interface {
	// ListWorkSessions returns the messages, sent before the span's end, of each session with a message in the span,
	// oldest first, each with only the start of its text.
	ListWorkSessions(ctx context.Context, span model.TimeSpan) (map[string][]*model.WorkMessage, error)

	// CountGrades counts the grades given in the span by their needs.
	CountGrades(ctx context.Context, span model.TimeSpan) (map[string]int, error)

	// CountPostedSends counts the messages of the kinds Kowalski posted to the tasks' bots in the span, by kind.
	CountPostedSends(ctx context.Context, span model.TimeSpan, kinds ...model.SendKind) (map[model.SendKind]int, error)

	// ListDecisionItems returns the items of the messages sent in the span.
	ListDecisionItems(ctx context.Context, span model.TimeSpan) ([]*model.DecisionItemDigest, error)

	// CountNotesUpdates counts the notes writes that went through on the range's days.
	CountNotesUpdates(ctx context.Context, r *model.WorklogRange) (int, error)

	// CountResolvedComments counts the comments on the notes resolved in the span.
	CountResolvedComments(ctx context.Context, span model.TimeSpan) (int, error)
}
