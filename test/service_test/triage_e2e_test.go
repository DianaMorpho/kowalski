package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// pendingTrackReport is a report the bot sent as needing nothing from the user, whose closing line still lists what
// waits on the user and on another team.
const pendingTrackReport = "阶段汇报：A 区 24 行已写完，等小时级对账。\n还没做的：B 区等你的队列审批；C 区要对方导数。"

// sayInfo adds a final message of the bot that says it needs nothing from the user, sent the given time before now, which
// the chat app knows by externalID.
func (f *triageFixture) sayInfo(id, externalID, text string, ago time.Duration) {
	f.say(id, text, ago)
	message := f.messages.sessionMessages[len(f.messages.sessionMessages)-1]
	message.Needs, message.ExternalMessageID = model.NeedsInfo, externalID
}

// trackedReport has the bot's report taken up by Kowalski, which the LLM puts on the queue for the user to track.
func trackedReport(t *testing.T) *triageFixture {
	t.Helper()
	f := newTriageFixture(t)
	f.sessions.sessions = []*model.Session{workerSession(threadRoot, "cli_claude")}
	f.sayInfo("m1", "om_report", pendingTrackReport, time.Minute)
	f.answer("escalate_to_user", "", "", "track", "B 区等队列审批", "A 区已写完在对账；B 区卡在你的队列审批，C 区等对方导数。审批过了在话题里回一句即可继续。", false)
	report := f.run(t)
	require.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
	return f
}

// TestTriageTrackPendingEndToEnd covers:
// - when the bot reports as needing nothing but still lists what waits on the user, the LLM is told to escalate it, and Kowalski puts a pending track item on the queue without a private message
// - when the next round updates the queue, the item Kowalski raised stays pending, and the message link command gives it the link of the report
// - when the user writes in the thread after the report, the next round marks the item handled
// - when the user replies on the dashboard, Kowalski posts the reply in the thread, the item is handled and the task is back at work
// - when a worker's session runs a task, its rules say not to mark a report with a part still waiting as info
func TestTriageTrackPendingEndToEnd(t *testing.T) {
	ctx := context.Background()
	t.Run("when the bot reports as needing nothing but still lists what waits on the user, the LLM is told to escalate it, and Kowalski puts a pending track item on the queue without a private message", func(t *testing.T) {
		f := trackedReport(t)

		prompt := f.llm.prompt
		assert.Contains(t, prompt, `"userAction":"info"`)
		assert.Contains(t, prompt, "B 区等你的队列审批")
		assert.Contains(t, prompt, `decide "escalate_to_user", never "ignore" or "complete", even when "userAction" is "info"`)
		assert.Contains(t, prompt, `set "user_action" to "track" when the user follows up something others must do`)
		assert.Contains(t, prompt, `nothing is left waiting: no part of the work waits on the user, an approval, a permission or another team`)
		item := f.items.items[workerSessionID+"/m1"]
		require.NotNil(t, item)
		assert.Equal(t, model.DecisionItemPending, item.Status)
		assert.Equal(t, model.NeedsTrack, item.Needs)
		assert.False(t, item.Urgent)
		assert.Equal(t, "B 区等队列审批", item.Summary.Title)
		assert.Empty(t, f.messenger.sent, "a track item waits on the queue; only an urgent one reaches the user in private")
		assert.NotContains(t, f.events.types(), model.EventUrgentRaised)
		assert.Equal(t, model.ManagedThreadWaitingUser, f.task(t).Status)
	})
	t.Run("when the next round updates the queue, the item Kowalski raised stays pending, and the message link command gives it the link of the report", func(t *testing.T) {
		f := trackedReport(t)
		resolver := &fakeMessageLinkResolver{links: map[string]string{"om_report": "https://chat.example.com/message/om_report"}}
		f.itemService.MessageLinkResolver = resolver

		report, err := f.itemService.Update(ctx)
		require.NoError(t, err)
		linked, err := f.itemService.LinkMessages(ctx)
		require.NoError(t, err)

		assert.Zero(t, report.Created)
		assert.Equal(t, 1, linked)
		item := f.items.items[workerSessionID+"/m1"]
		assert.Equal(t, model.DecisionItemPending, item.Status)
		assert.Equal(t, model.NeedsTrack, item.Needs)
		assert.Equal(t, "https://chat.example.com/message/om_report", item.MessageLink)
		assert.Equal(t, [][]string{{"om_report"}}, resolver.calls)
	})
	t.Run("when the user writes in the thread after the report, the next round marks the item handled", func(t *testing.T) {
		f := trackedReport(t)
		f.userSays("h1", 0)

		_, err := f.itemService.Update(ctx)

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemHandled, f.items.items[workerSessionID+"/m1"].Status)
	})
	t.Run("when the user replies on the dashboard, Kowalski posts the reply in the thread, the item is handled and the task is back at work", func(t *testing.T) {
		f := trackedReport(t)

		item, receipt, err := f.itemService.Reply(ctx, workerSessionID, "m1", "B 区审批已经通过")

		require.NoError(t, err)
		assert.Equal(t, model.DecisionItemHandled, item.Status)
		assert.Equal(t, int64(1), receipt.TaskID)
		require.Len(t, f.taskFixture.messenger.posts, 1)
		assert.Equal(t, "【用户回复】\nB 区审批已经通过", f.taskFixture.messenger.posts[0].Text)
		assert.Equal(t, model.ManagedThreadActive, f.task(t).Status)
	})
	t.Run("when a worker's session runs a task, its rules say not to mark a report with a part still waiting as info", func(t *testing.T) {
		impl := &service_impl.SessionRulesServiceImpl{
			HookSessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: workerSessionID, RootMessageID: threadRoot, BotAppID: "cli_claude"}},
			ManagedThreadRepo: &fakeManagedThreadRepo{stored: []*model.ManagedThread{
				{ID: 1, ThreadRootID: threadRoot, WorkerBotAppID: "cli_claude", SessionID: workerSessionID, Status: model.ManagedThreadActive},
			}},
		}

		rules := impl.ListCurrentSessionRules(ctx)

		assert.Contains(t, rules, "不要把整条消息标成 USER_ACTION=info")
		assert.Contains(t, rules, "要用户跟进审批或别人的结果就声明 track，要用户本人动手就声明 operate")
	})
}

// TestTriageInfoConclusion covers:
// - when the bot of a task that asks it to find something out delivers the conclusion marked info, the LLM is told to put it on the queue to review, and Kowalski raises a pending review item without a private message and does not complete the task
// - when the bot sends a routine report or a receipt of an action as info with nothing waiting, the LLM is told such replies alone are completed or ignored without the user, and an ignore leaves no item and no message
// - when a worker's session runs a task, its rules say to send a conclusion it was asked to find out as review with --response-kind final, and to keep info for progress, receipts and routine reports
func TestTriageInfoConclusion(t *testing.T) {
	t.Run("when the bot of a task that asks it to find something out delivers the conclusion marked info, the LLM is told to put it on the queue to review, and Kowalski raises a pending review item without a private message and does not complete the task", func(t *testing.T) {
		f := newTriageFixture(t)
		f.threads.stored[0].TaskTitle, f.threads.stored[0].TaskGoal = "核查对账口径", "只读核查两张表的对账口径为什么对不上，给出结论"
		f.sayInfo("m1", "om_answer", "结论：两张表对不上是因为 A 表按 UTC 切日、B 表按本地时间切日，差的 24 行都在零点前后。", time.Minute)
		f.answer("escalate_to_user", "", "", "review", "对账口径核查结论待看", "两张表按不同时区切日，差的 24 行都在零点前后。核查只读完成，没有改动。", false)

		report := f.run(t)

		prompt := f.llm.prompt
		assert.Contains(t, prompt, "只读核查两张表的对账口径")
		assert.Contains(t, prompt, `"userAction":"info"`)
		assert.Contains(t, prompt, `asks the worker to find something out, such as to get to the bottom of a question, check facts, investigate or sort out a topic, or analyze and sum up`)
		assert.Contains(t, prompt, `decide "escalate_to_user" with "user_action" "review" and "urgent" false, never "complete" or "ignore", even when the work was read-only and even when the worker marked it "info"`)
		assert.Contains(t, prompt, `and the user need not read the result first (see the rules)`)
		assert.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
		item := f.items.items[workerSessionID+"/m1"]
		require.NotNil(t, item)
		assert.Equal(t, model.DecisionItemPending, item.Status)
		assert.Equal(t, model.NeedsReview, item.Needs)
		assert.False(t, item.Urgent)
		assert.Equal(t, "对账口径核查结论待看", item.Summary.Title)
		assert.Empty(t, f.messenger.sent, "a review item waits on the queue; only an urgent one reaches the user in private")
		task := f.task(t)
		assert.Equal(t, model.ManagedThreadWaitingUser, task.Status)
		assert.True(t, task.CompletedAt.IsZero())
	})
	t.Run("when the bot sends a routine report or a receipt of an action as info with nothing waiting, the LLM is told such replies alone are completed or ignored without the user, and an ignore leaves no item and no message", func(t *testing.T) {
		f := newTriageFixture(t)
		f.sayInfo("m1", "om_status", "三区 5% 放量巡检正常：错误率与延迟都在基线内，CPU 峰值 41%。", time.Minute)

		report := f.run(t)

		prompt := f.llm.prompt
		assert.Contains(t, prompt, `A reply that delivers a result is "complete" or "ignore" without the user only when nothing of it waits on an approval, a permission, another team or a decision of the user, and only when it is one of these`)
		assert.Contains(t, prompt, `a routine report of a scheduled or standing job, such as a daily or weekly report, or a watch that found nothing wrong`)
		assert.Contains(t, prompt, `a receipt of an action done, such as a ticket filed, a sync run or a record written, that brings no new finding for the user to read`)
		assert.Contains(t, prompt, `a reply after the user said the task is done, or only thanks or an acknowledgement`)
		assert.Contains(t, prompt, `A progress note the worker goes on from, with no result for the user yet, is "ignore"`)
		assert.Contains(t, prompt, `decide "escalate_to_user", never "ignore" or "complete", even when "userAction" is "info"`)
		assert.NotContains(t, prompt, `Never escalate it with "user_action" "review"`)
		assert.Equal(t, 1, report.DecisionCounts[model.TriageIgnore])
		assert.Empty(t, f.items.items)
		assert.Empty(t, f.messenger.sent)
	})
	t.Run("when a worker's session runs a task, its rules say to send a conclusion it was asked to find out as review with --response-kind final, and to keep info for progress, receipts and routine reports", func(t *testing.T) {
		impl := &service_impl.SessionRulesServiceImpl{
			HookSessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: workerSessionID, RootMessageID: threadRoot, BotAppID: "cli_claude"}},
			ManagedThreadRepo: &fakeManagedThreadRepo{stored: []*model.ManagedThread{
				{ID: 1, ThreadRootID: threadRoot, WorkerBotAppID: "cli_claude", SessionID: workerSessionID, Status: model.ManagedThreadActive},
			}},
		}

		rules := impl.ListCurrentSessionRules(context.Background())

		assert.Contains(t, rules, "受用户委托查清问题、核查事实、调研梳理后交付的结论答复也是 review（并带 --response-kind final），即使全程只读也不要标 info")
		assert.Contains(t, rules, "info：只要用户知悉，只用于过程进展、纯动作回执")
		assert.Contains(t, rules, "交付结论的那条答复声明 USER_ACTION=review 并加 --response-kind final，即使全程只读也不要标 info")
		assert.Contains(t, rules, "用户看过结论之前任务不算完成")
	})
}
