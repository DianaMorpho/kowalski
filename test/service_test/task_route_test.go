package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// fakeSnapshotRepo has the usage Kowalski stored of each session; the task service reads nothing else of it.
type fakeSnapshotRepo struct {
	repo.TokenUsageRepo
	snapshotsMap map[string][]*model.SessionTokenSnapshot
	asked        [][]string
}

func (r *fakeSnapshotRepo) ListSessionSnapshots(ctx context.Context, sessionIDs []string) (map[string][]*model.SessionTokenSnapshot, error) {
	r.asked = append(r.asked, sessionIDs)
	return r.snapshotsMap, nil
}

type routeFixture struct {
	*taskFixture
	messages  *fakeMessageRepo
	snapshots *fakeSnapshotRepo
	now       time.Time
}

// newRouteFixture has direction proj with a task delivered 20 minutes ago whose warm, lean session did 18 turns, a task
// closed two hours ago whose session last wrote three hours ago, a task closed more than a day ago, and an open task of
// another direction.
func newRouteFixture(t *testing.T, profiles ...*model.BotProfile) *routeFixture {
	t.Helper()
	tasks := newTaskFixture(t, profiles...)
	f := &routeFixture{taskFixture: tasks, messages: newFakeMessageRepo(), snapshots: &fakeSnapshotRepo{snapshotsMap: map[string][]*model.SessionTokenSnapshot{}}, now: tasks.service.Now()}
	tasks.service.MessageRepo, tasks.service.TokenUsageRepo = f.messages, f.snapshots
	proj := tasks.directions.stored[0].ID
	f.task(t, &model.ManagedThread{DirectionID: proj, ThreadRootID: "om_eu", ThreadLink: "https://chat.example.com/thread/eu", SessionID: "session-eu",
		WorkerBotAppID: "cli_codex", WorkerBotName: "Codex", TaskTitle: "EU 生日刷数", TaskGoal: "把 EU 的生日数据重推一遍",
		Status: model.ManagedThreadCompleted, CompletedAt: f.now.Add(-20 * time.Minute)}, 20*time.Minute)
	f.snapshots.snapshotsMap["session-eu"] = []*model.SessionTokenSnapshot{{SessionID: "session-eu", Model: "claude-opus", Turns: 18,
		Tokens: model.TokenCounts{Input: 1000, CacheRead: 200000, CacheCreate: 30000, Output: 5000}, UpdatedAt: f.now.Add(-25 * time.Minute)}}
	f.task(t, &model.ManagedThread{DirectionID: proj, ThreadRootID: "om_migrate", SessionID: "session-migrate", WorkerBotAppID: "cli_claude",
		WorkerBotName: "Claude", TaskTitle: "老库迁移对账", TaskGoal: "对账", Status: model.ManagedThreadClosed, ClosedAt: f.now.Add(-2 * time.Hour)}, 3*time.Hour)
	f.task(t, &model.ManagedThread{DirectionID: proj, ThreadRootID: "om_old", SessionID: "session-old", WorkerBotAppID: "cli_claude",
		TaskTitle: "上周的任务", Status: model.ManagedThreadClosed, ClosedAt: f.now.Add(-30 * time.Hour)}, 31*time.Hour)
	f.task(t, &model.ManagedThread{DirectionID: 99, ThreadRootID: "om_other", SessionID: "session-other", WorkerBotAppID: "cli_claude",
		TaskTitle: "别的方向", Status: model.ManagedThreadActive}, time.Minute)
	return f
}

// task stores the task, whose session last wrote the given time before now.
func (f *routeFixture) task(t *testing.T, thread *model.ManagedThread, lastWrote time.Duration) {
	t.Helper()
	require.NoError(t, f.threads.Create(context.Background(), thread))
	f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{
		Message: model.Message{SessionID: thread.SessionID, ID: thread.ThreadRootID + "-last", Sender: model.SenderSession, At: f.now.Add(-lastWrote)},
	})
}

// TestTaskServiceImplRouteCandidates covers:
// - when the direction has open tasks and tasks closed within a day, asks the LLM with each as a numbered candidate, most recently active first, with its status, goal, bot, idle minutes, cache warmth, turns and tokens, and leaves out older closed tasks, the tasks of other directions and the task ids
// - when the LLM chooses an open candidate, routes the task to it with its bot and the candidates weighed
// - when the LLM chooses a closed candidate, routes the task to reopen it, also when it named reuse_active
// - when the LLM chooses a new task, routes it to the bot the LLM numbers
// - when the LLM numbers a candidate that is not there, returns ErrBadRoute
// - when only one bot is configured but the direction has candidates, still asks the LLM
// - when the direction has no candidates and only one bot is configured, picks the bot without asking the LLM
// - when no direction is given, weighs no earlier task
func TestTaskServiceImplRouteCandidates(t *testing.T) {
	ctx := context.Background()
	t.Run("when the direction has open tasks and tasks closed within a day, asks the LLM with each as a numbered candidate, most recently active first, with its status, goal, bot, idle minutes, cache warmth, turns and tokens, and leaves out older closed tasks, the tasks of other directions and the task ids", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		f.asker.answer = `{"action":"new_task","task_number":0,"bot":1,"reason":"无关"}`

		_, err := f.service.Route(ctx, "US 生日刷数", "proj")

		require.NoError(t, err)
		prompt := f.asker.prompt
		for _, part := range []string{
			`"task":"US 生日刷数"`,
			`{"number":1,"title":"EU 生日刷数","goal":"把 EU 的生日数据重推一遍","status":"completed","bot":"Codex"`,
			`"idleMinutes":20,"cacheWarm":true,"turns":18,"totalTokens":236000,"inputTokens":1000,"cacheReadTokens":200000,"cacheCreateTokens":30000,"outputTokens":5000,"model":"claude-opus"}`,
			`{"number":2,"title":"老库迁移对账","goal":"对账","status":"closed","bot":"Claude"`,
			`"idleMinutes":180,"cacheWarm":false,"turns":0,"totalTokens":0`,
			`"reuse_active"`, `"reopen_closed"`, `"cacheWarm"`,
		} {
			assert.Contains(t, prompt, part)
		}
		for _, part := range []string{"上周的任务", "别的方向", `"taskId"`, "session-eu"} {
			assert.NotContains(t, prompt, part)
		}
		assert.Contains(t, string(f.asker.schema), `"task_number"`)
		assert.ElementsMatch(t, []string{"session-eu", "session-migrate"}, f.snapshots.asked[0])
	})
	t.Run("when the LLM chooses an open candidate, routes the task to it with its bot and the candidates weighed", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		f.asker.answer = `{"action":"reuse_active","task_number":1,"bot":0,"reason":"同类姊妹任务，缓存还热"}`

		route, err := f.service.Route(ctx, "US 生日刷数", "proj")

		require.NoError(t, err)
		assert.Equal(t, model.RouteReuseActive, route.Action)
		require.NotNil(t, route.Task)
		assert.Equal(t, "EU 生日刷数", route.Task.TaskTitle)
		assert.Equal(t, "cli_codex", route.Bot.BotAppID)
		assert.Equal(t, "同类姊妹任务，缓存还热", route.Reason)
		assert.True(t, route.ByLLM)
		require.Len(t, route.Candidates, 2)
		assert.True(t, route.Candidates[0].CacheWarm())
	})
	t.Run("when the LLM chooses a closed candidate, routes the task to reopen it, also when it named reuse_active", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		f.asker.answer = `{"action":"reuse_active","task_number":2,"bot":0,"reason":"同一迁移的后续"}`

		route, err := f.service.Route(ctx, "迁移后续对账", "proj")

		require.NoError(t, err)
		assert.Equal(t, model.RouteReopenClosed, route.Action)
		assert.Equal(t, "老库迁移对账", route.Task.TaskTitle)
		assert.Equal(t, "cli_claude", route.Bot.BotAppID)
	})
	t.Run("when the LLM chooses a new task, routes it to the bot the LLM numbers", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		f.asker.answer = `{"action":"new_task","task_number":0,"bot":2,"reason":"新课题"}`

		route, err := f.service.Route(ctx, "评审一个 MR", "proj")

		require.NoError(t, err)
		assert.Equal(t, model.RouteNewTask, route.Action)
		assert.Nil(t, route.Task)
		assert.Equal(t, "cli_codex", route.Bot.BotAppID)
	})
	t.Run("when the LLM numbers a candidate that is not there, returns ErrBadRoute", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		f.asker.answer = `{"action":"reuse_active","task_number":3,"bot":0,"reason":"?"}`

		_, err := f.service.Route(ctx, "US 生日刷数", "proj")

		assert.ErrorIs(t, err, model.ErrBadRoute)
		assert.ErrorContains(t, err, "not one of the 2 candidates")
	})
	t.Run("when only one bot is configured but the direction has candidates, still asks the LLM", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile())
		f.asker.answer = `{"action":"reopen_closed","task_number":2,"bot":0,"reason":"同一迁移"}`

		route, err := f.service.Route(ctx, "迁移后续", "proj")

		require.NoError(t, err)
		assert.Len(t, f.asker.prompts, 1)
		assert.Equal(t, model.RouteReopenClosed, route.Action)
	})
	t.Run("when the direction has no candidates and only one bot is configured, picks the bot without asking the LLM", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.service.MessageRepo = newFakeMessageRepo()

		route, err := f.service.Route(ctx, "写代码", "proj")

		require.NoError(t, err)
		assert.Equal(t, model.RouteNewTask, route.Action)
		assert.Equal(t, "cli_claude", route.Bot.BotAppID)
		assert.Empty(t, route.Candidates)
		assert.Empty(t, f.asker.prompts)
	})
	t.Run("when no direction is given, weighs no earlier task", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())

		route, err := f.service.Route(ctx, "评审", "")

		require.NoError(t, err)
		assert.Equal(t, model.RouteNewTask, route.Action)
		_, input, _ := strings.Cut(f.asker.prompt, "Input:\n")
		assert.NotContains(t, input, `"candidates"`)
		assert.Empty(t, f.snapshots.asked)
	})
}
