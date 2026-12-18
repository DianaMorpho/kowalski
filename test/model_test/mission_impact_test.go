package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestNoiseFilterImpact covers:
// - when Kowalski graded messages, the info ones count as filtered and the rest as surfaced
// - when Kowalski graded nothing, the filter rate is 0
func TestNoiseFilterImpact(t *testing.T) {
	t.Run("when Kowalski graded messages, the info ones count as filtered and the rest as surfaced", func(t *testing.T) {
		impact := model.NewNoiseFilterImpact(map[string]int{model.NeedsInfo: 6, model.NeedsDecide: 1, model.NeedsReview: 1})

		assert.Equal(t, 8, impact.TotalGraded)
		assert.Equal(t, 6, impact.FilteredInfo)
		assert.Equal(t, 2, impact.SurfacedItems())
		assert.InDelta(t, 0.75, impact.FilterRate(), 1e-9)
	})
	t.Run("when Kowalski graded nothing, the filter rate is 0", func(t *testing.T) {
		assert.Zero(t, model.NewNoiseFilterImpact(nil).FilterRate())
	})
}

// TestDeputyImpact covers:
// - when Kowalski recorded its triage, the decisions count by kind and the answers, push backs and deliveries add up to the interceptions
// - when the range reaches before the first recorded triage, the answers and push backs Kowalski posted then add to the recorded ones, marked as counted from the messages
// - when the span reaches past the first recorded triage, only the part before it is read from the messages, so no turn counts twice
// - when Kowalski recorded no triage at all, the whole span is read from the messages
func TestDeputyImpact(t *testing.T) {
	events := []*model.TriageEvent{
		{Decision: model.TriageAutoAnswer}, {Decision: model.TriageAutoAnswer}, {Decision: model.TriagePushBack},
		{Decision: model.TriageComplete}, {Decision: model.TriageEscalate}, {Decision: model.TriageIgnore},
	}
	span := model.TimeSpan{Start: workAt(14, 0, 0), End: workAt(17, 0, 0)}
	t.Run("when Kowalski recorded its triage, the decisions count by kind and the answers, push backs and deliveries add up to the interceptions", func(t *testing.T) {
		impact := model.NewDeputyImpact(events, nil)

		assert.Equal(t, model.DeputyImpact{AutoAnswered: 2, PushedBack: 1, CompletedQuietly: 1, Escalated: 1, Ignored: 1}, impact)
		assert.Equal(t, 4, impact.TotalInterceptions())
	})
	t.Run("when the range reaches before the first recorded triage, the answers and push backs Kowalski posted then add to the recorded ones, marked as counted from the messages", func(t *testing.T) {
		impact := model.NewDeputyImpact(events, map[model.SendKind]int{model.SendAnswer: 3, model.SendPushback: 1})

		assert.Equal(t, 5, impact.AutoAnswered)
		assert.Equal(t, 2, impact.PushedBack)
		assert.True(t, impact.HistoricalFallbackUsed)
	})
	t.Run("when the span reaches past the first recorded triage, only the part before it is read from the messages, so no turn counts twice", func(t *testing.T) {
		firstEventAt := workAt(15, 12, 0)

		historical := model.HistoricalTriageSpan(span, firstEventAt)
		later := model.HistoricalTriageSpan(span, workAt(13, 0, 0))

		assert.Equal(t, model.TimeSpan{Start: span.Start, End: firstEventAt}, historical)
		assert.False(t, historical.Contains(firstEventAt))
		assert.True(t, later.IsEmpty(), "the triage was recorded before the span began")
	})
	t.Run("when Kowalski recorded no triage at all, the whole span is read from the messages", func(t *testing.T) {
		assert.Equal(t, span, model.HistoricalTriageSpan(span, time.Time{}))
	})
}

// TestDecisionImpact covers:
// - when items came in, they count as handled, summarized and urgent, and the ones that never reached the user in private count as quiet
// - when the user answered the sessions, the median delay is over the answered handovers, and the long-away median over those the user had left for 30 minutes or more
// - when nothing came in, every rate is 0
func TestDecisionImpact(t *testing.T) {
	t.Run("when items came in, they count as handled, summarized and urgent, and the ones that never reached the user in private count as quiet", func(t *testing.T) {
		impact := model.NewDecisionImpact([]*model.DecisionItemDigest{
			{Status: model.DecisionItemHandled, Summarized: true},
			{Status: model.DecisionItemHandled, Urgent: true, UrgentSent: true},
			{Status: model.DecisionItemPending, Urgent: true},
			{Status: model.DecisionItemClosed, Summarized: true},
		}, nil)

		assert.Equal(t, 4, impact.TotalItems)
		assert.Equal(t, 2, impact.HandledItems)
		assert.Equal(t, 2, impact.SummarizedItems)
		assert.Equal(t, 1, impact.UrgentItems, "only an item that reached the user in private")
		assert.Equal(t, 3, impact.NonUrgentItems())
		assert.InDelta(t, 0.75, impact.QuietRate(), 1e-9)
	})
	t.Run("when the user answered the sessions, the median delay is over the answered handovers, and the long-away median over those the user had left for 30 minutes or more", func(t *testing.T) {
		impact := model.NewDecisionImpact(nil, []model.Handover{
			{Away: time.Minute, Delay: 2 * time.Minute, Answered: true},
			{Away: 10 * time.Minute, Delay: 4 * time.Minute, Answered: true},
			{Away: 30 * time.Minute, Delay: 20 * time.Minute, Answered: true},
			{Away: 3 * time.Hour, Delay: 40 * time.Minute, Answered: true},
			{Away: 5 * time.Hour},
		})

		assert.Equal(t, 4, impact.Answered)
		assert.Equal(t, 4*time.Minute, impact.MedianReplyDelay)
		assert.Equal(t, 2, impact.AwayLongAnswered)
		assert.Equal(t, 20*time.Minute, impact.AwayLongMedianDelay)
	})
	t.Run("when nothing came in, every rate is 0", func(t *testing.T) {
		impact := model.NewDecisionImpact(nil, nil)

		assert.Zero(t, impact.QuietRate())
		assert.Zero(t, impact.MedianReplyDelay)
	})
}

// TestMemoryImpact covers:
// - when tasks were routed, the routes to an open or a closed earlier task count as reused
// - when the sessions read from the prompt cache, the hit rate is the cache reads over all the input
func TestMemoryImpact(t *testing.T) {
	t.Run("when tasks were routed, the routes to an open or a closed earlier task count as reused", func(t *testing.T) {
		impact := model.NewMemoryImpact(3, 2, []*model.RouteEvent{
			{Action: model.RouteReuseActive}, {Action: model.RouteReopenClosed}, {Action: model.RouteNewTask}, {Action: model.RouteNewTask},
		}, model.TokenCounts{})

		assert.Equal(t, 3, impact.NotesUpdates)
		assert.Equal(t, 2, impact.ResolvedComments)
		assert.Equal(t, 4, impact.TotalRoutes)
		assert.Equal(t, 1, impact.ReusedRoutes)
		assert.Equal(t, 1, impact.ReopenedRoutes)
		assert.InDelta(t, 0.5, impact.RouteReuseRate(), 1e-9)
	})
	t.Run("when the sessions read from the prompt cache, the hit rate is the cache reads over all the input", func(t *testing.T) {
		impact := model.NewMemoryImpact(0, 0, nil, model.TokenCounts{Input: 10, CacheRead: 80, CacheCreate: 10, Output: 500})

		assert.InDelta(t, 0.8, impact.PromptCacheHitRate(), 1e-9)
		assert.Zero(t, impact.RouteReuseRate())
	})
}

// TestImpactEvents covers:
// - when Kowalski carries a verdict out, the triage event keeps the task, the message, the decision and what it asked of the user
// - when a task goes to an earlier task, the route event keeps whether that task's session cache was warm, and a new task never counts as warm
func TestImpactEvents(t *testing.T) {
	now := workAt(16, 10, 0)
	t.Run("when Kowalski carries a verdict out, the triage event keeps the task, the message, the decision and what it asked of the user", func(t *testing.T) {
		thread := &model.ManagedThread{ID: 4, DirectionID: 2}
		message := &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m9"}}
		verdict := &model.TriageVerdict{Decision: model.TriageEscalate, UserAction: model.NeedsReview, Urgent: true, Forced: true}

		event := model.NewTriageEvent(thread, message, verdict, now)

		assert.Equal(t, &model.TriageEvent{
			ThreadID: 4, SessionID: "s1", DirectionID: 2, MessageID: "m9", Decision: model.TriageEscalate,
			UserAction: model.NeedsReview, Urgent: true, Forced: true, CreatedAt: now,
		}, event)
	})
	t.Run("when a task goes to an earlier task, the route event keeps whether that task's session cache was warm, and a new task never counts as warm", func(t *testing.T) {
		warm := &model.ManagedThread{ID: 5}
		cold := &model.ManagedThread{ID: 6}
		candidates := []*model.RouteCandidate{{Task: warm, Idle: 10 * time.Minute}, {Task: cold, Idle: 2 * time.Hour}}
		bot := &model.BotProfile{BotAppID: "app", Name: "Builder"}

		reused := model.NewRouteEvent(&model.BotRoute{Action: model.RouteReuseActive, Task: warm, Bot: bot, Candidates: candidates}, 2, now)
		reopened := model.NewRouteEvent(&model.BotRoute{Action: model.RouteReopenClosed, Task: cold, Bot: bot, Candidates: candidates}, 2, now)
		created := model.NewRouteEvent(&model.BotRoute{Action: model.RouteNewTask, Bot: bot, Candidates: candidates}, 2, now)

		assert.Equal(t, &model.RouteEvent{DirectionID: 2, Action: model.RouteReuseActive, TaskID: 5, BotName: "Builder", CacheWarm: true, CreatedAt: now}, reused)
		assert.False(t, reopened.CacheWarm)
		assert.Equal(t, int64(6), reopened.TaskID)
		assert.Zero(t, created.TaskID)
		assert.False(t, created.CacheWarm)
	})
}

// TestEffortSessionHandovers covers:
// - when the session ends a turn and the user prompts again, the handover counts how long the user was away and how soon the user answered
// - when another agent started the session, it hands nothing over to the user
func TestEffortSessionHandovers(t *testing.T) {
	messages := []*model.WorkMessage{
		workMessage("m1", model.SenderHuman, workAt(16, 9, 0)),
		{ID: "m2", Sender: model.SenderSession, At: workAt(16, 9, 5)},
		workMessage("m3", model.SenderSession, workAt(16, 9, 40)),
		workMessage("m4", model.SenderHuman, workAt(16, 9, 52)),
	}
	t.Run("when the session ends a turn and the user prompts again, the handover counts how long the user was away and how soon the user answered", func(t *testing.T) {
		handovers := (&model.EffortSession{SessionID: "s1", Messages: messages}).Handovers()

		require.Len(t, handovers, 1, "a progress message hands nothing over")
		assert.Equal(t, 40*time.Minute, handovers[0].Away)
		assert.Equal(t, 12*time.Minute, handovers[0].Delay)
		assert.True(t, handovers[0].Answered)
	})
	t.Run("when another agent started the session, it hands nothing over to the user", func(t *testing.T) {
		assert.Empty(t, (&model.EffortSession{SessionID: "s1", AgentSubSession: true, Messages: messages}).Handovers())
	})
}

// TestParseExternalRef covers:
// - when the ref is a tracker id or an http or https link, it is kept trimmed, and only the link opens
// - when the ref is empty or blank, it clears the ref
// - when the ref is a link of another scheme, has no host, holds a line break or is too long, it is refused
func TestParseExternalRef(t *testing.T) {
	t.Run("when the ref is a tracker id or an http or https link, it is kept trimmed, and only the link opens", func(t *testing.T) {
		id, err := model.ParseExternalRef("  PROJ-123 ")
		require.NoError(t, err)
		link, err := model.ParseExternalRef("https://tracker.example/browse/PROJ-123?focus=1")
		require.NoError(t, err)

		assert.Equal(t, model.ExternalRef("PROJ-123"), id)
		assert.False(t, id.IsLink())
		assert.True(t, link.IsLink())
	})
	t.Run("when the ref is empty or blank, it clears the ref", func(t *testing.T) {
		ref, err := model.ParseExternalRef("   ")

		require.NoError(t, err)
		assert.Empty(t, ref)
	})
	t.Run("when the ref is a link of another scheme, has no host, holds a line break or is too long, it is refused", func(t *testing.T) {
		for _, text := range []string{"ftp://files.example/x", "https://", "PROJ-1\nPROJ-2", "https://a.example/x y", strings.Repeat("a", 513)} {
			_, err := model.ParseExternalRef(text)
			assert.ErrorIs(t, err, model.ErrBadExternalRef, "%q", text)
		}
	})
}

// TestSendKindOf covers:
// - when a message starts with the mark of a kind Kowalski writes, the kind is read back
// - when a message starts with no mark, no kind is read
func TestSendKindOf(t *testing.T) {
	t.Run("when a message starts with the mark of a kind Kowalski writes, the kind is read back", func(t *testing.T) {
		for _, kind := range model.SendKinds() {
			read, marked := model.SendKindOf(kind.Message("text"))
			assert.True(t, marked, kind)
			assert.Equal(t, kind, read)
		}
	})
	t.Run("when a message starts with no mark, no kind is read", func(t *testing.T) {
		_, marked := model.SendKindOf("plain text")
		assert.False(t, marked)
	})
}
