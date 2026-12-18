package facade

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

// taskDirections names the directions of the tasks; the task facade calls nothing else of the direction service.
type taskDirections struct {
	service.DirectionService
	directions []*model.Direction
}

func (d *taskDirections) List(ctx context.Context) ([]*model.Direction, error) {
	return d.directions, nil
}

func (d *taskDirections) Get(ctx context.Context, name string) (*model.Direction, error) {
	for _, direction := range d.directions {
		if direction.Name == name {
			return direction, nil
		}
	}
	return nil, fmt.Errorf("direction %q: %w", name, model.ErrNotFound)
}

type fakeTaskService struct {
	service.TaskService
	threads []*model.ManagedThread
	query   *model.ManagedThreadQuery
	start   *model.TaskStart
	kind    model.SendKind
	send    *model.TaskSend
	route   *model.BotRoute
	// handledItems is how many pending decision items a send marks handled.
	handledItems int
}

func (s *fakeTaskService) List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error) {
	s.query = query
	return s.threads, nil
}

func (s *fakeTaskService) Start(ctx context.Context, start *model.TaskStart) (*model.TaskStarted, error) {
	s.start = start
	return &model.TaskStarted{
		Thread: &model.ManagedThread{ID: 1, DirectionID: 1, ThreadRootID: "om_root", WorkerBotAppID: "cli_w", WorkerBotName: "Codex", Status: model.ManagedThreadActive},
		Route:  &model.BotRoute{Bot: &model.BotProfile{BotAppID: "cli_w", Name: "Codex"}, Reason: "擅长评审", ByLLM: true},
	}, nil
}

func (s *fakeTaskService) Send(ctx context.Context, ref string, send *model.TaskSend) (*model.TaskSent, error) {
	s.kind, s.send = send.Kind, send
	sent := &model.TaskSent{Thread: s.threads[0], Kind: send.Kind, MessageID: "om_msg", HandledItems: s.handledItems}
	if send.Reopen {
		sent.Reopening = s.reopening()
	}
	return sent, nil
}

func (s *fakeTaskService) Reopen(ctx context.Context, ref string) (*model.TaskReopening, error) {
	return s.reopening(), nil
}

// reopening takes the first task back to work from closed, with its session resumed.
func (s *fakeTaskService) reopening() *model.TaskReopening {
	thread := *s.threads[0]
	thread.Status = model.ManagedThreadActive
	return &model.TaskReopening{Thread: &thread, From: model.ManagedThreadClosed, SessionResumed: true}
}

func (s *fakeTaskService) Route(ctx context.Context, task, direction string) (*model.BotRoute, error) {
	return s.route, nil
}

func newTaskFacade(threads ...*model.ManagedThread) (*facade.TaskFacade, *fakeTaskService) {
	tasks := &fakeTaskService{threads: threads}
	return &facade.TaskFacade{TaskService: tasks, DirectionService: &taskDirections{directions: []*model.Direction{{ID: 1, Name: "proj"}, {ID: 2, Name: "ops"}}}}, tasks
}

// TestTaskFacadeRouteAndReopen covers:
// - when the route reuses an earlier task, shows the action, the task, its thread and the candidates weighed with their cache and context
// - when the route opens a new task, shows the action and the bot, without a task or candidates
// - when a message asks to reopen the task, passes reopen on and shows that the task was reopened and its session resumed
// - when a task is reopened, shows the task with the status it had and whether its session resumed
// - when another kow changed the task meanwhile, the dashboard takes it as a conflict
func TestTaskFacadeRouteAndReopen(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	closed := &model.ManagedThread{ID: 5, DirectionID: 1, ThreadRootID: "om_eu", ThreadLink: "https://chat.example.com/eu", SessionID: "s5",
		WorkerBotAppID: "cli_w", WorkerBotName: "Codex", TaskTitle: "EU 生日刷数", Status: model.ManagedThreadClosed}
	t.Run("when the route reuses an earlier task, shows the action, the task, its thread and the candidates weighed with their cache and context", func(t *testing.T) {
		f, tasks := newTaskFacade(closed)
		candidate := &model.RouteCandidate{Task: closed, LastActivityAt: at, Idle: 20 * time.Minute, Turns: 18, Tokens: model.TokenCounts{Input: 10, CacheRead: 90}, Model: "claude-opus"}
		tasks.route = &model.BotRoute{Action: model.RouteReopenClosed, Task: closed, Bot: &model.BotProfile{BotAppID: "cli_w", Name: "Codex"},
			Reason: "姊妹任务", ByLLM: true, Candidates: []*model.RouteCandidate{candidate}}

		view, err := f.Route(ctx, " US 生日刷数 ", " proj ")

		require.NoError(t, err)
		assert.Equal(t, "reopen_closed", view.Action)
		assert.Equal(t, int64(5), view.TaskID)
		assert.Equal(t, "EU 生日刷数", view.TaskTitle)
		assert.Equal(t, "closed", view.TaskStatus)
		assert.Equal(t, "https://chat.example.com/eu", view.ThreadLink)
		assert.Equal(t, &facade.WorkerBotView{AppID: "cli_w", Name: "Codex"}, view.Bot)
		assert.Equal(t, []*facade.RouteCandidateView{{TaskID: 5, Title: "EU 生日刷数", Status: "closed", Bot: "Codex", ThreadLink: "https://chat.example.com/eu",
			LastActivityAt: at, IdleMinutes: 20, CacheWarm: true, Turns: 18, TotalTokens: 100, Model: "claude-opus"}}, view.Candidates)
	})
	t.Run("when the route opens a new task, shows the action and the bot, without a task or candidates", func(t *testing.T) {
		f, tasks := newTaskFacade()
		tasks.route = model.SingleBotRoute(&model.BotProfile{BotAppID: "cli_w", Name: "Codex"}, "只有一个")

		view, err := f.Route(ctx, "评审", "")

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"action":"new_task","bot":{"appId":"cli_w","name":"Codex"},"reason":"只有一个","byLlm":false}`, string(data))
	})
	t.Run("when a message asks to reopen the task, passes reopen on and shows that the task was reopened and its session resumed", func(t *testing.T) {
		f, tasks := newTaskFacade(closed)

		view, err := f.Send(ctx, "5", &facade.TaskSendInput{Kind: "user_reply", Text: "接着做 US", Reopen: true})

		require.NoError(t, err)
		assert.Equal(t, &model.TaskSend{Kind: model.SendUserReply, Text: "接着做 US", Reopen: true}, tasks.send)
		assert.True(t, view.Reopened)
		assert.True(t, view.SessionResumed)
		assert.Equal(t, "proj", view.Direction)
	})
	t.Run("when a task is reopened, shows the task with the status it had and whether its session resumed", func(t *testing.T) {
		f, _ := newTaskFacade(closed)

		view, err := f.Reopen(ctx, "5")

		require.NoError(t, err)
		assert.Equal(t, int64(5), view.TaskID)
		assert.Equal(t, "active", view.Status)
		assert.Equal(t, "closed", view.From)
		assert.True(t, view.Reopened)
		assert.True(t, view.SessionResumed)
	})
	t.Run("when another kow changed the task meanwhile, the dashboard takes it as a conflict", func(t *testing.T) {
		assert.Equal(t, facade.ErrorConflict, facade.KindOf(fmt.Errorf("reopen task 5: %w", model.ErrTaskChanged)))
	})
}

// TestTaskFacade covers:
// - when tasks are listed, shows each with its direction's name, the worker bot and the thread, and asks for the open tasks by default
// - when the list names a direction or a status, asks for those, and refuses an unknown status or direction
// - when a task starts, passes the cleaned input on and shows the route
// - when the input of a task or the kind of a message is bad, refuses it before the service runs
// - when a message is sent, passes the kind on and shows the message id
// - when the user's reply marks pending decision items handled, shows how many
// - when a task error comes back, the dashboard takes a closed task or a missing setting as a conflict and a bad input as a bad request
func TestTaskFacade(t *testing.T) {
	ctx := context.Background()
	thread := &model.ManagedThread{ID: 3, DirectionID: 2, ThreadRootID: "om_root", ThreadLink: "https://chat.example.com/t", SessionID: "s1",
		WorkerBotAppID: "cli_w", WorkerBotName: "Claude", TaskTitle: "补单测", Status: model.ManagedThreadWaitingUser, AutoRoundCount: 2}
	t.Run("when tasks are listed, shows each with its direction's name, the worker bot and the thread, and asks for the open tasks by default", func(t *testing.T) {
		f, tasks := newTaskFacade(thread)

		views, err := f.List(ctx, "", "")

		require.NoError(t, err)
		require.Len(t, views, 1)
		assert.Equal(t, int64(3), views[0].TaskID)
		assert.Equal(t, "ops", views[0].Direction)
		assert.Equal(t, &facade.WorkerBotView{AppID: "cli_w", Name: "Claude"}, views[0].WorkerBot)
		assert.Equal(t, "waiting_user", views[0].Status)
		assert.Equal(t, "https://chat.example.com/t", views[0].ThreadLink)
		assert.Equal(t, 2, views[0].AutoRoundCount)
		assert.Equal(t, model.OpenManagedThreadStatuses(), tasks.query.Statuses)
		assert.Zero(t, tasks.query.DirectionID)
	})
	t.Run("when the list names a direction or a status, asks for those, and refuses an unknown status or direction", func(t *testing.T) {
		f, tasks := newTaskFacade(thread)

		_, err := f.List(ctx, " ops ", "closed")
		require.NoError(t, err)
		assert.Equal(t, int64(2), tasks.query.DirectionID)
		assert.Equal(t, []model.ManagedThreadStatus{model.ManagedThreadClosed}, tasks.query.Statuses)
		_, err = f.List(ctx, "", "done")
		assert.ErrorIs(t, err, model.ErrUnknownTaskStatus)
		_, err = f.List(ctx, "nope", "")
		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when a task starts, passes the cleaned input on and shows the route", func(t *testing.T) {
		f, tasks := newTaskFacade()

		view, err := f.Start(ctx, &facade.TaskStartInput{Direction: " proj ", Goal: " 评审 MR \n细节", Bot: " "})

		require.NoError(t, err)
		assert.Equal(t, &model.TaskStart{Direction: "proj", Title: "评审 MR", Goal: "评审 MR \n细节"}, tasks.start)
		assert.Equal(t, "proj", view.Direction)
		require.NotNil(t, view.Route)
		assert.Equal(t, "擅长评审", view.Route.Reason)
		assert.True(t, view.Route.ByLLM)
	})
	t.Run("when the input of a task or the kind of a message is bad, refuses it before the service runs", func(t *testing.T) {
		f, tasks := newTaskFacade(thread)

		_, err := f.Start(ctx, &facade.TaskStartInput{Direction: "proj"})
		assert.ErrorIs(t, err, model.ErrEmptyTaskGoal)
		_, err = f.Send(ctx, "3", &facade.TaskSendInput{Kind: "shout", Text: "hi"})
		assert.ErrorIs(t, err, model.ErrUnknownSendKind)
		assert.Nil(t, tasks.start)
		assert.Empty(t, tasks.kind)
	})
	t.Run("when a message is sent, passes the kind on and shows the message id", func(t *testing.T) {
		f, tasks := newTaskFacade(thread)

		view, err := f.Send(ctx, "3", &facade.TaskSendInput{Text: "背景"})

		require.NoError(t, err)
		assert.Equal(t, model.SendContext, tasks.kind)
		assert.Equal(t, "om_msg", view.MessageID)
		assert.Equal(t, "context", view.Kind)
		assert.Equal(t, "ops", view.Direction)
	})
	t.Run("when the user's reply marks pending decision items handled, shows how many", func(t *testing.T) {
		f, tasks := newTaskFacade(thread)
		tasks.handledItems = 2

		view, err := f.Send(ctx, "3", &facade.TaskSendInput{Kind: "user_reply", Text: "用方案 B"})

		require.NoError(t, err)
		assert.Equal(t, 2, view.HandledItems)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"handledItems":2`)
	})
	t.Run("when a task error comes back, the dashboard takes a closed task or a missing setting as a conflict and a bad input as a bad request", func(t *testing.T) {
		for _, err := range []error{model.ErrTaskClosed, model.ErrNoKowalskiBot, model.ErrNoWorkChat, model.ErrNoBotProfiles, fmt.Errorf("x: %w", model.ErrNoOpenID)} {
			assert.Equal(t, facade.ErrorConflict, facade.KindOf(err), err.Error())
		}
		for _, err := range []error{model.ErrEmptyTaskGoal, model.ErrUnknownSendKind, model.ErrUnknownTaskStatus, model.ErrEmptyTaskMessage, model.ErrUnknownBot} {
			assert.Equal(t, facade.ErrorBadInput, facade.KindOf(err), err.Error())
		}
	})
}
