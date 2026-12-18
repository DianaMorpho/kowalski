package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	legacySessionID = "aaaaaaaa-2222-3333-4444-555555555555"
	handoffAnswer   = `{"current_state":"扩容单 #77 已提交，待资源同学审批","resources":"集群 cache-east，配置 /conf/capacity.yaml","boundaries":"只动 US，不碰 EU","collision_guard":"先只读查 #77 状态，不要重复提单","next_steps":"按 100% 切流重算容量"}`
)

type handoffFixture struct {
	*taskFixture
	messages  *fakeMessageRepo
	snapshots *fakeSnapshotRepo
	events    *fakeImpactEventRepo
	handoff   *fakeAsker
	infra     *model.Direction
	now       time.Time
}

// newHandoffFixture has a legacy session no task runs, in direction infra, which did 406 turns, read 31M tokens from the
// cache and idled two hours, with the user's ask, a final answer and progress; and task 1 of direction proj running in
// the worker's session, warm and lean, tied to PROJ-9. The handoff LLM answers the five parts.
func newHandoffFixture(t *testing.T) *handoffFixture {
	t.Helper()
	tasks := newTaskFixture(t, claudeProfile(), codexProfile())
	now := tasks.service.Now()
	f := &handoffFixture{
		taskFixture: tasks,
		messages:    newFakeMessageRepo(),
		snapshots:   &fakeSnapshotRepo{snapshotsMap: map[string][]*model.SessionTokenSnapshot{}},
		events:      &fakeImpactEventRepo{},
		handoff:     &fakeAsker{answer: handoffAnswer},
		now:         now,
	}
	tasks.service.MessageRepo, tasks.service.TokenUsageRepo, tasks.service.HandoffAsker = f.messages, f.snapshots, f.handoff
	tasks.service.ImpactRecorder = &service_impl.ImpactRecorder{ImpactEventRepo: f.events, Now: func() time.Time { return now }}
	f.infra = &model.Direction{ID: 9, Name: "infra", Description: "容量与扩缩容", NotesFile: "infra", SessionIDs: []string{legacySessionID}}
	tasks.directions.stored = append(tasks.directions.stored, f.infra)
	tasks.notes.fileMap["infra"] = "## 现状\nUS 扩容进行中\n"

	f.snapshots.snapshotsMap[legacySessionID] = []*model.SessionTokenSnapshot{{
		SessionID: legacySessionID, Model: "opus", Turns: 406, Tokens: model.TokenCounts{CacheRead: 31_000_000, Input: 1000},
		BotName: "Claude", Title: "扩容评估", LastRead: model.TokenRead{ActivityAt: now.Add(-2 * time.Hour)},
	}}
	f.messages.humanMessages = append(f.messages.humanMessages, &model.HumanMessage{Message: model.Message{
		SessionID: legacySessionID, ID: "h1", Sender: model.SenderHuman, At: now.Add(-3 * time.Hour), Text: "按 50% 切流评估容量",
	}})
	f.messages.sessionMessages = append(f.messages.sessionMessages,
		&model.SessionMessage{Message: model.Message{SessionID: legacySessionID, ID: "f1", Sender: model.SenderSession, At: now.Add(-150 * time.Minute), Text: "扩容单 #77 已提交"}, ResponseKind: "final"},
		&model.SessionMessage{Message: model.Message{SessionID: legacySessionID, ID: "p1", Sender: model.SenderSession, At: now.Add(-2 * time.Hour), Text: "等审批中"}, ResponseKind: "progress"},
	)

	require.NoError(t, tasks.threads.Create(context.Background(), &model.ManagedThread{
		DirectionID: tasks.directions.stored[0].ID, ThreadRootID: "om_source", ThreadLink: "https://chat.example.com/thread/source", SessionID: workerSessionID,
		WorkerBotAppID: "cli_claude", WorkerBotName: "Claude", TaskTitle: "补单测", TaskGoal: "给 sync 补单测", Status: model.ManagedThreadActive,
		ExternalRef: "PROJ-9", UpdatedAt: now.Add(-time.Hour),
	}))
	f.snapshots.snapshotsMap[workerSessionID] = []*model.SessionTokenSnapshot{{
		SessionID: workerSessionID, Model: "opus", Turns: 12, BotName: "Claude", LastRead: model.TokenRead{ActivityAt: now.Add(-10 * time.Minute)},
	}}
	f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{Message: model.Message{
		SessionID: workerSessionID, ID: "w1", Sender: model.SenderSession, At: now.Add(-10 * time.Minute), Text: "单测补完了",
	}, ResponseKind: "final"})
	return f
}

func (f *handoffFixture) handoffOf(t *testing.T, from, goal string, change func(handoff *model.TaskHandoff)) (*model.TaskHandedOff, error) {
	t.Helper()
	handoff, err := model.NewTaskHandoff(from, goal, "", "", "", "", "")
	require.NoError(t, err)
	if change != nil {
		change(handoff)
	}
	return f.service.Handoff(context.Background(), handoff)
}

// TestTaskServiceImplInspectSession covers:
// - when the ref is a session no task runs, reads its usage, activity and direction, and recommends a handoff as unmanaged, bloated and cold
// - when the ref is a task's id or its session id, reads the task's session with the task's direction, and a warm, lean task needs no handoff
// - when the ref is a session Kowalski stored nothing of, or the id of no task, returns ErrNotFound
// - when the ref is empty, returns ErrEmptyTaskRef
func TestTaskServiceImplInspectSession(t *testing.T) {
	ctx := context.Background()
	t.Run("when the ref is a session no task runs, reads its usage, activity and direction, and recommends a handoff as unmanaged, bloated and cold", func(t *testing.T) {
		f := newHandoffFixture(t)

		health, err := f.service.InspectSession(ctx, legacySessionID)

		require.NoError(t, err)
		assert.Equal(t, legacySessionID, health.SessionID)
		assert.False(t, health.IsManaged())
		assert.Equal(t, "infra", health.Direction.Name)
		assert.Equal(t, int64(406), health.Turns)
		assert.Equal(t, int64(31_000_000), health.Tokens.CacheRead)
		assert.Equal(t, 120, health.IdleMinutes())
		assert.Equal(t, "扩容评估", health.Title)
		assert.Equal(t, []model.HandoffReason{model.HandoffUnmanaged, model.HandoffBloated, model.HandoffCold}, health.HandoffReasons())
	})
	t.Run("when the ref is a task's id or its session id, reads the task's session with the task's direction, and a warm, lean task needs no handoff", func(t *testing.T) {
		f := newHandoffFixture(t)

		byID, err := f.service.InspectSession(ctx, "1")
		require.NoError(t, err)
		bySession, err := f.service.InspectSession(ctx, workerSessionID)
		require.NoError(t, err)

		for _, health := range []*model.SessionHealth{byID, bySession} {
			assert.Equal(t, workerSessionID, health.SessionID)
			require.NotNil(t, health.Task)
			assert.Equal(t, int64(1), health.Task.ID)
			assert.Equal(t, "proj", health.Direction.Name)
			assert.Equal(t, 10, health.IdleMinutes())
			assert.False(t, health.HandoffRecommended())
		}
	})
	t.Run("when the ref is a session Kowalski stored nothing of, or the id of no task, returns ErrNotFound", func(t *testing.T) {
		f := newHandoffFixture(t)

		_, unknownSession := f.service.InspectSession(ctx, "bbbbbbbb-2222-3333-4444-555555555555")
		_, unknownTask := f.service.InspectSession(ctx, "42")

		assert.ErrorIs(t, unknownSession, model.ErrNotFound)
		assert.ErrorIs(t, unknownTask, model.ErrNotFound)
	})
	t.Run("when the ref is empty, returns ErrEmptyTaskRef", func(t *testing.T) {
		f := newHandoffFixture(t)

		_, err := f.service.InspectSession(ctx, " ")

		assert.ErrorIs(t, err, model.ErrEmptyTaskRef)
	})
}

// TestTaskServiceImplHandoff covers:
// - when the source is a session no task runs, asks the LLM with a strict schema, the goal, the direction's notes, the source's health and its newest messages, about the source's direction and session
// - when the brief is distilled, opens a new task in the source's direction whose first message carries the five-part brief after where the work comes from
// - when no bot is named, the route picks one among the bots without weighing earlier tasks, and the handoff is recorded as a new task for the worklog
// - when the bot is named, picks it without asking the route LLM and records a new task with it
// - when it is a dry run, distills the brief and picks the bot, but opens no thread, closes nothing and records nothing
// - when the LLM fails, hands off with the brief built from the source's newest final answers and a warning
// - when no LLM distills handoffs, hands off with the built brief and says so
// - when the source is an open task and --close-source is set, closes it with the reason naming the new task, and the new task takes its external ref
// - when --close-source is set but no open task runs the source, closes nothing and warns
// - when a direction is named, the new task goes there; when the source is in no direction and none is named, returns ErrHandoffNoDirection
func TestTaskServiceImplHandoff(t *testing.T) {
	const goal = "按 100% 切流评估容量"
	t.Run("when the source is a session no task runs, asks the LLM with a strict schema, the goal, the direction's notes, the source's health and its newest messages, about the source's direction and session", func(t *testing.T) {
		f := newHandoffFixture(t)

		_, err := f.handoffOf(t, legacySessionID, goal, nil)

		require.NoError(t, err)
		require.Len(t, f.handoff.prompts, 1)
		prompt := f.handoff.prompt
		for _, part := range []string{
			`"goal":"按 100% 切流评估容量"`, `"name":"infra"`, `"description":"容量与扩缩容"`, "US 扩容进行中",
			`"sessionId":"` + legacySessionID + `"`, `"turns":406`, `"idleMinutes":120`, `"isManaged":false`,
			`{"sender":"user"`, `"text":"按 50% 切流评估容量"`, `"final":true,"text":"扩容单 #77 已提交"`, `"final":false,"text":"等审批中"`,
			"collision_guard", "Write in the language of the goal",
		} {
			assert.Contains(t, prompt, part)
		}
		assert.Contains(t, string(f.handoff.schema), `"next_steps"`)
		assert.Equal(t, []llm.CallScope{{DirectionID: f.infra.ID, SessionID: legacySessionID}}, f.handoff.scopes)
	})
	t.Run("when the brief is distilled, opens a new task in the source's direction whose first message carries the five-part brief after where the work comes from", func(t *testing.T) {
		f := newHandoffFixture(t)

		handedOff, err := f.handoffOf(t, legacySessionID, goal, nil)

		require.NoError(t, err)
		require.NotNil(t, handedOff.Started)
		assert.True(t, handedOff.Brief.ByLLM)
		assert.Empty(t, handedOff.Warnings)
		thread := handedOff.Started.Thread
		assert.Equal(t, f.infra.ID, thread.DirectionID)
		assert.Equal(t, goal, thread.TaskGoal)
		require.Len(t, f.messenger.posts, 1)
		brief := f.messenger.posts[0].Text
		for _, part := range []string{
			"任务目标：\n" + goal, "方向：infra", "接力交接：这个任务接手会话 " + legacySessionID + " 的工作（Claude，406 轮，闲置 120 分钟，非托管会话）",
			"1. 当前精确状态与在途单据：\n扩容单 #77 已提交，待资源同学审批", "2. 精确资源坐标与关键命令/表名：\n集群 cache-east", "3. 关键红线与未决边界：\n只动 US",
			"4. 防撞车护栏：\n先只读查 #77 状态", "5. 接力后的精确下一步：\n按 100% 切流重算容量",
		} {
			assert.Contains(t, brief, part)
		}
	})
	t.Run("when no bot is named, the route picks one among the bots without weighing earlier tasks, and the handoff is recorded as a new task for the worklog", func(t *testing.T) {
		f := newHandoffFixture(t)

		handedOff, err := f.handoffOf(t, "1", goal, nil)

		require.NoError(t, err)
		require.NotNil(t, handedOff.Route)
		assert.Equal(t, "cli_codex", handedOff.Bot.BotAppID)
		assert.Empty(t, handedOff.Route.Candidates)
		_, routeInput, _ := strings.Cut(f.asker.prompt, "Input:")
		assert.NotContains(t, routeInput, `"candidates"`)
		assert.Contains(t, f.asker.prompt, `"task":"按 100% 切流评估容量\n按 100% 切流评估容量"`)
		assert.Equal(t, "cli_codex", handedOff.Started.Thread.WorkerBotAppID)
		require.Len(t, f.events.routes, 1)
		assert.Equal(t, &model.RouteEvent{DirectionID: f.directions.stored[0].ID, Action: model.RouteNewTask, BotName: "Codex", CreatedAt: f.now}, f.events.routes[0])
	})
	t.Run("when the bot is named, picks it without asking the route LLM and records a new task with it", func(t *testing.T) {
		f := newHandoffFixture(t)

		handedOff, err := f.handoffOf(t, legacySessionID, goal, func(h *model.TaskHandoff) { h.BotRef = "Claude" })

		require.NoError(t, err)
		assert.Nil(t, handedOff.Route)
		assert.Empty(t, f.asker.prompts)
		assert.Equal(t, "cli_claude", handedOff.Started.Thread.WorkerBotAppID)
		require.Len(t, f.events.routes, 1)
		assert.Equal(t, model.RouteNewTask, f.events.routes[0].Action)
		assert.Equal(t, "Claude", f.events.routes[0].BotName)
	})
	t.Run("when it is a dry run, distills the brief and picks the bot, but opens no thread, closes nothing and records nothing", func(t *testing.T) {
		f := newHandoffFixture(t)

		handedOff, err := f.handoffOf(t, "1", goal, func(h *model.TaskHandoff) { h.DryRun, h.CloseSource = true, true })

		require.NoError(t, err)
		assert.Nil(t, handedOff.Started)
		assert.Nil(t, handedOff.SourceClosure)
		assert.Equal(t, "cli_codex", handedOff.Bot.BotAppID)
		assert.Contains(t, handedOff.Brief.Text(), "扩容单 #77 已提交")
		assert.Empty(t, f.messenger.posts)
		assert.Empty(t, f.recycler.closed)
		assert.Empty(t, f.events.routes)
		assert.Len(t, f.threads.stored, 1)
	})
	t.Run("when the LLM fails, hands off with the brief built from the source's newest final answers and a warning", func(t *testing.T) {
		f := newHandoffFixture(t)
		f.handoff.err = errors.New("timed out")

		handedOff, err := f.handoffOf(t, legacySessionID, goal, nil)

		require.NoError(t, err)
		require.NotNil(t, handedOff.Started)
		assert.False(t, handedOff.Brief.ByLLM)
		assert.Contains(t, handedOff.Brief.CurrentState, "扩容单 #77 已提交")
		assert.Equal(t, model.DefaultCollisionGuard, handedOff.Brief.CollisionGuard)
		require.Len(t, handedOff.Warnings, 1)
		assert.Contains(t, handedOff.Warnings[0], "timed out")
		assert.Contains(t, f.messenger.posts[0].Text, "扩容单 #77 已提交")
	})
	t.Run("when no LLM distills handoffs, hands off with the built brief and says so", func(t *testing.T) {
		f := newHandoffFixture(t)
		f.service.HandoffAsker = nil

		handedOff, err := f.handoffOf(t, legacySessionID, goal, nil)

		require.NoError(t, err)
		assert.False(t, handedOff.Brief.ByLLM)
		require.Len(t, handedOff.Warnings, 1)
		assert.Contains(t, handedOff.Warnings[0], "没有配置提炼交接的 LLM")
		assert.Empty(t, f.handoff.prompts)
	})
	t.Run("when the source is an open task and --close-source is set, closes it with the reason naming the new task, and the new task takes its external ref", func(t *testing.T) {
		f := newHandoffFixture(t)

		handedOff, err := f.handoffOf(t, "1", goal, func(h *model.TaskHandoff) { h.CloseSource = true })

		require.NoError(t, err)
		newTask := handedOff.Started.Thread
		assert.Equal(t, model.ExternalRef("PROJ-9"), newTask.ExternalRef)
		require.NotNil(t, handedOff.SourceClosure)
		assert.True(t, handedOff.SourceClosure.SessionClosed)
		assert.Equal(t, []string{workerSessionID}, f.recycler.closed)
		source, err := f.threads.Get(context.Background(), 1)
		require.NoError(t, err)
		assert.Equal(t, model.ManagedThreadClosed, source.Status)
		assert.Equal(t, "已交接给新任务 #2", source.CloseReason)
		assert.Empty(t, handedOff.Warnings)
	})
	t.Run("when --close-source is set but no open task runs the source, closes nothing and warns", func(t *testing.T) {
		f := newHandoffFixture(t)

		handedOff, err := f.handoffOf(t, legacySessionID, goal, func(h *model.TaskHandoff) { h.CloseSource = true })

		require.NoError(t, err)
		assert.Nil(t, handedOff.SourceClosure)
		assert.Empty(t, f.recycler.closed)
		require.Len(t, handedOff.Warnings, 1)
		assert.Contains(t, handedOff.Warnings[0], "--close-source 没有关闭任何任务")
	})
	t.Run("when a direction is named, the new task goes there; when the source is in no direction and none is named, returns ErrHandoffNoDirection", func(t *testing.T) {
		f := newHandoffFixture(t)

		named, err := f.handoffOf(t, legacySessionID, goal, func(h *model.TaskHandoff) { h.Direction = "proj" })
		require.NoError(t, err)
		f.infra.SessionIDs = nil
		_, noDirection := f.handoffOf(t, legacySessionID, goal, nil)

		assert.Equal(t, f.directions.stored[0].ID, named.Started.Thread.DirectionID)
		assert.ErrorIs(t, noDirection, model.ErrHandoffNoDirection)
	})
}
