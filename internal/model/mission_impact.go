package model

import (
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// awayLongBound is how long the user must have been away from a session before its answer for the answer to count as
// one the user came back to.
const awayLongBound = 30 * time.Minute

// TriageEvent is what Kowalski did with one final message of a task's bot, recorded when it did it.
type TriageEvent struct {
	ThreadID    int64
	SessionID   string
	DirectionID int64
	MessageID   string
	Decision    TriageDecision
	UserAction  string
	Urgent      bool
	Forced      bool
	CreatedAt   time.Time
}

// NewTriageEvent records the verdict Kowalski carried out on the bot's message.
func NewTriageEvent(thread *ManagedThread, message *SessionMessage, verdict *TriageVerdict, now time.Time) *TriageEvent {
	return &TriageEvent{
		ThreadID:    thread.ID,
		SessionID:   message.SessionID,
		DirectionID: thread.DirectionID,
		MessageID:   message.ID,
		Decision:    verdict.Decision,
		UserAction:  verdict.UserAction,
		Urgent:      verdict.Urgent,
		Forced:      verdict.Forced,
		CreatedAt:   now,
	}
}

// RouteEvent is where Kowalski routed one task, recorded when it routed it.
type RouteEvent struct {
	DirectionID int64
	Action      RouteAction
	// TaskID is the earlier task that takes the task on, 0 for a new task.
	TaskID  int64
	BotName string
	// CacheWarm says the earlier task's session likely still had its prompt cache; false for a new task.
	CacheWarm bool
	CreatedAt time.Time
}

// NewRouteEvent records the route of a task of the direction, 0 for none.
func NewRouteEvent(route *BotRoute, directionID int64, now time.Time) *RouteEvent {
	event := &RouteEvent{DirectionID: directionID, Action: route.Action, CreatedAt: now}
	if route.Bot != nil {
		event.BotName = route.Bot.DisplayName()
	}
	if route.Task == nil {
		return event
	}
	event.TaskID = route.Task.ID
	if candidate, found := xslices.Find(route.Candidates, func(c *RouteCandidate) bool { return c.Task.ID == route.Task.ID }); found {
		event.CacheWarm = candidate.CacheWarm()
	}
	return event
}

// TimeSpan is the moments from Start up to End; a zero Start reaches back to the first moment.
type TimeSpan struct {
	Start time.Time
	End   time.Time
}

func (s TimeSpan) Contains(at time.Time) bool {
	return !at.Before(s.Start) && at.Before(s.End)
}

// IsEmpty says whether no moment falls in the span.
func (s TimeSpan) IsEmpty() bool {
	return !s.Start.Before(s.End)
}

// Span is the moments of the range.
func (r *WorklogRange) Span() TimeSpan {
	return TimeSpan{Start: r.Start(), End: r.End()}
}

// MissionImpact is what Kowalski did in the user's place over a range, from what it stored.
type MissionImpact struct {
	Leverage       LeverageImpact
	NoiseFilter    NoiseFilterImpact
	Deputy         DeputyImpact
	Decision       DecisionImpact
	MemoryAndCache MemoryImpact
}

// LeverageImpact is how long the agents ran for the user's time, over how many directions and sessions at once.
type LeverageImpact struct {
	EffortTotals
	ActiveSessions   int
	ActiveDirections int
}

// NoiseFilterImpact is how many of the AI messages Kowalski graded it kept off the user's queue as information only.
type NoiseFilterImpact struct {
	TotalGraded  int
	FilteredInfo int
}

// NewNoiseFilterImpact counts the grades by their needs.
func NewNoiseFilterImpact(gradeCounts map[string]int) NoiseFilterImpact {
	total := 0
	for _, count := range gradeCounts {
		total += count
	}
	return NoiseFilterImpact{TotalGraded: total, FilteredInfo: gradeCounts[NeedsInfo]}
}

// SurfacedItems are the graded messages that went to the queue.
func (n NoiseFilterImpact) SurfacedItems() int {
	return n.TotalGraded - n.FilteredInfo
}

func (n NoiseFilterImpact) FilterRate() float64 {
	return ratio(n.FilteredInfo, n.TotalGraded)
}

// DeputyImpact is how often Kowalski took a task's turn up without the user: answering the bot, sending its work back
// or marking it delivered, besides the turns it ignored and the ones it asked the user about.
type DeputyImpact struct {
	AutoAnswered     int
	PushedBack       int
	CompletedQuietly int
	Escalated        int
	Ignored          int
	// HistoricalFallbackUsed says the answers and push backs from before Kowalski recorded its triage were counted
	// from the messages it posted.
	HistoricalFallbackUsed bool
}

// NewDeputyImpact counts the recorded triage, and the answers and push backs Kowalski posted before it recorded any,
// by the kind of each message it posted.
func NewDeputyImpact(events []*TriageEvent, postedBefore map[SendKind]int) DeputyImpact {
	counts := xslices.CountValuesBy(events, func(event *TriageEvent) TriageDecision { return event.Decision })
	impact := DeputyImpact{
		AutoAnswered:     counts[TriageAutoAnswer] + postedBefore[SendAnswer],
		PushedBack:       counts[TriagePushBack] + postedBefore[SendPushback],
		CompletedQuietly: counts[TriageComplete],
		Escalated:        counts[TriageEscalate],
		Ignored:          counts[TriageIgnore],
	}
	impact.HistoricalFallbackUsed = postedBefore[SendAnswer]+postedBefore[SendPushback] > 0
	return impact
}

func (d DeputyImpact) TotalInterceptions() int {
	return d.AutoAnswered + d.PushedBack + d.CompletedQuietly
}

// HistoricalTriageSpan is the part of the span before Kowalski recorded its first triage, at firstEventAt, zero when
// it recorded none: there the messages Kowalski posted tell what it did.
func HistoricalTriageSpan(span TimeSpan, firstEventAt time.Time) TimeSpan {
	if !firstEventAt.IsZero() && firstEventAt.Before(span.End) {
		span.End = firstEventAt
	}
	return span
}

// DecisionItemDigest is what the worklog counts of a decision item.
type DecisionItemDigest struct {
	Status     string
	Urgent     bool
	UrgentSent bool
	Summarized bool
}

// DecisionImpact is how the user's decisions went: how many items came and were handled, how many reached the user
// in private, and how soon the user answered the sessions.
type DecisionImpact struct {
	TotalItems      int
	HandledItems    int
	SummarizedItems int
	// UrgentItems are the items that reached the user in private; the others waited quietly on the queue.
	UrgentItems         int
	MedianReplyDelay    time.Duration
	Answered            int
	AwayLongMedianDelay time.Duration
	AwayLongAnswered    int
}

// NewDecisionImpact counts the items and the delays of the handovers the user answered.
func NewDecisionImpact(items []*DecisionItemDigest, handovers []Handover) DecisionImpact {
	impact := DecisionImpact{
		TotalItems:      len(items),
		HandledItems:    xslices.CountBy(items, func(item *DecisionItemDigest) bool { return item.Status == DecisionItemHandled }),
		SummarizedItems: xslices.CountBy(items, func(item *DecisionItemDigest) bool { return item.Summarized }),
		UrgentItems:     xslices.CountBy(items, func(item *DecisionItemDigest) bool { return item.UrgentSent }),
	}
	answered := xslices.Filter(handovers, func(handover Handover) bool { return handover.Answered })
	awayLong := xslices.Filter(answered, func(handover Handover) bool { return handover.Away >= awayLongBound })
	impact.Answered, impact.MedianReplyDelay = len(answered), MedianDelay(answered)
	impact.AwayLongAnswered, impact.AwayLongMedianDelay = len(awayLong), MedianDelay(awayLong)
	return impact
}

func (d DecisionImpact) NonUrgentItems() int {
	return d.TotalItems - d.UrgentItems
}

// QuietRate is the share of the items that waited on the queue without a private message.
func (d DecisionImpact) QuietRate() float64 {
	return ratio(d.NonUrgentItems(), d.TotalItems)
}

// MemoryImpact is how much Kowalski kept and reused: the notes it rewrote and the comments it took in, the earlier
// sessions that took new tasks on, and the share of the input the prompt cache served.
type MemoryImpact struct {
	NotesUpdates     int
	ResolvedComments int
	TotalRoutes      int
	ReusedRoutes     int
	ReopenedRoutes   int
	CacheTokens      TokenCounts
}

// NewMemoryImpact counts the routes by action.
func NewMemoryImpact(notesUpdates, resolvedComments int, routes []*RouteEvent, cacheTokens TokenCounts) MemoryImpact {
	counts := xslices.CountValuesBy(routes, func(event *RouteEvent) RouteAction { return event.Action })
	return MemoryImpact{
		NotesUpdates:     notesUpdates,
		ResolvedComments: resolvedComments,
		TotalRoutes:      len(routes),
		ReusedRoutes:     counts[RouteReuseActive],
		ReopenedRoutes:   counts[RouteReopenClosed],
		CacheTokens:      cacheTokens,
	}
}

// RouteReuseRate is the share of the routes that went to an earlier task's session.
func (m MemoryImpact) RouteReuseRate() float64 {
	return ratio(m.ReusedRoutes+m.ReopenedRoutes, m.TotalRoutes)
}

func (m MemoryImpact) PromptCacheHitRate() float64 {
	return m.CacheTokens.CacheHitRate()
}

// Handovers are the session's answers that ended a turn, each with how long the user had been away and how soon the
// user prompted again, the user's prompts as IsUserPrompt tells them; a session another agent started has none.
func (s *EffortSession) Handovers() []Handover {
	if s.AgentSubSession {
		return nil
	}
	transcript := &Transcript{}
	for _, message := range s.Messages {
		switch {
		case s.IsUserPrompt(message):
			transcript.HumanMessages = append(transcript.HumanMessages, &HumanMessage{Message: Message{ID: message.ID, At: message.At}})
		case message.Sender == SenderSession && message.Final:
			transcript.SessionMessages = append(transcript.SessionMessages, &SessionMessage{Message: Message{ID: message.ID, At: message.At}, ResponseKind: responseKindFinal})
		}
	}
	return transcript.FindHandovers()
}

func ratio(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total)
}

// HandoversIn keeps the handovers of the span.
func HandoversIn(handovers []Handover, span TimeSpan) []Handover {
	return slices.DeleteFunc(slices.Clone(handovers), func(handover Handover) bool { return !span.Contains(handover.At) })
}
