package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeUserMessenger struct {
	sent []*sentNotice
	err  error
}

type sentNotice struct {
	botAppID   string
	userOpenID string
	notice     *model.UrgentNotice
}

func (m *fakeUserMessenger) SendToUser(ctx context.Context, botAppID, userOpenID string, notice *model.UrgentNotice) error {
	m.sent = append(m.sent, &sentNotice{botAppID: botAppID, userOpenID: userOpenID, notice: notice})
	return m.err
}

type fakeAppUserOpenIDReader struct {
	openID string
}

func (r *fakeAppUserOpenIDReader) ReadAppUserOpenID(appID, userOpenID string) (string, error) {
	return r.openID, nil
}

// fakeSessionSyncer syncs the task's session as the test says, such as a message that reached the thread while the LLM
// decided.
type fakeSessionSyncer struct {
	service.MessageSyncService
	synced []string
	onSync func()
	err    error
}

func (s *fakeSessionSyncer) SyncSession(ctx context.Context, sessionID string) error {
	s.synced = append(s.synced, sessionID)
	if s.onSync != nil {
		s.onSync()
	}
	return s.err
}

type triageFixture struct {
	*taskFixture
	triage      *service_impl.TriageServiceImpl
	itemService *service_impl.DecisionItemServiceImpl
	syncer      *fakeSessionSyncer
	inbox       *fakeInboxRepo
	messages    *fakeMessageRepo
	items       *fakeDecisionItemRepo
	messenger   *fakeUserMessenger
	llm         *fakeAsker
	now         time.Time
	answers     []string
}

// newTriageFixture has task 1 of direction proj running in Claude's session, started an hour ago, with no message of
// the bot yet; the LLM answers what answer queues, in order.
func newTriageFixture(t *testing.T) *triageFixture {
	t.Helper()
	tasks := newTaskFixture(t, claudeProfile())
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	tasks.service.Now = func() time.Time { return now }
	f := &triageFixture{
		taskFixture: tasks, messages: newFakeMessageRepo(), items: newFakeDecisionItemRepo(), messenger: &fakeUserMessenger{}, now: now,
		syncer: &fakeSessionSyncer{}, inbox: newFakeInboxRepo(),
	}
	f.llm = &fakeAsker{reply: func(string) string {
		if len(f.answers) == 0 {
			return `{"decision":"ignore","reply_to_worker":"","basis":"","user_action":"none","headline":"","summary":"","urgent":false}`
		}
		answer := f.answers[0]
		f.answers = f.answers[1:]
		return answer
	}}
	tasks.service.MessageRepo = f.messages
	require.NoError(t, tasks.threads.Create(context.Background(), &model.ManagedThread{
		DirectionID: tasks.directions.stored[0].ID, ThreadRootID: threadRoot, ThreadLink: "https://chat.example.com/thread/1",
		SessionID: workerSessionID, WorkerBotAppID: "cli_claude", WorkerBotName: "Claude", TaskTitle: "补单测", TaskGoal: "给 sync 补单测",
		Status: model.ManagedThreadActive, CreatedAt: now.Add(-time.Hour),
	}))
	itemService := &service_impl.DecisionItemServiceImpl{DecisionItemRepo: f.items, MessageRepo: f.messages, SessionLister: tasks.sessions, Events: tasks.events, Tasks: tasks.service}
	f.itemService = itemService
	f.triage = &service_impl.TriageServiceImpl{
		ManagedThreadRepo:   tasks.threads,
		MessageRepo:         f.messages,
		InboxRepo:           f.inbox,
		MessageSyncService:  f.syncer,
		DirectionRepo:       tasks.directions,
		NotesStore:          tasks.notes,
		TaskService:         tasks.service,
		DecisionItemService: itemService,
		UserMessenger:       f.messenger,
		UserOpenIDReader:    &fakeAppUserOpenIDReader{},
		Asker:               f.llm,
		Events:              tasks.events,
		Config:              &model.Config{KowalskiBotAppID: "cli_kowalski", UserOpenID: "ou_user", KowalskiUserOpenID: "ou_user_in_kowalski"},
		Now:                 func() time.Time { return now },
	}
	return f
}

// say adds a final message of the bot sent the given time before now.
func (f *triageFixture) say(id, text string, ago time.Duration) {
	f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{
		Message:      model.Message{SessionID: workerSessionID, ID: id, Sender: model.SenderSession, At: f.now.Add(-ago), Text: text},
		ResponseKind: "final",
		Needs:        model.NeedsDecide,
	})
}

func (f *triageFixture) userSays(id string, ago time.Duration) {
	f.messages.humanMessages = append(f.messages.humanMessages, &model.HumanMessage{
		Message: model.Message{SessionID: workerSessionID, ID: id, Sender: model.SenderHuman, At: f.now.Add(-ago), Text: "我来看"},
	})
}

func (f *triageFixture) answer(decision, reply, basis, action, headline, summary string, urgent bool) {
	data, _ := json.Marshal(map[string]any{
		"decision": decision, "reply_to_worker": reply, "basis": basis, "user_action": action, "headline": headline, "summary": summary, "urgent": urgent,
	})
	f.answers = append(f.answers, string(data))
}

func (f *triageFixture) run(t *testing.T) *model.TriageReport {
	t.Helper()
	report, err := f.triage.Triage(context.Background(), 10)
	require.NoError(t, err)
	return report
}

func (f *triageFixture) task(t *testing.T) *model.ManagedThread {
	t.Helper()
	thread, err := f.threads.Get(context.Background(), 1)
	require.NoError(t, err)
	return thread
}

// TestTriageServiceImplTriage covers:
// - when the bot asks what the notes answer, Kowalski answers it in the thread with the basis and counts the round, without telling the user
// - when the bot hands over unfinished material, Kowalski sends it back saying what is missing and counts the round
// - when the bot only reports progress, Kowalski records the message and sends nothing
// - when the bot needs the user and it can wait, Kowalski puts the message on the queue with its summary and waits for the user, without a private message
// - when the bot needs the user urgently, Kowalski also tells the user in private as the Kowalski bot, the item is not sent again as an urgent notice and the dashboard hears urgent.raised
// - when the bot delivered, Kowalski marks the task completed and records the message
// - when the same message is triaged again, Kowalski does not ask the LLM again, and the one call was about the task's direction and session
// - when Kowalski already answered alone as many rounds as allowed, an answer or push back becomes asking the user, whatever the LLM decided
// - when the user answered the message in the thread, Kowalski leaves it, ends the rounds it answered alone and takes the task back to active
// - when the user wrote in the thread within the quiet window, Kowalski leaves the message for now, and takes it up once the window passed
// - when the user wrote in the thread after Kowalski last took a message up, the rounds Kowalski answered alone start again
// - when a delivered task's bot writes again, Kowalski takes the task back to work and tells the LLM it was delivered and when
// - when the LLM sees the task, it gets a strict schema with no empty enum value, the rule to ask the user at once to unblock a permission, the task, the direction with its notes and rules, the thread and the bot's message
// - when the config has no Kowalski user, Kowalski messages the open id botmux recorded for its app, else user_open_id
// - when the private message fails, the item stays on the queue and the error is returned
// - when the limit is reached, the remaining messages wait for the next pass, and a limit of 0 takes up nothing
// - when the LLM answers a decision kow does not know, nothing is posted and the task waits for the next pass
func TestTriageServiceImplTriage(t *testing.T) {
	t.Run("when the bot asks what the notes answer, Kowalski answers it in the thread with the basis and counts the round, without telling the user", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "用 gomock 还是 mockey？", time.Minute)
		f.answer("auto_answer", "用 mockey", "笔记规则：单测统一用 mockey", "none", "", "", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageAutoAnswer])
		require.Len(t, f.taskFixture.messenger.posts, 1)
		post := f.taskFixture.messenger.posts[0]
		assert.Equal(t, threadRoot, post.RootMessageID)
		assert.Equal(t, "【Kowalski 代答】\n用 mockey\n\n依据：笔记规则：单测统一用 mockey", post.Text)
		thread := f.task(t)
		assert.Equal(t, 1, thread.AutoRoundCount)
		assert.Equal(t, "m1", thread.LastTriageMessageID)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
		assert.Empty(t, f.messenger.sent)
		assert.Empty(t, f.items.items)
	})
	t.Run("when the bot hands over unfinished material, Kowalski sends it back saying what is missing and counts the round", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "方案好了，请拍板", time.Minute)
		f.answer("push_back", "缺方案对比和影响面，补上再来", "", "none", "", "", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriagePushBack])
		require.Len(t, f.taskFixture.messenger.posts, 1)
		assert.Equal(t, "【打回修改】\n缺方案对比和影响面，补上再来", f.taskFixture.messenger.posts[0].Text)
		assert.Equal(t, 1, f.task(t).AutoRoundCount)
	})
	t.Run("when the bot only reports progress, Kowalski records the message and sends nothing", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "收到，开始干", time.Minute)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageIgnore])
		assert.Empty(t, f.taskFixture.messenger.posts)
		assert.Equal(t, "m1", f.task(t).LastTriageMessageID)
		assert.Zero(t, f.task(t).AutoRoundCount)
	})
	t.Run("when the bot needs the user and it can wait, Kowalski puts the message on the queue with its summary and waits for the user, without a private message", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "要不要删旧表？", time.Minute)
		f.answer("escalate_to_user", "", "", "decide", "删不删旧表", "旧表无读流量；A 删 B 留；建议 A", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
		assert.Zero(t, report.UserNotified)
		item := f.items.items[workerSessionID+"/m1"]
		require.NotNil(t, item)
		assert.Equal(t, model.DecisionItemPending, item.Status)
		assert.Equal(t, model.NeedsDecide, item.Needs)
		assert.False(t, item.Urgent)
		assert.Equal(t, "删不删旧表", item.Summary.Title)
		assert.Equal(t, "旧表无读流量；A 删 B 留；建议 A", item.Summary.Ask)
		thread := f.task(t)
		assert.Equal(t, model.ManagedThreadWaitingUser, thread.Status)
		assert.Equal(t, "m1", thread.LastTriageMessageID)
		assert.Empty(t, f.messenger.sent)
		assert.Empty(t, f.taskFixture.messenger.posts)
		assert.Contains(t, f.events.types(), model.EventQueueUpdated)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
		assert.NotContains(t, f.events.types(), model.EventUrgentRaised)
	})
	t.Run("when the bot needs the user urgently, Kowalski also tells the user in private as the Kowalski bot, the item is not sent again as an urgent notice and the dashboard hears urgent.raised", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "没有读这篇文档的权限，需要你在话题里回一句让我以你的身份读", time.Minute)
		f.answer("escalate_to_user", "", "", "operate", "在话题里回一句放行读文档", "干活 AI 没有读文档的权限；请在话题里回一句，它的回合就能以你的身份读", true)

		report := f.run(t)

		assert.Equal(t, 1, report.UserNotified)
		item := f.items.items[workerSessionID+"/m1"]
		require.NotNil(t, item)
		assert.True(t, item.Urgent)
		assert.Equal(t, model.NeedsOperate, item.Needs)
		assert.Equal(t, model.ManagedThreadWaitingUser, f.task(t).Status)
		require.Len(t, f.messenger.sent, 1)
		sent := f.messenger.sent[0]
		assert.Equal(t, "cli_kowalski", sent.botAppID)
		assert.Equal(t, "ou_user_in_kowalski", sent.userOpenID)
		text := sent.notice.Text()
		for _, part := range []string{"【需要你操作】在话题里回一句放行读文档", "托管任务「补单测」（方向 proj，Claude 在做）", "请在话题里回一句", "https://chat.example.com/thread/1", "经 Kowalski 回复"} {
			assert.Contains(t, text, part)
		}
		assert.Regexp(t, `^kow-escalate-[0-9a-f]{24}$`, sent.notice.RequestID)
		assert.False(t, item.NeedsUrgentMessage(f.now))
		assert.Contains(t, f.events.types(), model.EventUrgentRaised)
	})
	t.Run("when the bot delivered, Kowalski marks the task completed and records the message", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "单测已合入，go test 全绿", time.Minute)
		f.answer("complete", "", "", "none", "", "", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageComplete])
		thread := f.task(t)
		assert.Equal(t, model.ManagedThreadCompleted, thread.Status)
		assert.Equal(t, f.now, thread.CompletedAt)
		assert.Equal(t, "m1", thread.LastTriageMessageID)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
	})
	t.Run("when the same message is triaged again, Kowalski does not ask the LLM again, and the one call was about the task's direction and session", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "用 gomock 还是 mockey？", time.Minute)
		f.answer("auto_answer", "用 mockey", "笔记", "none", "", "", false)
		f.run(t)

		report := f.run(t)

		assert.Zero(t, report.Triaged())
		assert.Len(t, f.llm.prompts, 1)
		assert.Equal(t, []llm.CallScope{{DirectionID: f.task(t).DirectionID, SessionID: workerSessionID}}, f.llm.scopes, "the call is about the task's direction and session")
		assert.Len(t, f.taskFixture.messenger.posts, 1)
		assert.Equal(t, 1, f.task(t).AutoRoundCount)
	})
	t.Run("when Kowalski already answered alone as many rounds as allowed, an answer or push back becomes asking the user, whatever the LLM decided", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "问题一", 10*time.Minute)
		f.answer("auto_answer", "答一", "笔记", "none", "", "", false)
		f.run(t)
		f.say("m2", "半成品", 8*time.Minute)
		f.answer("push_back", "补对比", "", "none", "", "", false)
		f.run(t)
		f.say("m3", "又一个问题", 6*time.Minute)
		f.answer("auto_answer", "答三", "笔记", "none", "", "", false)

		report := f.run(t)

		assert.Equal(t, 1, report.Forced)
		assert.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
		assert.Len(t, f.taskFixture.messenger.posts, 2)
		item := f.items.items[workerSessionID+"/m3"]
		require.NotNil(t, item)
		assert.Equal(t, model.NeedsDecide, item.Needs)
		assert.Contains(t, item.Summary.Ask, "Kowalski 已连续自动沟通 2 轮仍未收敛，转请人工介入")
		assert.Equal(t, "托管任务「补单测」需要你介入", item.Summary.Title)
		thread := f.task(t)
		assert.Equal(t, model.ManagedThreadWaitingUser, thread.Status)
		assert.Equal(t, 2, thread.AutoRoundCount)
		assert.Empty(t, f.messenger.sent)
	})
	t.Run("when the user answered the message in the thread, Kowalski leaves it, ends the rounds it answered alone and takes the task back to active", func(t *testing.T) {
		f := newTriageFixture(t)
		thread := f.threads.stored[0]
		thread.Status, thread.AutoRoundCount = model.ManagedThreadWaitingUser, 2
		f.say("m1", "选 A 还是 B？", 10*time.Minute)
		f.userSays("h1", 8*time.Minute)

		report := f.run(t)

		assert.Equal(t, 1, report.HumanReplied)
		assert.Zero(t, report.Triaged())
		assert.Empty(t, f.llm.prompts)
		stored := f.task(t)
		assert.Equal(t, model.ManagedThreadActive, stored.Status)
		assert.Zero(t, stored.AutoRoundCount)
		assert.Equal(t, "m1", stored.LastTriageMessageID)
	})
	t.Run("when the user wrote in the thread within the quiet window, Kowalski leaves the message for now, and takes it up once the window passed", func(t *testing.T) {
		f := newTriageFixture(t)
		f.userSays("h1", 4*time.Minute)
		f.say("m1", "好的，那我选 A？", 3*time.Minute)
		f.answer("auto_answer", "对", "用户刚说过", "none", "", "", false)

		deferred := f.run(t)
		f.triage.Now = func() time.Time { return f.now.Add(2 * time.Minute) }
		later := f.run(t)

		assert.Equal(t, 1, deferred.Deferred)
		assert.Zero(t, deferred.Triaged())
		assert.Equal(t, 1, later.DecisionCounts[model.TriageAutoAnswer])
		assert.Len(t, f.llm.prompts, 1)
	})
	t.Run("when the user wrote in the thread after Kowalski last took a message up, the rounds Kowalski answered alone start again", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "问题一", 30*time.Minute)
		thread := f.threads.stored[0]
		thread.AutoRoundCount, thread.LastTriageMessageID = 2, "m1"
		f.userSays("h1", 20*time.Minute)
		f.say("m2", "问题二", 10*time.Minute)
		f.answer("auto_answer", "答二", "用户 h1", "none", "", "", false)

		report := f.run(t)

		assert.Zero(t, report.Forced)
		assert.Equal(t, 1, report.DecisionCounts[model.TriageAutoAnswer])
		assert.Equal(t, 1, f.task(t).AutoRoundCount)
	})
	t.Run("when a delivered task's bot writes again, Kowalski takes the task back to work and tells the LLM it was delivered and when", func(t *testing.T) {
		f := newTriageFixture(t)
		thread := f.threads.stored[0]
		thread.Status, thread.CompletedAt, thread.LastTriageMessageID = model.ManagedThreadCompleted, f.now.Add(-20*time.Minute), "m1"
		f.say("m1", "交付了", 21*time.Minute)
		f.say("m2", "补充：还有个坑要你定", time.Minute)
		f.answer("escalate_to_user", "", "", "decide", "坑要你定", "…", false)

		f.run(t)

		assert.Contains(t, f.llm.prompt, `"status":"completed"`)
		assert.Contains(t, f.llm.prompt, `"deliveredAt":"`+f.now.Add(-20*time.Minute).Local().Format("2006-01-02 15:04")+`"`)
		stored := f.task(t)
		assert.Equal(t, model.ManagedThreadWaitingUser, stored.Status)
	})
	t.Run("when the LLM sees the task, it gets a strict schema with no empty enum value, the rule to ask the user at once to unblock a permission, the task, the direction with its notes and rules, the thread and the bot's message", func(t *testing.T) {
		f := newTriageFixture(t)
		f.directions.stored[0].NotesFile = "proj"
		f.notes.fileMap["proj"] = "# proj\n\n现状：迁移中\n\n---\n\n## 笔记规则\n\n- 单测统一用 mockey\n"
		f.userSays("h0", 2*time.Hour)
		f.say("m1", "用 gomock 还是 mockey？", time.Minute)

		f.run(t)

		prompt := f.llm.prompt
		for _, part := range []string{`"title":"补单测"`, `"goal":"给 sync 补单测"`, `"autoRoundCount":0`, `"maxAutoRounds":2`, `"name":"proj"`, "美区延迟", "现状：迁移中", "单测统一用 mockey", `"sender":"user"`, `"userAction":"decide"`, "用 gomock 还是 mockey？"} {
			assert.Contains(t, prompt, part)
		}
		assert.Contains(t, string(f.llm.schema), `"escalate_to_user"`)
		assert.Contains(t, string(f.llm.schema), `"track", "none"]`)
		assert.NotContains(t, string(f.llm.schema), `""`)
		assert.Contains(t, prompt, `When the worker is blocked on a permission only the user can give, decide "escalate_to_user" at once`)
		assert.Contains(t, prompt, `Set "user_action" to "operate" and "urgent" to true`)
	})
	t.Run("when the config has no Kowalski user, Kowalski messages the open id botmux recorded for its app, else user_open_id", func(t *testing.T) {
		recorded := newTriageFixture(t)
		recorded.triage.Config.KowalskiUserOpenID = ""
		recorded.triage.UserOpenIDReader = &fakeAppUserOpenIDReader{openID: "ou_recorded"}
		recorded.say("m1", "授权链接要过期", time.Minute)
		recorded.answer("escalate_to_user", "", "", "operate", "授权", "…", true)
		fallback := newTriageFixture(t)
		fallback.triage.Config.KowalskiUserOpenID = ""
		fallback.say("m1", "授权链接要过期", time.Minute)
		fallback.answer("escalate_to_user", "", "", "operate", "授权", "…", true)

		recorded.run(t)
		fallback.run(t)

		assert.Equal(t, "ou_recorded", recorded.messenger.sent[0].userOpenID)
		assert.Equal(t, "ou_user", fallback.messenger.sent[0].userOpenID)
	})
	t.Run("when the private message fails, the item stays on the queue and the error is returned", func(t *testing.T) {
		f := newTriageFixture(t)
		f.messenger.err = errors.New("botmux post failed")
		f.say("m1", "授权链接要过期", time.Minute)
		f.answer("escalate_to_user", "", "", "operate", "授权", "…", true)

		report, err := f.triage.Triage(context.Background(), 10)

		assert.ErrorContains(t, err, "botmux post failed")
		assert.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
		item := f.items.items[workerSessionID+"/m1"]
		require.NotNil(t, item)
		assert.True(t, item.NeedsUrgentMessage(f.now))
		assert.Equal(t, model.ManagedThreadWaitingUser, f.task(t).Status)
	})
	t.Run("when the limit is reached, the remaining messages wait for the next pass, and a limit of 0 takes up nothing", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "进展", time.Minute)

		none, err := f.triage.Triage(context.Background(), 0)
		require.NoError(t, err)
		one, err := f.triage.Triage(context.Background(), 1)
		require.NoError(t, err)

		assert.Zero(t, none.Triaged())
		assert.Equal(t, 1, one.Triaged())
	})
	t.Run("when the LLM answers a decision kow does not know, nothing is posted and the task waits for the next pass", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "问题", time.Minute)
		f.answers = append(f.answers, `{"decision":"maybe","reply_to_worker":"","basis":"","user_action":"none","headline":"","summary":"","urgent":false}`)

		_, err := f.triage.Triage(context.Background(), 10)

		assert.ErrorIs(t, err, model.ErrBadTriageVerdict)
		assert.Empty(t, f.taskFixture.messenger.posts)
		assert.Empty(t, f.task(t).LastTriageMessageID)
	})
}

// TestTriageServiceImplTriageConcurrency covers:
// - when the task changed while the LLM decided, Kowalski posts nothing and leaves the message to the next pass
// - when the message already has a pending item and Kowalski answers it, the item is handled before any urgent notice
// - when Kowalski escalates a message whose item is already urgent, the private message counts as its urgent notice
// - when the message link command found the link of the message's item, the private message opens the message instead of the thread
// - when the user wrote in the thread after an escalation, the task no longer waits for the user
// - when the LLM fails, the failed call still counts toward the limit
func TestTriageServiceImplTriageConcurrency(t *testing.T) {
	t.Run("when the task changed while the LLM decided, Kowalski posts nothing and leaves the message to the next pass", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "选 A 还是 B？", time.Minute)
		f.llm.reply = func(string) string {
			f.threads.stored[0].LastTriageMessageID = "m1"
			return `{"decision":"auto_answer","reply_to_worker":"A","basis":"笔记","user_action":"none","headline":"","summary":"","urgent":false}`
		}

		report := f.run(t)

		assert.Equal(t, 1, report.Superseded)
		assert.Zero(t, report.Triaged())
		assert.Empty(t, f.taskFixture.messenger.posts)
	})
	t.Run("when the message already has a pending item and Kowalski answers it, the item is handled before any urgent notice", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "选 A 还是 B？", time.Minute)
		f.items.items[workerSessionID+"/m1"] = &model.DecisionItem{SessionID: workerSessionID, MessageID: "m1", Needs: model.NeedsDecide, Status: model.DecisionItemPending, Urgent: true, MessageAt: f.now.Add(-time.Minute)}
		f.answer("auto_answer", "A", "笔记", "none", "", "", false)

		f.run(t)

		assert.Equal(t, model.DecisionItemHandled, f.items.items[workerSessionID+"/m1"].Status)
	})
	t.Run("when Kowalski escalates a message whose item is already urgent, the private message counts as its urgent notice", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "授权要过期", time.Minute)
		f.items.items[workerSessionID+"/m1"] = &model.DecisionItem{SessionID: workerSessionID, MessageID: "m1", Needs: model.NeedsOperate, Status: model.DecisionItemPending, Urgent: true, MessageAt: f.now.Add(-time.Minute)}
		f.answer("escalate_to_user", "", "", "operate", "授权", "…", false)

		f.run(t)

		item := f.items.items[workerSessionID+"/m1"]
		assert.True(t, item.Urgent)
		require.Len(t, f.messenger.sent, 1)
		assert.False(t, item.NeedsUrgentMessage(f.now))
		assert.Contains(t, f.events.types(), model.EventUrgentRaised)
	})
	t.Run("when the message link command found the link of the message's item, the private message opens the message instead of the thread", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "没有权限读文档", time.Minute)
		f.items.items[workerSessionID+"/m1"] = &model.DecisionItem{
			SessionID: workerSessionID, MessageID: "m1", Needs: model.NeedsOperate, Status: model.DecisionItemPending, MessageAt: f.now.Add(-time.Minute),
			MessageLink: "https://chat.example.com/message/m1", SessionLink: "https://chat.example.com/thread/1",
		}
		f.answer("escalate_to_user", "", "", "operate", "授权", "在话题里回一句", true)

		f.run(t)

		require.Len(t, f.messenger.sent, 1)
		assert.Equal(t, "https://chat.example.com/message/m1", f.messenger.sent[0].notice.Link)
		assert.Equal(t, "https://chat.example.com/message/m1", f.items.items[workerSessionID+"/m1"].MessageLink)
	})
	t.Run("when the user wrote in the thread after an escalation, the task no longer waits for the user", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "选 A 还是 B？", 30*time.Minute)
		thread := f.threads.stored[0]
		thread.Status, thread.LastTriageMessageID = model.ManagedThreadWaitingUser, "m1"
		f.userSays("h1", 20*time.Minute)
		f.say("m2", "好的，按 A 做完一半了，接下来用哪个库？", 10*time.Minute)
		f.answer("auto_answer", "用 mockey", "笔记", "none", "", "", false)

		f.run(t)

		stored := f.task(t)
		assert.Equal(t, model.ManagedThreadActive, stored.Status)
		assert.Equal(t, 1, stored.AutoRoundCount)
	})
	t.Run("when the LLM fails, the failed call still counts toward the limit", func(t *testing.T) {
		f := newTriageFixture(t)
		require.NoError(t, f.threads.Create(context.Background(), &model.ManagedThread{
			ThreadRootID: "om_root_2", SessionID: "22222222-2222-3333-4444-555555555555", WorkerBotAppID: "cli_claude", Status: model.ManagedThreadActive,
		}))
		f.say("m1", "问题", time.Minute)
		f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{
			Message:      model.Message{SessionID: "22222222-2222-3333-4444-555555555555", ID: "n1", Sender: model.SenderSession, At: f.now.Add(-time.Minute)},
			ResponseKind: "final",
		})
		f.llm.err = errors.New("LLM down")

		report, err := f.triage.Triage(context.Background(), 1)

		assert.ErrorContains(t, err, "LLM down")
		assert.Len(t, f.llm.prompts, 1)
		assert.Equal(t, 1, report.Remaining)
	})
}

// TestManagedThreadReply covers:
// - when the queue lists an item of a session that runs an open task, the item is answered through Kowalski in the thread
// - when the user replies from the dashboard to an item of an open task, Kowalski posts the reply as the user's in the thread, the rounds Kowalski answered alone end, the task is back at work and the item is handled
// - when the user replies from the dashboard to an item of an open task, every other pending item of the session is handled too, without a deadlock between the item and task services
// - when the task is closed, the item is answered as the session's own again
// - when Kowalski can not post the reply, the item stays pending
// - when the user replies, the bot's newest final message counts as answered, so Kowalski does not take it up after the user
func TestManagedThreadReply(t *testing.T) {
	ctx := context.Background()
	escalated := func(t *testing.T) *triageFixture {
		t.Helper()
		f := newTriageFixture(t)
		f.threads.stored[0].AutoRoundCount = 2
		f.say("m1", "选 A 还是 B？", time.Minute)
		f.answer("auto_answer", "A", "笔记", "none", "", "", false)
		f.run(t)
		require.Equal(t, model.ManagedThreadWaitingUser, f.task(t).Status)
		return f
	}
	queueOf := func(f *triageFixture) *service_impl.DecisionQueueServiceImpl {
		return &service_impl.DecisionQueueServiceImpl{
			DecisionItemRepo: f.items, MessageRepo: f.messages, DirectionRepo: f.directions, SessionLister: f.sessions, ManagedThreadRepo: f.threads,
		}
	}
	t.Run("when the queue lists an item of a session that runs an open task, the item is answered through Kowalski in the thread", func(t *testing.T) {
		f := escalated(t)
		query, err := model.NewQueueQuery("", "", "", false, "")
		require.NoError(t, err)

		queue, err := queueOf(f).List(ctx, query)

		require.NoError(t, err)
		require.Len(t, queue.Entries, 1)
		entry := queue.Entries[0]
		require.NotNil(t, entry.Task)
		assert.Equal(t, int64(1), entry.Task.ID)
		assert.Equal(t, model.ReplyManagedThread, entry.ReplyChannel().Mode)
		assert.Equal(t, "经 Kowalski 转发到工作群 Thread，并唤醒干活 AI", entry.ReplyChannel().Hint)
	})
	t.Run("when the user replies from the dashboard to an item of an open task, Kowalski posts the reply as the user's in the thread, the rounds Kowalski answered alone end, the task is back at work and the item is handled", func(t *testing.T) {
		f := escalated(t)

		item, receipt, err := f.itemService.Reply(ctx, workerSessionID, "m1", "用 A")

		require.NoError(t, err)
		require.Len(t, f.taskFixture.messenger.posts, 1)
		post := f.taskFixture.messenger.posts[0]
		assert.Equal(t, "cli_kowalski", post.SenderBotAppID)
		assert.Equal(t, threadRoot, post.RootMessageID)
		assert.Equal(t, "【用户回复】\n用 A", post.Text)
		assert.Equal(t, int64(1), receipt.TaskID)
		assert.NotEmpty(t, receipt.ThreadMessageID)
		assert.Equal(t, model.DecisionItemHandled, item.Status)
		thread := f.task(t)
		assert.Equal(t, model.ManagedThreadActive, thread.Status)
		assert.Zero(t, thread.AutoRoundCount)
		assert.Contains(t, f.events.types(), model.EventTasksUpdated)
	})
	t.Run("when the user replies from the dashboard to an item of an open task, every other pending item of the session is handled too, without a deadlock between the item and task services", func(t *testing.T) {
		f := escalated(t)
		f.taskFixture.service.DecisionItemService = f.itemService
		f.items.items[workerSessionID+"/m0"] = &model.DecisionItem{SessionID: workerSessionID, MessageID: "m0", Needs: model.NeedsReview, Status: model.DecisionItemPending, MessageAt: f.now.Add(-time.Hour)}
		type replied struct {
			item *model.DecisionItem
			err  error
		}
		done := make(chan replied, 1)

		go func() {
			item, _, err := f.itemService.Reply(ctx, workerSessionID, "m1", "用 A")
			done <- replied{item: item, err: err}
		}()

		select {
		case result := <-done:
			require.NoError(t, result.err)
			assert.Equal(t, model.DecisionItemHandled, result.item.Status)
		case <-time.After(5 * time.Second):
			t.Fatal("the reply did not return: the item and task services wait on each other")
		}
		assert.Equal(t, model.DecisionItemHandled, f.items.items[workerSessionID+"/m1"].Status)
		assert.Equal(t, model.DecisionItemHandled, f.items.items[workerSessionID+"/m0"].Status)
	})
	t.Run("when the task is closed, the item is answered as the session's own again", func(t *testing.T) {
		f := escalated(t)
		f.threads.stored[0].Status = model.ManagedThreadClosed

		_, _, err := f.itemService.Reply(ctx, workerSessionID, "m1", "用 A")

		assert.ErrorIs(t, err, model.ErrReplyUnsupported)
		assert.Empty(t, f.taskFixture.messenger.posts)
	})
	t.Run("when the user replies, the bot's newest final message counts as answered, so Kowalski does not take it up after the user", func(t *testing.T) {
		f := newTriageFixture(t)
		f.userSays("h1", 3*time.Minute)
		f.say("m1", "选 A 还是 B？", 2*time.Minute)
		f.items.items[workerSessionID+"/m1"] = &model.DecisionItem{SessionID: workerSessionID, MessageID: "m1", Needs: model.NeedsDecide, Status: model.DecisionItemPending, MessageAt: f.now.Add(-2 * time.Minute)}

		_, _, err := f.itemService.Reply(ctx, workerSessionID, "m1", "用 A")
		require.NoError(t, err)
		f.triage.Now = func() time.Time { return f.now.Add(time.Hour) }
		report := f.run(t)

		assert.Equal(t, "m1", f.task(t).LastTriageMessageID)
		assert.Zero(t, report.Triaged())
		assert.Empty(t, f.llm.prompts)
	})
	t.Run("when Kowalski can not post the reply, the item stays pending", func(t *testing.T) {
		f := escalated(t)
		f.taskFixture.messenger.err = errors.New("botmux post failed")

		_, _, err := f.itemService.Reply(ctx, workerSessionID, "m1", "用 A")

		assert.ErrorContains(t, err, "botmux post failed")
		assert.Equal(t, model.DecisionItemPending, f.items.items[workerSessionID+"/m1"].Status)
		assert.Equal(t, model.ManagedThreadWaitingUser, f.task(t).Status)
	})
}

// TestTriageServiceImplRecheck covers:
// - when nothing reached the thread while the LLM decided, Kowalski syncs the task's session and acts on the decision
// - when the user wrote in the thread while the LLM decided, Kowalski syncs the session before acting, posts nothing, tells the user nothing, ends the rounds it answered alone and takes the task back to active
// - when the user's message reached the inbox while the LLM decided, before the transcript has it, Kowalski drops the escalation and tells the user nothing
// - when the bot wrote again while the LLM decided, Kowalski drops the decision, and takes the message up again next pass without the LLM's earlier word
// - when the session can not be synced before acting, Kowalski posts nothing, returns the error and leaves the message to the next pass
func TestTriageServiceImplRecheck(t *testing.T) {
	ctx := context.Background()
	t.Run("when nothing reached the thread while the LLM decided, Kowalski syncs the task's session and acts on the decision", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "方案 1 还是方案 2？", time.Minute)
		f.answer("push_back", "缺方案对比，补上再提", "", "none", "", "", false)

		report := f.run(t)

		assert.Equal(t, []string{workerSessionID}, f.syncer.synced)
		assert.Equal(t, 1, report.DecisionCounts[model.TriagePushBack])
		assert.Len(t, f.taskFixture.messenger.posts, 1)
	})
	t.Run("when the user wrote in the thread while the LLM decided, Kowalski syncs the session before acting, posts nothing, tells the user nothing, ends the rounds it answered alone and takes the task back to active", func(t *testing.T) {
		f := newTriageFixture(t)
		thread := f.threads.stored[0]
		thread.Status, thread.AutoRoundCount, thread.LastTriageMessageID = model.ManagedThreadWaitingUser, 1, "m0"
		f.say("m0", "先确认范围", 30*time.Minute)
		f.say("m1", "方案 1 还是方案 2？", time.Minute)
		f.answer("push_back", "缺方案对比，补上再提", "", "none", "", "", false)
		f.syncer.onSync = func() { f.userSays("h1", 0) }

		report := f.run(t)

		assert.Empty(t, f.taskFixture.messenger.posts)
		assert.Empty(t, f.messenger.sent)
		assert.Zero(t, report.Triaged())
		assert.Equal(t, 1, report.HumanReplied)
		task := f.task(t)
		assert.Equal(t, model.ManagedThreadActive, task.Status)
		assert.Zero(t, task.AutoRoundCount)
		assert.Equal(t, "m1", task.LastTriageMessageID)
	})
	t.Run("when the user's message reached the inbox while the LLM decided, before the transcript has it, Kowalski drops the escalation and tells the user nothing", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "方案 1 还是方案 2？", time.Minute)
		f.answer("escalate_to_user", "", "", "decide", "选方案", "方案 1 快，方案 2 稳，建议 2", true)
		f.syncer.onSync = func() {
			f.inbox.receivedMap[workerSessionID] = []*model.ReceivedMessage{
				{Message: model.Message{SessionID: workerSessionID, ID: "h1", Sender: model.SenderHuman, At: f.now, Text: "一次就把 value 带上"}},
			}
		}

		report := f.run(t)

		assert.Empty(t, f.messenger.sent)
		assert.Empty(t, f.items.items)
		assert.Empty(t, f.taskFixture.messenger.posts)
		assert.Equal(t, 1, report.HumanReplied)
		assert.Equal(t, "m1", f.task(t).LastTriageMessageID)
	})
	t.Run("when the bot wrote again while the LLM decided, Kowalski drops the decision, and takes the message up again next pass without the LLM's earlier word", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "方案 1 还是方案 2？", 2*time.Minute)
		f.answer("push_back", "缺方案对比，补上再提", "", "none", "", "", false)
		f.answer("auto_answer", "按笔记用方案 2", "笔记", "none", "", "", false)
		f.syncer.onSync = func() {
			f.syncer.onSync = nil
			f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{
				Message: model.Message{SessionID: workerSessionID, ID: "m2", Sender: model.SenderSession, At: f.now.Add(-time.Minute), Text: "先按方案 2 做着"}, ResponseKind: "progress",
			})
		}

		first := f.run(t)
		postsAfterFirst := len(f.taskFixture.messenger.posts)
		second := f.run(t)

		assert.Equal(t, 1, first.Superseded)
		assert.Zero(t, first.Triaged())
		assert.Zero(t, postsAfterFirst)
		assert.Equal(t, 1, second.DecisionCounts[model.TriageAutoAnswer])
		require.Len(t, f.taskFixture.messenger.posts, 1)
		assert.Contains(t, f.taskFixture.messenger.posts[0].Text, "按笔记用方案 2")
	})
	t.Run("when the session can not be synced before acting, Kowalski posts nothing, returns the error and leaves the message to the next pass", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "方案 1 还是方案 2？", time.Minute)
		f.answer("push_back", "缺方案对比，补上再提", "", "none", "", "", false)
		f.syncer.err = errors.New("botmux observe failed")

		report, err := f.triage.Triage(ctx, 10)

		assert.ErrorContains(t, err, "sync the session before acting")
		assert.Zero(t, report.Triaged())
		assert.Empty(t, f.taskFixture.messenger.posts)
		assert.Empty(t, f.task(t).LastTriageMessageID)
	})
}
