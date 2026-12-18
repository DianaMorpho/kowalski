package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

var worklogZone = time.FixedZone("UTC+8", 8*60*60)

func workAt(day int, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, worklogZone)
}

func workMessage(id, sender string, at time.Time) *model.WorkMessage {
	return &model.WorkMessage{ID: id, Sender: sender, At: at, Final: sender == model.SenderSession}
}

func effortByDay(efforts []*model.SessionDayEffort) map[string]model.EffortTotals {
	byDay := map[string]model.EffortTotals{}
	for _, effort := range efforts {
		byDay[effort.Day] = effort.EffortTotals
	}
	return byDay
}

// TestEstimateEffort covers:
// - when the user prompts a session for the first time, the prompt costs the user five minutes and counts one interaction
// - when the user prompts again after the session answered, the prompt costs the time since the answer, at most ten minutes
// - when the user prompts again before the session answered, the prompt costs the time since the prompt before, at most two minutes
// - when the session answers, it runs from the message it got to its last answer, each step at most thirty minutes
// - when another agent started the session, its prompts cost the user nothing and count no interaction, while the agent's time still counts
// - when a bot passes the user's reply on to a task's session, the reply counts as the user's prompt, and Kowalski's own answers and push backs do not
// - when the work runs past midnight, each prompt and each answer count on their own local day, and the first prompt costs five minutes only once
func TestEstimateEffort(t *testing.T) {
	t.Run("when the user prompts a session for the first time, the prompt costs the user five minutes and counts one interaction", func(t *testing.T) {
		session := &model.EffortSession{SessionID: "s1", Messages: []*model.WorkMessage{workMessage("m1", model.SenderHuman, workAt(16, 9, 0))}}

		efforts := model.EstimateEffort(session, worklogZone)

		require.Len(t, efforts, 1)
		assert.Equal(t, "2026-12-16", efforts[0].Day)
		assert.Equal(t, model.EffortTotals{User: 5 * time.Minute, Interactions: 1}, efforts[0].EffortTotals)
		assert.Equal(t, model.EffortEstimated, efforts[0].Source)
	})
	t.Run("when the user prompts again after the session answered, the prompt costs the time since the answer, at most ten minutes", func(t *testing.T) {
		session := &model.EffortSession{SessionID: "s1", Messages: []*model.WorkMessage{
			workMessage("m1", model.SenderHuman, workAt(16, 9, 0)),
			workMessage("m2", model.SenderSession, workAt(16, 9, 4)),
			workMessage("m3", model.SenderHuman, workAt(16, 9, 7)),
			workMessage("m4", model.SenderSession, workAt(16, 9, 8)),
			workMessage("m5", model.SenderHuman, workAt(16, 11, 0)),
		}}

		efforts := model.EstimateEffort(session, worklogZone)

		require.Len(t, efforts, 1)
		assert.Equal(t, 5*time.Minute+3*time.Minute+10*time.Minute, efforts[0].User)
		assert.Equal(t, 3, efforts[0].Interactions)
	})
	t.Run("when the user prompts again before the session answered, the prompt costs the time since the prompt before, at most two minutes", func(t *testing.T) {
		session := &model.EffortSession{SessionID: "s1", Messages: []*model.WorkMessage{
			workMessage("m1", model.SenderHuman, workAt(16, 9, 0)),
			workMessage("m2", model.SenderHuman, workAt(16, 9, 1)),
			workMessage("m3", model.SenderHuman, workAt(16, 9, 30)),
		}}

		efforts := model.EstimateEffort(session, worklogZone)

		require.Len(t, efforts, 1)
		assert.Equal(t, 5*time.Minute+time.Minute+2*time.Minute, efforts[0].User)
		assert.Equal(t, 3, efforts[0].Interactions)
	})
	t.Run("when the session answers, it runs from the message it got to its last answer, each step at most thirty minutes", func(t *testing.T) {
		session := &model.EffortSession{SessionID: "s1", Messages: []*model.WorkMessage{
			workMessage("m1", model.SenderHuman, workAt(16, 9, 0)),
			workMessage("m2", model.SenderSession, workAt(16, 9, 10)),
			workMessage("m3", model.SenderSession, workAt(16, 9, 25)),
			workMessage("m4", model.SenderSystem, workAt(16, 12, 0)),
			workMessage("m5", model.SenderSession, workAt(16, 20, 0)),
		}}

		efforts := model.EstimateEffort(session, worklogZone)

		require.Len(t, efforts, 1)
		assert.Equal(t, 10*time.Minute+15*time.Minute+30*time.Minute, efforts[0].Agent)
		assert.Equal(t, 1, efforts[0].Interactions, "a system message is no prompt of the user")
	})
	t.Run("when another agent started the session, its prompts cost the user nothing and count no interaction, while the agent's time still counts", func(t *testing.T) {
		session := &model.EffortSession{SessionID: "s1", AgentSubSession: true, Messages: []*model.WorkMessage{
			workMessage("m1", model.SenderHuman, workAt(16, 9, 0)),
			workMessage("m2", model.SenderSession, workAt(16, 9, 20)),
		}}

		efforts := model.EstimateEffort(session, worklogZone)

		require.Len(t, efforts, 1)
		assert.Equal(t, model.EffortTotals{Agent: 20 * time.Minute}, efforts[0].EffortTotals)
	})
	t.Run("when a bot passes the user's reply on to a task's session, the reply counts as the user's prompt, and Kowalski's own answers and push backs do not", func(t *testing.T) {
		messages := []*model.WorkMessage{
			{ID: "m1", Sender: model.SenderBot, At: workAt(16, 9, 0), Text: model.SendContext.Message("goal")},
			{ID: "m2", Sender: model.SenderSession, At: workAt(16, 9, 10), Final: true},
			{ID: "m3", Sender: model.SenderBot, At: workAt(16, 9, 12), Text: model.SendAnswer.Message("use the cache")},
			{ID: "m4", Sender: model.SenderSession, At: workAt(16, 9, 20), Final: true},
			{ID: "m5", Sender: model.SenderBot, At: workAt(16, 9, 26), Text: model.SendUserReply.Message("ship it")},
			{ID: "m6", Sender: model.SenderBot, At: workAt(16, 9, 40), Text: model.SendPushback.Message("tests missing")},
		}
		task := &model.EffortSession{SessionID: "s1", ManagedTask: true, Messages: messages}
		notTask := &model.EffortSession{SessionID: "s2", Messages: messages}

		efforts := model.EstimateEffort(task, worklogZone)
		plain := model.EstimateEffort(notTask, worklogZone)

		require.Len(t, efforts, 1)
		assert.Equal(t, 5*time.Minute, efforts[0].User, "the first prompt of the user")
		assert.Equal(t, 1, efforts[0].Interactions)
		assert.Equal(t, 10*time.Minute+8*time.Minute, efforts[0].Agent)
		require.Len(t, plain, 1)
		assert.Zero(t, plain[0].Interactions, "a reply passed on counts only in a task's session")
	})
	t.Run("when the work runs past midnight, each prompt and each answer count on their own local day, and the first prompt costs five minutes only once", func(t *testing.T) {
		session := &model.EffortSession{SessionID: "s1", Messages: []*model.WorkMessage{
			workMessage("m1", model.SenderHuman, workAt(15, 23, 50)),
			workMessage("m2", model.SenderSession, workAt(16, 0, 10)),
			workMessage("m3", model.SenderHuman, workAt(16, 0, 15)),
		}}

		byDay := effortByDay(model.EstimateEffort(session, worklogZone))

		assert.Equal(t, model.EffortTotals{User: 5 * time.Minute, Interactions: 1}, byDay["2026-12-15"])
		assert.Equal(t, model.EffortTotals{User: 5 * time.Minute, Agent: 20 * time.Minute, Interactions: 1}, byDay["2026-12-16"])
	})
}

// TestMergeEffort covers:
// - when the source measured a session's day, the measure takes the estimate's place, marked external, with the work's name
// - when another agent started the session, the measure keeps the agent's time but drops the user's time and interactions
// - when the source measured a session Kowalski does not know, the measure is left out
// - when the source measured a day Kowalski estimated nothing for, the day is added
func TestMergeEffort(t *testing.T) {
	estimated := []*model.SessionDayEffort{
		{Day: "2026-12-16", SessionID: "s1", EffortTotals: model.EffortTotals{User: time.Minute, Agent: time.Minute, Interactions: 1}, Source: model.EffortEstimated},
		{Day: "2026-12-16", SessionID: "s2", EffortTotals: model.EffortTotals{User: time.Minute}, Source: model.EffortEstimated},
	}
	measure := model.EffortTotals{User: 7 * time.Minute, Agent: 9 * time.Minute, Interactions: 4}
	facts := model.EffortSessionFacts{
		Known:           func(sessionID string) bool { return sessionID != "unknown" },
		AgentSubSession: func(sessionID string) bool { return sessionID == "sub" },
	}
	merge := func(external ...*model.ExternalEffort) map[string]*model.SessionDayEffort {
		merged := map[string]*model.SessionDayEffort{}
		for _, effort := range model.MergeEffort(estimated, external, facts) {
			merged[effort.Day+"/"+effort.SessionID] = effort
		}
		return merged
	}
	t.Run("when the source measured a session's day, the measure takes the estimate's place, marked external, with the work's name", func(t *testing.T) {
		merged := merge(&model.ExternalEffort{Day: "2026-12-16", SessionID: "s1", EffortTotals: measure, WorkName: "refactor"})

		assert.Equal(t, measure, merged["2026-12-16/s1"].EffortTotals)
		assert.Equal(t, model.EffortExternal, merged["2026-12-16/s1"].Source)
		assert.Equal(t, "refactor", merged["2026-12-16/s1"].WorkName)
		assert.Equal(t, model.EffortEstimated, merged["2026-12-16/s2"].Source)
	})
	t.Run("when another agent started the session, the measure keeps the agent's time but drops the user's time and interactions", func(t *testing.T) {
		merged := merge(&model.ExternalEffort{Day: "2026-12-16", SessionID: "sub", EffortTotals: measure})

		assert.Equal(t, model.EffortTotals{Agent: 9 * time.Minute}, merged["2026-12-16/sub"].EffortTotals)
	})
	t.Run("when the source measured a session Kowalski does not know, the measure is left out", func(t *testing.T) {
		merged := merge(&model.ExternalEffort{Day: "2026-12-16", SessionID: "unknown", EffortTotals: measure})

		assert.NotContains(t, merged, "2026-12-16/unknown")
		assert.Len(t, merged, 2)
	})
	t.Run("when the source measured a day Kowalski estimated nothing for, the day is added", func(t *testing.T) {
		merged := merge(&model.ExternalEffort{Day: "2026-12-15", SessionID: "s1", EffortTotals: measure})

		assert.Equal(t, model.EffortExternal, merged["2026-12-15/s1"].Source)
		assert.Equal(t, model.EffortEstimated, merged["2026-12-16/s1"].Source)
	})
}

// TestNewWorklogRange covers:
// - when neither days nor a window are given, the range is today
// - when a window is given, the range runs from its first day to today, and all has no first day
// - when from and to are given, they take the window's place, a to alone covers its own day and a from alone runs to today
// - when a day is not YYYY-MM-DD or from is after to, the range is refused
// - when the range is bounded, it spans from its first local midnight to the midnight after its last day
func TestNewWorklogRange(t *testing.T) {
	now := workAt(16, 10, 0)
	t.Run("when neither days nor a window are given, the range is today", func(t *testing.T) {
		r, err := model.NewWorklogRange("", "", "", now)

		require.NoError(t, err)
		assert.Equal(t, "today", r.Window)
		assert.Equal(t, []string{"2026-12-16"}, r.Days())
	})
	t.Run("when a window is given, the range runs from its first day to today, and all has no first day", func(t *testing.T) {
		week, err := model.NewWorklogRange("7d", "", "", now)
		require.NoError(t, err)
		all, err := model.NewWorklogRange("all", "", "", now)
		require.NoError(t, err)

		assert.Equal(t, "2026-12-10", week.FirstDay)
		assert.Len(t, week.Days(), 7)
		assert.False(t, all.Bounded())
		assert.Nil(t, all.Days())
		assert.True(t, all.ContainsDay("2020-01-01"))
		assert.False(t, all.ContainsDay("2026-12-17"))
	})
	t.Run("when from and to are given, they take the window's place, a to alone covers its own day and a from alone runs to today", func(t *testing.T) {
		both, err := model.NewWorklogRange("all", "2026-12-01", "2026-12-03", now)
		require.NoError(t, err)
		toOnly, err := model.NewWorklogRange("", "", "2026-12-05", now)
		require.NoError(t, err)
		fromOnly, err := model.NewWorklogRange("", "2026-12-14", "", now)
		require.NoError(t, err)

		assert.Equal(t, model.WorklogWindowCustom, both.Window)
		assert.Equal(t, []string{"2026-12-01", "2026-12-02", "2026-12-03"}, both.Days())
		assert.Equal(t, []string{"2026-12-05"}, toOnly.Days())
		assert.Equal(t, []string{"2026-12-14", "2026-12-15", "2026-12-16"}, fromOnly.Days())
	})
	t.Run("when a day is not YYYY-MM-DD or from is after to, the range is refused", func(t *testing.T) {
		_, badDay := model.NewWorklogRange("", "12/01", "", now)
		_, reversed := model.NewWorklogRange("", "2026-12-05", "2026-12-01", now)
		_, badWindow := model.NewWorklogRange("year", "", "", now)

		assert.ErrorIs(t, badDay, model.ErrBadWorklogRange)
		assert.ErrorIs(t, reversed, model.ErrBadWorklogRange)
		assert.ErrorIs(t, badWindow, model.ErrUnknownUsageWindow)
	})
	t.Run("when the range is bounded, it spans from its first local midnight to the midnight after its last day", func(t *testing.T) {
		r, err := model.NewWorklogRange("", "2026-12-15", "2026-12-16", now)
		require.NoError(t, err)

		span := r.Span()

		assert.True(t, span.Start.Equal(workAt(15, 0, 0)))
		assert.True(t, span.End.Equal(workAt(17, 0, 0)))
		assert.True(t, r.Contains(workAt(16, 23, 59)))
		assert.False(t, r.Contains(workAt(14, 23, 59)))
	})
}

// TestBuildWorklog covers:
// - when sessions have effort and usage in the range, each direction adds up its sessions, most effort first, and the sessions of no direction go to the unassigned bucket
// - when a session runs a task, the item shows the task's id, title, ref and status, and counts for the task's direction when the session is in none
// - when a session's days come from both the source and the estimates, its source is mixed, and the totals count it as measured
// - when the range is bounded, every day shows, days without work included; for every day only the active days show
// - when the effort or the usage falls outside the range, or the usage is a baseline, it is left out
// - when the user spent nothing, the leverage ratio is 0
func TestBuildWorklog(t *testing.T) {
	now := workAt(16, 10, 0)
	week, err := model.NewWorklogRange("", "2026-12-14", "2026-12-16", now)
	require.NoError(t, err)
	directions := []*model.Direction{
		{ID: 1, Name: "billing", ExternalRef: "PROJ-1"},
		{ID: 2, Name: "search"},
	}
	task := &model.ManagedThread{ID: 7, DirectionID: 2, TaskTitle: "index rebuild", ExternalRef: "https://tracker.example/7", Status: model.ManagedThreadActive}
	efforts := []*model.SessionDayEffort{
		{Day: "2026-12-14", SessionID: "a", EffortTotals: model.EffortTotals{User: 10 * time.Minute, Agent: 40 * time.Minute, Interactions: 2}, Source: model.EffortEstimated},
		{Day: "2026-12-16", SessionID: "a", EffortTotals: model.EffortTotals{User: 5 * time.Minute, Agent: 20 * time.Minute, Interactions: 1}, Source: model.EffortExternal},
		{Day: "2026-12-16", SessionID: "t", EffortTotals: model.EffortTotals{User: 5 * time.Minute, Agent: 90 * time.Minute, Interactions: 1}, Source: model.EffortEstimated},
		{Day: "2026-12-16", SessionID: "loose", EffortTotals: model.EffortTotals{Agent: 5 * time.Minute}, Source: model.EffortEstimated},
		{Day: "2026-12-10", SessionID: "a", EffortTotals: model.EffortTotals{User: time.Hour, Agent: time.Hour, Interactions: 9}, Source: model.EffortEstimated},
	}
	usage := []*model.SessionUsageRow{
		{Day: "2026-12-16", SessionID: "t", Model: "claude-opus-5-5", Tokens: model.TokenCounts{Input: 1_000_000}},
		{Day: "2026-12-16", SessionID: "idle", Model: "unpriced-model", Tokens: model.TokenCounts{Output: 500}},
		{Day: "2026-12-16", SessionID: "t", Model: "claude-opus-5-5", Tokens: model.TokenCounts{Input: 9_000_000}, IsBaseline: true},
		{Day: "2026-12-01", SessionID: "t", Model: "claude-opus-5-5", Tokens: model.TokenCounts{Input: 9_000_000}},
	}
	report := model.BuildWorklog(&model.WorklogInput{
		Range:               week,
		Efforts:             efforts,
		Sessions:            map[string]*model.WorklogSessionInfo{"t": {Task: task, BotName: "Builder", NodeID: "devbox"}, "a": {Title: "billing session"}},
		SessionDirectionIDs: map[string]int64{"a": 1},
		Directions:          directions,
		UsageRows:           usage,
		Prices:              model.NewPriceTable(nil),
		Impact:              &model.MissionImpact{},
	})
	byName := map[string]*model.DirectionWorklog{}
	for _, direction := range report.ByDirection {
		byName[direction.Name] = direction
	}
	t.Run("when sessions have effort and usage in the range, each direction adds up its sessions, most effort first, and the sessions of no direction go to the unassigned bucket", func(t *testing.T) {
		require.Len(t, report.ByDirection, 3)
		assert.Equal(t, "search", report.ByDirection[0].Name)
		assert.Equal(t, "billing", report.ByDirection[1].Name)
		assert.Equal(t, model.UnassignedDirectionName, report.ByDirection[2].Name)
		assert.Equal(t, model.ExternalRef("PROJ-1"), byName["billing"].ExternalRef)
		assert.Equal(t, 15*time.Minute, byName["billing"].User)
		assert.Equal(t, time.Hour, byName["billing"].Agent)
		assert.Equal(t, int64(0), byName[model.UnassignedDirectionName].DirectionID)
		assert.Len(t, byName[model.UnassignedDirectionName].Items, 2, "the loose session with effort and the idle one with usage")
	})
	t.Run("when a session runs a task, the item shows the task's id, title, ref and status, and counts for the task's direction when the session is in none", func(t *testing.T) {
		require.Len(t, byName["search"].Items, 1)
		item := byName["search"].Items[0]

		assert.Equal(t, int64(7), item.TaskID)
		assert.Equal(t, "index rebuild", item.Title)
		assert.Equal(t, model.ExternalRef("https://tracker.example/7"), item.ExternalRef)
		assert.Equal(t, "active", item.Status)
		assert.Equal(t, "Builder", item.BotName)
		assert.Equal(t, "devbox", item.NodeID)
		assert.Equal(t, int64(1_000_000), item.Tokens)
		assert.InDelta(t, 4.0, item.CostUSD, 1e-9)
	})
	t.Run("when a session's days come from both the source and the estimates, its source is mixed, and the totals count it as measured", func(t *testing.T) {
		assert.Equal(t, model.EffortMixed, byName["billing"].Items[0].Source)
		assert.Equal(t, 3, report.Totals.ActiveSessions)
		assert.Equal(t, 2, report.Totals.ActiveDirections)
		assert.Equal(t, 1, report.Totals.ExternalSessions)
		assert.Equal(t, 2, report.Totals.EstimatedSessions)
		assert.Equal(t, 20*time.Minute, report.Totals.User)
		assert.Equal(t, 155*time.Minute, report.Totals.Agent)
		assert.Equal(t, report.Totals.EffortTotals, report.Impact.Leverage.EffortTotals)
		assert.InDelta(t, 155.0/20.0, report.Impact.Leverage.LeverageRatio(), 1e-9)
	})
	t.Run("when the range is bounded, every day shows, days without work included; for every day only the active days show", func(t *testing.T) {
		require.Len(t, report.Daily, 3)
		assert.Equal(t, "2026-12-15", report.Daily[1].Day)
		assert.True(t, report.Daily[1].IsZero())
		assert.Equal(t, 3, report.Daily[2].ActiveSessions)
		assert.Equal(t, 2, report.Daily[2].ActiveDirections)

		all, err := model.NewWorklogRange("all", "", "", now)
		require.NoError(t, err)
		allReport := model.BuildWorklog(&model.WorklogInput{Range: all, Efforts: efforts, Prices: model.NewPriceTable(nil)})
		assert.Equal(t, []string{"2026-12-10", "2026-12-14", "2026-12-16"}, []string{allReport.Daily[0].Day, allReport.Daily[1].Day, allReport.Daily[2].Day})
	})
	t.Run("when the effort or the usage falls outside the range, or the usage is a baseline, it is left out", func(t *testing.T) {
		assert.Equal(t, 4, report.Totals.Interactions, "the effort of 2026-12-10 is outside the range")
		assert.Equal(t, int64(1_000_500), report.Totals.Tokens)
	})
	t.Run("when the user spent nothing, the leverage ratio is 0", func(t *testing.T) {
		assert.Zero(t, model.EffortTotals{Agent: time.Hour}.LeverageRatio())
	})
}
