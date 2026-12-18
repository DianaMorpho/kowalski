package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestIsRouteCandidate covers:
// - when the task is open, it may take a new task on, whatever its age
// - when the task closed within a day and has a session, it may take a new task on
// - when the task closed more than a day ago or has no session to resume, it may not
func TestIsRouteCandidate(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	t.Run("when the task is open, it may take a new task on, whatever its age", func(t *testing.T) {
		for _, status := range model.OpenManagedThreadStatuses() {
			assert.True(t, model.IsRouteCandidate(&model.ManagedThread{Status: status, UpdatedAt: now.AddDate(0, -1, 0)}, now), status)
		}
	})
	t.Run("when the task closed within a day and has a session, it may take a new task on", func(t *testing.T) {
		thread := &model.ManagedThread{Status: model.ManagedThreadClosed, SessionID: "s1", ClosedAt: now.Add(-23 * time.Hour)}

		assert.True(t, model.IsRouteCandidate(thread, now))
	})
	t.Run("when the task closed more than a day ago or has no session to resume, it may not", func(t *testing.T) {
		old := &model.ManagedThread{Status: model.ManagedThreadClosed, SessionID: "s1", ClosedAt: now.Add(-25 * time.Hour)}
		sessionless := &model.ManagedThread{Status: model.ManagedThreadClosed, ClosedAt: now.Add(-time.Hour)}

		assert.False(t, model.IsRouteCandidate(old, now))
		assert.False(t, model.IsRouteCandidate(sessionless, now))
	})
}

// TestNewRouteCandidate covers:
// - when the session has messages and usage, the candidate last worked at the newer of the newest message and the activity the usage was read at, with the turns and tokens of every model and the model that keeps the turns
// - when the usage was stored long after the session last worked, as when kow reads an old session's tokens anew, the candidate counts from the session's activity, not from when the usage was stored
// - when the usage keeps no activity, as the snapshots a kow before it stored, the candidate counts from the newest message or when the task last changed
// - when the session went idle for 55 minutes or less, its cache counts as warm, and not after
// - when the session has neither messages nor usage, it counts as last active when the task last changed, with no turns or tokens
func TestNewRouteCandidate(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	thread := &model.ManagedThread{ID: 3, SessionID: "s1", UpdatedAt: now.Add(-3 * time.Hour)}
	t.Run("when the session has messages and usage, the candidate last worked at the newer of the newest message and the activity the usage was read at, with the turns and tokens of every model and the model that keeps the turns", func(t *testing.T) {
		read := model.TokenRead{ActivityAt: now.Add(-10 * time.Minute)}
		snapshots := []*model.SessionTokenSnapshot{
			{Model: "old-model", Tokens: model.TokenCounts{Input: 10, CacheRead: 100}, LastRead: read, UpdatedAt: now.Add(-2 * time.Hour)},
			{Model: "new-model", Tokens: model.TokenCounts{Input: 5, Output: 20, CacheCreate: 50}, Turns: 12, LastRead: read, UpdatedAt: now.Add(-10 * time.Minute)},
		}

		candidate := model.NewRouteCandidate(thread, &model.Message{At: now.Add(-30 * time.Minute)}, snapshots, now)

		assert.Same(t, thread, candidate.Task)
		assert.Equal(t, now.Add(-10*time.Minute), candidate.LastActivityAt)
		assert.Equal(t, 10, candidate.IdleMinutes())
		assert.Equal(t, int64(12), candidate.Turns)
		assert.Equal(t, model.TokenCounts{Input: 15, Output: 20, CacheRead: 100, CacheCreate: 50}, candidate.Tokens)
		assert.Equal(t, "new-model", candidate.Model)
	})
	t.Run("when the usage was stored long after the session last worked, as when kow reads an old session's tokens anew, the candidate counts from the session's activity, not from when the usage was stored", func(t *testing.T) {
		snapshots := []*model.SessionTokenSnapshot{{Model: "m", Turns: 40, LastRead: model.TokenRead{ActivityAt: now.Add(-3 * time.Hour)}, UpdatedAt: now}}

		candidate := model.NewRouteCandidate(thread, nil, snapshots, now)

		assert.Equal(t, now.Add(-3*time.Hour), candidate.LastActivityAt)
		assert.False(t, candidate.CacheWarm())
	})
	t.Run("when the usage keeps no activity, as the snapshots a kow before it stored, the candidate counts from the newest message or when the task last changed", func(t *testing.T) {
		snapshots := []*model.SessionTokenSnapshot{{Model: "m", Turns: 40, UpdatedAt: now}}

		withMessage := model.NewRouteCandidate(thread, &model.Message{At: now.Add(-2 * time.Hour)}, snapshots, now)
		withoutMessage := model.NewRouteCandidate(thread, nil, snapshots, now)

		assert.Equal(t, now.Add(-2*time.Hour), withMessage.LastActivityAt)
		assert.Equal(t, thread.UpdatedAt, withoutMessage.LastActivityAt)
		assert.False(t, withoutMessage.CacheWarm())
	})
	t.Run("when the session went idle for 55 minutes or less, its cache counts as warm, and not after", func(t *testing.T) {
		warm := model.NewRouteCandidate(thread, &model.Message{At: now.Add(-55 * time.Minute)}, nil, now)
		cold := model.NewRouteCandidate(thread, &model.Message{At: now.Add(-56 * time.Minute)}, nil, now)

		assert.True(t, warm.CacheWarm())
		assert.False(t, cold.CacheWarm())
		assert.Equal(t, 56, cold.IdleMinutes())
	})
	t.Run("when the session has neither messages nor usage, it counts as last active when the task last changed, with no turns or tokens", func(t *testing.T) {
		candidate := model.NewRouteCandidate(thread, nil, nil, now)

		assert.Equal(t, thread.UpdatedAt, candidate.LastActivityAt)
		assert.Equal(t, 180, candidate.IdleMinutes())
		assert.Zero(t, candidate.Turns)
		assert.True(t, candidate.Tokens.IsZero())
		assert.Empty(t, candidate.Model)
	})
}

// TestRankRouteCandidates covers:
// - when there are more candidates than Kowalski weighs, keeps the ten active last, most recently active first
func TestRankRouteCandidates(t *testing.T) {
	t.Run("when there are more candidates than Kowalski weighs, keeps the ten active last, most recently active first", func(t *testing.T) {
		now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
		var candidates []*model.RouteCandidate
		for i := range 12 {
			candidates = append(candidates, &model.RouteCandidate{Task: &model.ManagedThread{ID: int64(i + 1)}, LastActivityAt: now.Add(time.Duration(i) * time.Minute)})
		}

		ranked := model.RankRouteCandidates(candidates)

		require.Len(t, ranked, 10)
		assert.Equal(t, int64(12), ranked[0].Task.ID)
		assert.Equal(t, int64(3), ranked[9].Task.ID)
	})
}

// TestRouteChoiceRoute covers:
// - when the LLM chooses a new task, routes to the bot it numbers with its reason, keeping the candidates weighed
// - when the LLM chooses an open candidate, reuses it with its bot's profile, and a closed one is reopened, whatever action the LLM named
// - when the chosen task's bot left the profiles, the route keeps the app id and the name the task stored
// - when there are no candidates, the task is a new one whatever action the LLM named, and an empty action means a new task
// - when the LLM numbers a task or a bot that is not there, or names an action kow does not know, returns ErrBadRoute
func TestRouteChoiceRoute(t *testing.T) {
	claude := &model.BotProfile{BotAppID: "cli_claude", Name: "Claude"}
	codex := &model.BotProfile{BotAppID: "cli_codex", Name: "Codex"}
	profiles := []*model.BotProfile{claude, codex}
	open := &model.ManagedThread{ID: 7, Status: model.ManagedThreadCompleted, WorkerBotAppID: "cli_codex", WorkerBotName: "Codex"}
	closed := &model.ManagedThread{ID: 8, Status: model.ManagedThreadClosed, WorkerBotAppID: "cli_claude", WorkerBotName: "Claude"}
	candidates := []*model.RouteCandidate{{Task: open}, {Task: closed}}
	t.Run("when the LLM chooses a new task, routes to the bot it numbers with its reason, keeping the candidates weighed", func(t *testing.T) {
		choice := &model.RouteChoice{Action: "new_task", BotNumber: 2, Reason: " 主题无关 "}

		route, err := choice.Route(candidates, profiles)

		require.NoError(t, err)
		assert.Equal(t, model.RouteNewTask, route.Action)
		assert.Nil(t, route.Task)
		assert.Same(t, codex, route.Bot)
		assert.Equal(t, "主题无关", route.Reason)
		assert.True(t, route.ByLLM)
		assert.Equal(t, candidates, route.Candidates)
	})
	t.Run("when the LLM chooses an open candidate, reuses it with its bot's profile, and a closed one is reopened, whatever action the LLM named", func(t *testing.T) {
		reuse, err := (&model.RouteChoice{Action: "reopen_closed", TaskNumber: 1}).Route(candidates, profiles)
		require.NoError(t, err)
		reopen, err := (&model.RouteChoice{Action: "reuse_active", TaskNumber: 2}).Route(candidates, profiles)
		require.NoError(t, err)

		assert.Equal(t, model.RouteReuseActive, reuse.Action)
		assert.Same(t, open, reuse.Task)
		assert.Same(t, codex, reuse.Bot)
		assert.Equal(t, model.RouteReopenClosed, reopen.Action)
		assert.Same(t, closed, reopen.Task)
		assert.Same(t, claude, reopen.Bot)
	})
	t.Run("when the chosen task's bot left the profiles, the route keeps the app id and the name the task stored", func(t *testing.T) {
		route, err := (&model.RouteChoice{Action: "reuse_active", TaskNumber: 1}).Route(candidates, []*model.BotProfile{claude})

		require.NoError(t, err)
		assert.Equal(t, &model.BotProfile{BotAppID: "cli_codex", Name: "Codex"}, route.Bot)
	})
	t.Run("when there are no candidates, the task is a new one whatever action the LLM named, and an empty action means a new task", func(t *testing.T) {
		for _, action := range []string{"reuse_active", ""} {
			route, err := (&model.RouteChoice{Action: action, TaskNumber: 1, BotNumber: 1}).Route(nil, profiles)

			require.NoError(t, err, action)
			assert.Equal(t, model.RouteNewTask, route.Action, action)
			assert.Same(t, claude, route.Bot, action)
		}
	})
	t.Run("when the LLM numbers a task or a bot that is not there, or names an action kow does not know, returns ErrBadRoute", func(t *testing.T) {
		for _, choice := range []*model.RouteChoice{
			{Action: "reuse_active", TaskNumber: 3},
			{Action: "reopen_closed", TaskNumber: 0},
			{Action: "new_task", BotNumber: 3},
			{Action: "new_task", BotNumber: 0},
			{Action: "merge", TaskNumber: 1},
		} {
			_, err := choice.Route(candidates, profiles)

			assert.ErrorIs(t, err, model.ErrBadRoute, fmt.Sprintf("%+v", choice))
		}
	})
}
