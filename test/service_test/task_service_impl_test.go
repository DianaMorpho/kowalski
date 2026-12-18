package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	workerSessionID = "11111111-2222-3333-4444-555555555555"
	threadRoot      = "om_root_1"
)

type fakeManagedThreadRepo struct {
	stored  []*model.ManagedThread
	saveErr error
}

func (r *fakeManagedThreadRepo) Create(ctx context.Context, thread *model.ManagedThread) error {
	if _, err := r.GetByThreadRootID(ctx, thread.ThreadRootID); err == nil {
		return model.ErrExists
	}
	thread.ID = int64(len(r.stored) + 1)
	clone := *thread
	r.stored = append(r.stored, &clone)
	return nil
}

func (r *fakeManagedThreadRepo) SaveClaim(ctx context.Context, thread *model.ManagedThread) (bool, error) {
	if r.saveErr != nil {
		return false, r.saveErr
	}
	for _, stored := range r.stored {
		if stored.ID == thread.ID {
			if stored.SessionID != "" {
				return false, nil
			}
			stored.SessionID, stored.ThreadID, stored.ThreadLink = thread.SessionID, thread.ThreadID, thread.ThreadLink
			return true, nil
		}
	}
	return false, model.ErrNotFound
}

func (r *fakeManagedThreadRepo) SaveExternalRef(ctx context.Context, thread *model.ManagedThread) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	for _, stored := range r.stored {
		if stored.ID == thread.ID {
			stored.ExternalRef = thread.ExternalRef
			return nil
		}
	}
	return model.ErrNotFound
}

func (r *fakeManagedThreadRepo) SaveState(ctx context.Context, thread *model.ManagedThread) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	for _, stored := range r.stored {
		if stored.ID == thread.ID {
			if !stored.IsOpen() {
				return model.ErrTaskClosed
			}
			stored.Status, stored.AutoRoundCount, stored.LastTriageMessageID = thread.Status, thread.AutoRoundCount, thread.LastTriageMessageID
			stored.CompletedAt, stored.ClosedAt, stored.CloseReason = thread.CompletedAt, thread.ClosedAt, thread.CloseReason
			return nil
		}
	}
	return model.ErrNotFound
}

func (r *fakeManagedThreadRepo) SaveReopened(ctx context.Context, thread *model.ManagedThread, from model.ManagedThreadStatus) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	for _, stored := range r.stored {
		if stored.ID == thread.ID {
			if stored.Status != from {
				return model.ErrTaskChanged
			}
			stored.Status, stored.AutoRoundCount, stored.LastTriageMessageID = thread.Status, thread.AutoRoundCount, thread.LastTriageMessageID
			stored.CompletedAt, stored.ClosedAt, stored.CloseReason = thread.CompletedAt, thread.ClosedAt, thread.CloseReason
			return nil
		}
	}
	return model.ErrNotFound
}

func (r *fakeManagedThreadRepo) find(match func(*model.ManagedThread) bool) (*model.ManagedThread, error) {
	for i := len(r.stored) - 1; i >= 0; i-- {
		if match(r.stored[i]) {
			clone := *r.stored[i]
			return &clone, nil
		}
	}
	return nil, model.ErrNotFound
}

func (r *fakeManagedThreadRepo) Get(ctx context.Context, id int64) (*model.ManagedThread, error) {
	return r.find(func(t *model.ManagedThread) bool { return t.ID == id })
}

func (r *fakeManagedThreadRepo) GetByThreadRootID(ctx context.Context, root string) (*model.ManagedThread, error) {
	return r.find(func(t *model.ManagedThread) bool { return t.ThreadRootID == root })
}

func (r *fakeManagedThreadRepo) GetBySessionID(ctx context.Context, sessionID string) (*model.ManagedThread, error) {
	return r.find(func(t *model.ManagedThread) bool { return sessionID != "" && t.SessionID == sessionID })
}

func (r *fakeManagedThreadRepo) List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error) {
	var list []*model.ManagedThread
	for i := len(r.stored) - 1; i >= 0; i-- {
		t := r.stored[i]
		if (query.DirectionID == 0 || t.DirectionID == query.DirectionID) && slices.Contains(query.Statuses, t.Status) &&
			(!query.Unclaimed || t.SessionID == "") {
			clone := *t
			list = append(list, &clone)
		}
	}
	return list, nil
}

type fakeThreadMessenger struct {
	posts   []*model.ThreadPost
	err     error
	nextID  int
	started []string
}

func (m *fakeThreadMessenger) StartThread(ctx context.Context, post *model.ThreadPost) (*model.ThreadStart, error) {
	m.posts = append(m.posts, post)
	if m.err != nil {
		return nil, m.err
	}
	m.nextID++
	root := fmt.Sprintf("om_root_%d", m.nextID)
	m.started = append(m.started, root)
	return &model.ThreadStart{RootMessageID: root}, nil
}

func (m *fakeThreadMessenger) SendToThread(ctx context.Context, post *model.ThreadPost) (string, error) {
	m.posts = append(m.posts, post)
	if m.err != nil {
		return "", m.err
	}
	m.nextID++
	return fmt.Sprintf("om_msg_%d", m.nextID), nil
}

type fakeSessionRecycler struct {
	closed  []string
	running bool
	err     error
	// resumed are the sessions asked to resume; resumable says whether botmux had them closed.
	resumed   []string
	resumable bool
	resumeErr error
}

func (r *fakeSessionRecycler) CloseSession(ctx context.Context, sessionID string) (bool, error) {
	r.closed = append(r.closed, sessionID)
	return r.running, r.err
}

func (r *fakeSessionRecycler) ResumeSession(ctx context.Context, sessionID string) (bool, error) {
	r.resumed = append(r.resumed, sessionID)
	return r.resumable, r.resumeErr
}

type fakeBotOpenIDReader struct {
	openIDMap map[string]string
	appIDs    []string
}

func (r *fakeBotOpenIDReader) ReadBotOpenIDs(appID string) (map[string]string, error) {
	r.appIDs = append(r.appIDs, appID)
	return r.openIDMap, nil
}

type fakeBotProfileRepo struct {
	profiles []*model.BotProfile
}

func (r *fakeBotProfileRepo) List(ctx context.Context) ([]*model.BotProfile, error) {
	return r.profiles, nil
}

// fakeSessionItems closes the pending decision items of a session when its task closes and marks them handled when the
// user replies; the task service calls nothing else of the item service.
type fakeSessionItems struct {
	service.DecisionItemService
	closed    []string
	handled   []string
	count     int
	handleErr error
}

func (c *fakeSessionItems) CloseSessionItems(ctx context.Context, sessionID string) (int, error) {
	c.closed = append(c.closed, sessionID)
	return c.count, nil
}

func (c *fakeSessionItems) HandleSessionItems(ctx context.Context, sessionID string) (int, error) {
	c.handled = append(c.handled, sessionID)
	if c.handleErr != nil {
		return 0, c.handleErr
	}
	return c.count, nil
}

type taskFixture struct {
	service    *service_impl.TaskServiceImpl
	directions *fakeDirectionRepo
	threads    *fakeManagedThreadRepo
	messenger  *fakeThreadMessenger
	recycler   *fakeSessionRecycler
	sessions   *fakeSessionLister
	asker      *fakeAsker
	items      *fakeSessionItems
	events     *fakeEventPublisher
	notes      *fakeNotesStore
}

func claudeProfile() *model.BotProfile {
	return &model.BotProfile{BotAppID: "cli_claude", Name: "Claude", Harness: "claude-code", Provider: "anthropic", Strengths: []string{"coding"}}
}

func codexProfile() *model.BotProfile {
	return &model.BotProfile{BotAppID: "cli_codex", Name: "Codex", OpenID: "ou_codex", Harness: "codex", Provider: "openai", Strengths: []string{"review"}}
}

func newTaskFixture(t *testing.T, profiles ...*model.BotProfile) *taskFixture {
	t.Helper()
	directionService, directions := newTestService(t, "proj")
	directions.stored[0].Description = "美区延迟"
	f := &taskFixture{
		directions: directions,
		threads:    &fakeManagedThreadRepo{},
		messenger:  &fakeThreadMessenger{},
		recycler:   &fakeSessionRecycler{running: true, resumable: true},
		sessions:   &fakeSessionLister{},
		asker:      &fakeAsker{answer: `{"bot": 2, "reason": "擅长评审"}`},
		items:      &fakeSessionItems{count: 2},
		events:     &fakeEventPublisher{},
		notes:      newFakeNotesStore(),
	}
	f.service = &service_impl.TaskServiceImpl{
		ManagedThreadRepo:   f.threads,
		DirectionRepo:       directions,
		BotProfileRepo:      &fakeBotProfileRepo{},
		DirectionService:    directionService,
		DecisionItemService: f.items,
		NotesStore:          f.notes,
		Messenger:           f.messenger,
		Recycler:            f.recycler,
		SessionLister:       f.sessions,
		OpenIDReader:        &fakeBotOpenIDReader{openIDMap: map[string]string{"claude": "ou_claude"}},
		Asker:               f.asker,
		Events:              f.events,
		Config:              &model.Config{KowalskiBotAppID: "cli_kowalski", WorkChatID: "oc_work", BotProfiles: profiles},
		Now:                 func() time.Time { return time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC) },
	}
	return f
}

func workerSession(root, botAppID string) *model.Session {
	return &model.Session{ID: workerSessionID, BotAppID: botAppID, RootMessageID: root, ThreadID: "omt_1", Link: "https://chat.example.com/thread/1"}
}

func taskStart(t *testing.T, botRef string) *model.TaskStart {
	t.Helper()
	start, err := model.NewTaskStart("proj", "补单测", "给 sync 补单测", botRef, "", "")
	require.NoError(t, err)
	return start
}

// TestTaskServiceImplRoute covers:
// - when only one bot can take the task, picks it without asking the LLM
// - when several bots can take the task, asks the LLM with a strict schema, the task, the direction and the bots by number, and picks the bot it numbers
// - when the LLM numbers a bot that is not there, returns an error
// - when config.json lists no bots, picks from bot_profiles.json
// - when no file lists a bot, returns ErrNoBotProfiles
func TestTaskServiceImplRoute(t *testing.T) {
	ctx := context.Background()
	t.Run("when only one bot can take the task, picks it without asking the LLM", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())

		route, err := f.service.Route(ctx, "写代码", "")

		require.NoError(t, err)
		assert.Equal(t, "cli_claude", route.Bot.BotAppID)
		assert.False(t, route.ByLLM)
		assert.Empty(t, f.asker.prompts)
	})
	t.Run("when several bots can take the task, asks the LLM with a strict schema, the task, the direction and the bots by number, and picks the bot it numbers", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile(), codexProfile())

		route, err := f.service.Route(ctx, "评审这个 MR", "proj")

		require.NoError(t, err)
		assert.Equal(t, "cli_codex", route.Bot.BotAppID)
		assert.Equal(t, "擅长评审", route.Reason)
		assert.True(t, route.ByLLM)
		assert.Contains(t, f.asker.prompt, `"task":"评审这个 MR"`)
		assert.Contains(t, f.asker.prompt, `"description":"美区延迟"`)
		assert.Contains(t, f.asker.prompt, `"number":2,"name":"Codex"`)
		assert.NotContains(t, f.asker.prompt, "cli_codex")
	})
	t.Run("when the LLM numbers a bot that is not there, returns an error", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile(), codexProfile())
		f.asker.answer = `{"bot": 3, "reason": "?"}`

		_, err := f.service.Route(ctx, "写代码", "")

		assert.ErrorContains(t, err, "not one of the 2 bots")
	})
	t.Run("when config.json lists no bots, picks from bot_profiles.json", func(t *testing.T) {
		f := newTaskFixture(t)
		f.service.BotProfileRepo = &fakeBotProfileRepo{profiles: []*model.BotProfile{codexProfile()}}

		route, err := f.service.Route(ctx, "评审", "")

		require.NoError(t, err)
		assert.Equal(t, "cli_codex", route.Bot.BotAppID)
	})
	t.Run("when no file lists a bot, returns ErrNoBotProfiles", func(t *testing.T) {
		f := newTaskFixture(t)

		_, err := f.service.Route(ctx, "写代码", "")

		assert.ErrorIs(t, err, model.ErrNoBotProfiles)
	})
}

// TestTaskServiceImplStart covers:
// - when the bot is named, posts the brief as the Kowalski bot in the work chat to the bot, with the open id the Kowalski bot's app gives it
// - when the brief goes out, it names the task, the direction, the notes file and the rule that only Kowalski mentions the user
// - when the thread is open, stores the task as active in the direction with its root message and tells the dashboard
// - when no bot is named, posts to the bot the route picks and returns the route
// - when botmux already runs the bot's session in the thread, binds it and puts it in the direction
// - when the Kowalski bot or the work chat is not set, returns why and posts nothing
// - when the direction does not exist, returns ErrNotFound and posts nothing
// - when the open id of the bot is unknown, returns ErrNoOpenID and posts nothing
// - when botmux fails to post, returns its error and stores nothing
func TestTaskServiceImplStart(t *testing.T) {
	ctx := context.Background()
	t.Run("when the bot is named, posts the brief as the Kowalski bot in the work chat to the bot, with the open id the Kowalski bot's app gives it", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile(), codexProfile())

		_, err := f.service.Start(ctx, taskStart(t, "claude"))

		require.NoError(t, err)
		require.Len(t, f.messenger.posts, 1)
		post := f.messenger.posts[0]
		assert.Equal(t, "cli_kowalski", post.SenderBotAppID)
		assert.Equal(t, "oc_work", post.ChatID)
		assert.Empty(t, post.RootMessageID)
		assert.Equal(t, "cli_claude", post.Worker.BotAppID)
		assert.Equal(t, "ou_claude", post.Worker.OpenID)
		assert.Empty(t, f.asker.prompts)
	})
	t.Run("when the brief goes out, it names the task, the direction, the notes file and the rule that only Kowalski mentions the user", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.directions.stored[0].NotesFile = "proj"
		f.notes.fileMap["proj"] = "# proj\n\n## 现状\n延迟已降到 50ms\n"

		_, err := f.service.Start(ctx, taskStart(t, ""))

		require.NoError(t, err)
		brief := f.messenger.posts[0].Text
		assert.Contains(t, brief, "【Kowalski 托管任务】补单测")
		assert.Contains(t, brief, "任务目标：\n给 sync 补单测")
		assert.Contains(t, brief, "方向：proj")
		assert.Contains(t, brief, "方向描述：美区延迟")
		assert.Contains(t, brief, "方向笔记：/vault/directions/proj.md")
		assert.Contains(t, brief, "延迟已降到 50ms")
		assert.Contains(t, brief, "只有 Kowalski 能 @用户")
		assert.Contains(t, brief, "--no-mention")
	})
	t.Run("when the thread is open, stores the task as active in the direction with its root message and tells the dashboard", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())

		started, err := f.service.Start(ctx, taskStart(t, "cli_claude"))

		require.NoError(t, err)
		require.Len(t, f.threads.stored, 1)
		stored := f.threads.stored[0]
		assert.Equal(t, started.Thread.ID, stored.ID)
		assert.Equal(t, f.directions.stored[0].ID, stored.DirectionID)
		assert.Equal(t, threadRoot, stored.ThreadRootID)
		assert.Equal(t, "oc_work", stored.ChatID)
		assert.Equal(t, "cli_claude", stored.WorkerBotAppID)
		assert.Equal(t, "Claude", stored.WorkerBotName)
		assert.Equal(t, "补单测", stored.TaskTitle)
		assert.Equal(t, model.ManagedThreadActive, stored.Status)
		assert.Empty(t, stored.SessionID)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
	})
	t.Run("when no bot is named, posts to the bot the route picks and returns the route", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile(), codexProfile())

		started, err := f.service.Start(ctx, taskStart(t, ""))

		require.NoError(t, err)
		require.NotNil(t, started.Route)
		assert.Equal(t, "cli_codex", started.Route.Bot.BotAppID)
		assert.Equal(t, "ou_codex", f.messenger.posts[0].Worker.OpenID)
		assert.Contains(t, f.asker.prompt, "补单测\\n给 sync 补单测")
		assert.Equal(t, []llm.CallScope{{DirectionID: f.directions.stored[0].ID}}, f.asker.scopes, "the route is about the task's direction")
	})
	t.Run("when botmux already runs the bot's session in the thread, binds it and puts it in the direction", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_codex"), workerSession(threadRoot, "cli_claude")}

		started, err := f.service.Start(ctx, taskStart(t, "Claude"))

		require.NoError(t, err)
		assert.Equal(t, workerSessionID, started.Thread.SessionID)
		assert.Equal(t, "omt_1", started.Thread.ThreadID)
		assert.Equal(t, "https://chat.example.com/thread/1", started.Thread.ThreadLink)
		assert.Equal(t, workerSessionID, f.threads.stored[0].SessionID)
		assert.Equal(t, []string{workerSessionID}, f.directions.stored[0].SessionIDs)
	})
	t.Run("when the Kowalski bot or the work chat is not set, returns why and posts nothing", func(t *testing.T) {
		for _, c := range []struct {
			config *model.Config
			err    error
		}{
			{&model.Config{WorkChatID: "oc_work"}, model.ErrNoKowalskiBot},
			{&model.Config{KowalskiBotAppID: "cli_kowalski"}, model.ErrNoWorkChat},
		} {
			f := newTaskFixture(t, claudeProfile())
			c.config.BotProfiles = f.service.Config.BotProfiles
			f.service.Config = c.config

			_, err := f.service.Start(ctx, taskStart(t, "claude"))

			assert.ErrorIs(t, err, c.err)
			assert.Empty(t, f.messenger.posts)
		}
	})
	t.Run("when the direction does not exist, returns ErrNotFound and posts nothing", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		start := taskStart(t, "claude")
		start.Direction = "nope"

		_, err := f.service.Start(ctx, start)

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.Empty(t, f.messenger.posts)
	})
	t.Run("when the open id of the bot is unknown, returns ErrNoOpenID and posts nothing", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.service.OpenIDReader = &fakeBotOpenIDReader{openIDMap: map[string]string{"Codex": "ou_codex"}}

		_, err := f.service.Start(ctx, taskStart(t, "claude"))

		assert.ErrorIs(t, err, model.ErrNoOpenID)
		assert.Empty(t, f.messenger.posts)
	})
	t.Run("when botmux fails to post, returns its error and stores nothing", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.messenger.err = fmt.Errorf("%w: post refused", model.ErrBotmuxCallFailed)

		_, err := f.service.Start(ctx, taskStart(t, "claude"))

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.Empty(t, f.threads.stored)
	})
}

func startedTask(t *testing.T, f *taskFixture) *model.ManagedThread {
	t.Helper()
	started, err := f.service.Start(context.Background(), taskStart(t, "claude"))
	require.NoError(t, err)
	f.messenger.posts = nil
	f.events.events = nil
	return started.Thread
}

// TestTaskServiceImplSend covers:
// - when the task is open, posts the text with its kind into the task's thread to the bot, and returns the message id
// - when the task is found by the root message of its thread or by its session, sends to it
// - when the user replies, ends the rounds Kowalski answered alone and takes a task waiting for the user back to active
// - when Kowalski answers, keeps the task waiting for the user and the rounds counted
// - when the user replies to a task bound to its session, marks the session's pending decision items handled and counts them
// - when Kowalski adds background, answers or pushes back, leaves the session's decision items pending
// - when the task has no session yet, the user's reply marks no decision item handled
// - when marking the decision items handled fails, says the reply is posted
// - when the task is closed, returns ErrTaskClosed and posts nothing
// - when the text is empty, returns ErrEmptyTaskMessage
// - when no task matches, returns ErrNotFound
func TestTaskServiceImplSend(t *testing.T) {
	ctx := context.Background()
	t.Run("when the task is open, posts the text with its kind into the task's thread to the bot, and returns the message id", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		thread := startedTask(t, f)

		sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendPushback, Text: "测试没覆盖关闭路径"})

		require.NoError(t, err)
		require.Len(t, f.messenger.posts, 1)
		post := f.messenger.posts[0]
		assert.Equal(t, thread.ThreadRootID, post.RootMessageID)
		assert.Equal(t, "oc_work", post.ChatID)
		assert.Equal(t, "cli_kowalski", post.SenderBotAppID)
		assert.Equal(t, "ou_claude", post.Worker.OpenID)
		assert.Equal(t, "【打回修改】\n测试没覆盖关闭路径", post.Text)
		assert.Equal(t, "om_msg_2", sent.MessageID)
		assert.Equal(t, []model.EventType{model.EventTasksUpdated}, f.events.types())
	})
	t.Run("when the task is found by the root message of its thread or by its session, sends to it", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		thread := startedTask(t, f)

		for _, ref := range []string{threadRoot, workerSessionID} {
			sent, err := f.service.Send(ctx, ref, &model.TaskSend{Kind: model.SendContext, Text: "背景"})

			require.NoError(t, err)
			assert.Equal(t, thread.ID, sent.Thread.ID)
		}
	})
	t.Run("when the user replies, ends the rounds Kowalski answered alone and takes a task waiting for the user back to active", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		thread := startedTask(t, f)
		thread.AutoRoundCount = 3
		require.NoError(t, thread.WaitForUser(""))
		require.NoError(t, f.threads.SaveState(ctx, thread))

		sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "用方案 B"})

		require.NoError(t, err)
		assert.Equal(t, model.ManagedThreadActive, sent.Thread.Status)
		assert.Equal(t, 0, f.threads.stored[0].AutoRoundCount)
		assert.Equal(t, model.ManagedThreadActive, f.threads.stored[0].Status)
		assert.Equal(t, "【用户回复】\n用方案 B", f.messenger.posts[0].Text)
	})
	t.Run("when Kowalski answers, keeps the task waiting for the user and the rounds counted", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		thread := startedTask(t, f)
		thread.AutoRoundCount = 2
		require.NoError(t, thread.WaitForUser(""))
		require.NoError(t, f.threads.SaveState(ctx, thread))

		_, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendAnswer, Text: "按文档里的约定来"})

		require.NoError(t, err)
		assert.Equal(t, 2, f.threads.stored[0].AutoRoundCount)
		assert.Equal(t, model.ManagedThreadWaitingUser, f.threads.stored[0].Status)
	})
	t.Run("when the user replies to a task bound to its session, marks the session's pending decision items handled and counts them", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)

		sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "用方案 B"})

		require.NoError(t, err)
		assert.Equal(t, []string{workerSessionID}, f.items.handled)
		assert.Equal(t, 2, sent.HandledItems)
	})
	t.Run("when Kowalski adds background, answers or pushes back, leaves the session's decision items pending", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)

		for _, kind := range []model.SendKind{model.SendContext, model.SendAnswer, model.SendPushback} {
			sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: kind, Text: "按文档里的约定来"})

			require.NoError(t, err)
			assert.Zero(t, sent.HandledItems)
		}
		assert.Empty(t, f.items.handled)
	})
	t.Run("when the task has no session yet, the user's reply marks no decision item handled", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)

		sent, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "用方案 B"})

		require.NoError(t, err)
		assert.Empty(t, f.items.handled)
		assert.Zero(t, sent.HandledItems)
	})
	t.Run("when marking the decision items handled fails, says the reply is posted", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)
		f.items.handleErr = errors.New("database is locked")

		_, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendUserReply, Text: "用方案 B"})

		assert.ErrorContains(t, err, "database is locked")
		assert.ErrorContains(t, err, "message om_msg_2 is posted to task 1")
		assert.Len(t, f.messenger.posts, 1)
	})
	t.Run("when the task is closed, returns ErrTaskClosed and posts nothing", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)
		_, err := f.service.Close(ctx, "1", "done")
		require.NoError(t, err)

		_, err = f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendContext, Text: "还有一件事"})

		assert.ErrorIs(t, err, model.ErrTaskClosed)
		assert.Empty(t, f.messenger.posts)
	})
	t.Run("when the text is empty, returns ErrEmptyTaskMessage", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)

		_, err := f.service.Send(ctx, "1", &model.TaskSend{Kind: model.SendContext, Text: "  "})

		assert.ErrorIs(t, err, model.ErrEmptyTaskMessage)
	})
	t.Run("when no task matches, returns ErrNotFound", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())

		_, err := f.service.Send(ctx, "om_unknown", &model.TaskSend{Kind: model.SendContext, Text: "hi"})

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestTaskServiceImplClose covers:
// - when the task has a session, closes the session, the task with its reason and the pending items of the session
// - when the task has no session yet but botmux runs it, binds and closes it
// - when botmux no longer runs the session, closes the task and says the session was not closed now
// - when the task is already closed, leaves it as it was
// - when botmux fails to close the session, returns its error and leaves the task open
func TestTaskServiceImplClose(t *testing.T) {
	ctx := context.Background()
	t.Run("when the task has a session, closes the session, the task with its reason and the pending items of the session", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)

		closure, err := f.service.Close(ctx, "1", "交付完成")

		require.NoError(t, err)
		assert.Equal(t, []string{workerSessionID}, f.recycler.closed)
		assert.True(t, closure.SessionClosed)
		assert.Equal(t, 2, closure.ClosedItems)
		assert.Equal(t, []string{workerSessionID}, f.items.closed)
		stored := f.threads.stored[0]
		assert.Equal(t, model.ManagedThreadClosed, stored.Status)
		assert.Equal(t, "交付完成", stored.CloseReason)
		assert.Equal(t, time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC), stored.ClosedAt)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
	})
	t.Run("when the task has no session yet but botmux runs it, binds and closes it", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}

		closure, err := f.service.Close(ctx, threadRoot, "")

		require.NoError(t, err)
		assert.Equal(t, workerSessionID, closure.Thread.SessionID)
		assert.Equal(t, []string{workerSessionID}, f.recycler.closed)
	})
	t.Run("when botmux no longer runs the session, closes the task and says the session was not closed now", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)
		f.recycler.running = false

		closure, err := f.service.Close(ctx, "1", "")

		require.NoError(t, err)
		assert.False(t, closure.SessionClosed)
		assert.Equal(t, model.ManagedThreadClosed, f.threads.stored[0].Status)
	})
	t.Run("when the task is already closed, leaves it as it was", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)
		_, err := f.service.Close(ctx, "1", "first")
		require.NoError(t, err)
		f.recycler.closed = nil

		closure, err := f.service.Close(ctx, "1", "second")

		require.NoError(t, err)
		assert.True(t, closure.AlreadyClosed)
		assert.Empty(t, f.recycler.closed)
		assert.Equal(t, "first", f.threads.stored[0].CloseReason)
	})
	t.Run("when botmux fails to close the session, returns its error and leaves the task open", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
		startedTask(t, f)
		f.recycler.err = errors.New("daemon offline")

		_, err := f.service.Close(ctx, "1", "")

		assert.ErrorContains(t, err, "daemon offline")
		assert.Equal(t, model.ManagedThreadActive, f.threads.stored[0].Status)
		assert.Empty(t, f.items.closed)
	})
}

// TestTaskServiceImplClaimSessions covers:
// - when botmux lists the bot's session in an open task's thread, binds it, puts it in the task's direction and tells the dashboard
// - when a session is another bot's or in another thread, binds nothing
// - when the task is closed or already bound, leaves it as it is
// - when another kow bound the task after it was read, keeps the stored session and puts nothing in the direction
func TestTaskServiceImplClaimSessions(t *testing.T) {
	ctx := context.Background()
	t.Run("when botmux lists the bot's session in an open task's thread, binds it, puts it in the task's direction and tells the dashboard", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)

		claimed, err := f.service.ClaimSessions(ctx, []*model.Session{workerSession(threadRoot, "cli_claude")})

		require.NoError(t, err)
		require.Len(t, claimed, 1)
		assert.Equal(t, workerSessionID, f.threads.stored[0].SessionID)
		assert.Equal(t, []string{workerSessionID}, f.directions.stored[0].SessionIDs)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
	})
	t.Run("when a session is another bot's or in another thread, binds nothing", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)

		claimed, err := f.service.ClaimSessions(ctx, []*model.Session{workerSession(threadRoot, "cli_codex"), workerSession("om_other", "cli_claude")})

		require.NoError(t, err)
		assert.Empty(t, claimed)
		assert.Empty(t, f.threads.stored[0].SessionID)
		assert.Empty(t, f.directions.stored[0].SessionIDs)
	})
	t.Run("when the task is closed or already bound, leaves it as it is", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)
		_, err := f.service.Close(ctx, "1", "")
		require.NoError(t, err)

		claimed, err := f.service.ClaimSessions(ctx, []*model.Session{workerSession(threadRoot, "cli_claude")})

		require.NoError(t, err)
		assert.Empty(t, claimed)
		assert.Empty(t, f.threads.stored[0].SessionID)
	})
	t.Run("when another kow bound the task after it was read, keeps the stored session and puts nothing in the direction", func(t *testing.T) {
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)
		f.service.ManagedThreadRepo = &bindingRepo{fakeManagedThreadRepo: f.threads, sessionID: "bound-elsewhere"}

		claimed, err := f.service.ClaimSessions(ctx, []*model.Session{workerSession(threadRoot, "cli_claude")})

		require.NoError(t, err)
		assert.Empty(t, claimed)
		assert.Equal(t, "bound-elsewhere", f.threads.stored[0].SessionID)
		assert.Empty(t, f.directions.stored[0].SessionIDs)
	})
}

// bindingRepo lists the tasks, then binds them to another session before the claim stores, as another kow would.
type bindingRepo struct {
	*fakeManagedThreadRepo
	sessionID string
}

func (r *bindingRepo) List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error) {
	threads, err := r.fakeManagedThreadRepo.List(ctx, query)
	for _, stored := range r.stored {
		stored.SessionID = r.sessionID
	}
	return threads, err
}

// TestTaskServiceImplList covers:
// - when asked for the open tasks of a direction, returns them newest first
func TestTaskServiceImplList(t *testing.T) {
	t.Run("when asked for the open tasks of a direction, returns them newest first", func(t *testing.T) {
		ctx := context.Background()
		f := newTaskFixture(t, claudeProfile())
		startedTask(t, f)
		startedTask(t, f)
		_, err := f.service.Close(ctx, "1", "")
		require.NoError(t, err)

		threads, err := f.service.List(ctx, &model.ManagedThreadQuery{DirectionID: f.directions.stored[0].ID, Statuses: model.OpenManagedThreadStatuses()})

		require.NoError(t, err)
		require.Len(t, threads, 1)
		assert.Equal(t, int64(2), threads[0].ID)
		assert.True(t, strings.HasPrefix(threads[0].ThreadRootID, "om_root_"))
	})
}

// TestTaskServiceImplRecycleDueTasks covers:
// - when a delivered task waited less than the recycle delay, leaves it
// - when a delivered task waited the recycle delay with no message, closes its session, the task and its items for the auto recycle reason
// - when the task's session wrote or received a message after the delivery, takes the task back to work and does not close it
// - when the recycle delay is configured, closes by it
// - when a task is not delivered, leaves it whatever its age
func TestTaskServiceImplRecycleDueTasks(t *testing.T) {
	ctx := context.Background()
	newFixture := func(t *testing.T, deliveredAgo time.Duration) (*taskFixture, *fakeMessageRepo) {
		t.Helper()
		f := newTaskFixture(t, claudeProfile())
		messages := newFakeMessageRepo()
		f.service.MessageRepo = messages
		now := f.service.Now()
		require.NoError(t, f.threads.Create(ctx, &model.ManagedThread{
			ThreadRootID: threadRoot, SessionID: workerSessionID, WorkerBotAppID: "cli_claude", TaskTitle: "补单测",
			Status: model.ManagedThreadCompleted, CompletedAt: now.Add(-deliveredAgo),
		}))
		messages.sessionMessages = []*model.SessionMessage{{Message: model.Message{SessionID: workerSessionID, ID: "m1", Sender: model.SenderSession, At: now.Add(-deliveredAgo - time.Minute)}}}
		return f, messages
	}
	t.Run("when a delivered task waited less than the recycle delay, leaves it", func(t *testing.T) {
		f, _ := newFixture(t, 29*time.Minute)

		report, err := f.service.RecycleDueTasks(ctx)

		require.NoError(t, err)
		assert.Empty(t, report.Closed)
		assert.Empty(t, f.recycler.closed)
		assert.Equal(t, model.ManagedThreadCompleted, f.threads.stored[0].Status)
	})
	t.Run("when a delivered task waited the recycle delay with no message, closes its session, the task and its items for the auto recycle reason", func(t *testing.T) {
		f, _ := newFixture(t, 30*time.Minute)

		report, err := f.service.RecycleDueTasks(ctx)

		require.NoError(t, err)
		require.Len(t, report.Closed, 1)
		assert.True(t, report.Closed[0].SessionClosed)
		assert.Equal(t, []string{workerSessionID}, f.recycler.closed)
		assert.Equal(t, []string{workerSessionID}, f.items.closed)
		stored := f.threads.stored[0]
		assert.Equal(t, model.ManagedThreadClosed, stored.Status)
		assert.Equal(t, model.AutoRecycleReason, stored.CloseReason)
	})
	t.Run("when the task's session wrote or received a message after the delivery, takes the task back to work and does not close it", func(t *testing.T) {
		f, messages := newFixture(t, time.Hour)
		messages.humanMessages = []*model.HumanMessage{{Message: model.Message{SessionID: workerSessionID, ID: "h1", Sender: model.SenderHuman, At: f.service.Now().Add(-10 * time.Minute)}}}

		report, err := f.service.RecycleDueTasks(ctx)

		require.NoError(t, err)
		assert.Empty(t, report.Closed)
		require.Len(t, report.Resumed, 1)
		assert.Empty(t, f.recycler.closed)
		stored := f.threads.stored[0]
		assert.Equal(t, model.ManagedThreadActive, stored.Status)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
	})
	t.Run("when the recycle delay is configured, closes by it", func(t *testing.T) {
		f, _ := newFixture(t, 11*time.Minute)
		f.service.Config.RecycleDelay = 10 * time.Minute

		report, err := f.service.RecycleDueTasks(ctx)

		require.NoError(t, err)
		assert.Len(t, report.Closed, 1)
	})
	t.Run("when a task is not delivered, leaves it whatever its age", func(t *testing.T) {
		f, _ := newFixture(t, 2*time.Hour)
		f.threads.stored[0].Status = model.ManagedThreadWaitingUser

		report, err := f.service.RecycleDueTasks(ctx)

		require.NoError(t, err)
		assert.Empty(t, report.Closed)
		assert.Empty(t, report.Resumed)
	})
}
