package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// TestSessionRulesServiceImplListCurrentSessionRules covers:
// - when Kowalski manages the session, returns the USER_ACTION rule, the rule to raise one thing at a time and the rule that the notes are read-only
// - when Kowalski does not manage the session, returns no rules
func TestSessionRulesServiceImplListCurrentSessionRules(t *testing.T) {
	t.Run("when Kowalski manages the session, returns the USER_ACTION rule, the rule to raise one thing at a time and the rule that the notes are read-only", func(t *testing.T) {
		impl := &service_impl.SessionRulesServiceImpl{
			HookSessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: "session-1"}},
		}

		rules := impl.ListCurrentSessionRules(context.Background())

		assert.Contains(t, rules, "这个会话由 Kowalski 管理")
		assert.Contains(t, rules, (&service_impl.SendCheckServiceImpl{}).SendNeedsRule())
		assert.Contains(t, rules, "一次只向用户提一件要处理的事")
		assert.Contains(t, rules, "笔记只由 Kowalski 写：你可以读，不要改")
	})
	t.Run("when Kowalski does not manage the session, returns no rules", func(t *testing.T) {
		impl := &service_impl.SessionRulesServiceImpl{HookSessionReader: &fakeHookSessionReader{}}

		assert.Empty(t, impl.ListCurrentSessionRules(context.Background()))
	})
}

// TestSessionRulesServiceImplDeputyRules covers:
// - when the session is the Kowalski bot's, gives the deputy's instructions with the Kowalski home, the kow binary and the notes vault, and the USER_ACTION rule, instead of the rules of a worker's session
// - when the deputy gets a task, its instructions route it first, and hand it to an earlier task with kow task send, reopening a closed one, or to a new thread
// - when the session is another bot's, even in the thread of a task, or no Kowalski bot is configured, gives the rules as before
func TestSessionRulesServiceImplDeputyRules(t *testing.T) {
	ctx := context.Background()
	const kowalskiBot, taskRule = "cli_kowalski", "只有 Kowalski 能 @用户"
	newImpl := func(session model.HookSession, kowalskiBotAppID string) *service_impl.SessionRulesServiceImpl {
		return &service_impl.SessionRulesServiceImpl{
			HookSessionReader: &fakeHookSessionReader{session: session},
			ManagedThreadRepo: &fakeManagedThreadRepo{stored: []*model.ManagedThread{
				{ID: 1, ThreadRootID: "om_root", WorkerBotAppID: "cli_worker", SessionID: "s1", Status: model.ManagedThreadActive},
			}},
			Config:  &model.Config{KowalskiBotAppID: kowalskiBotAppID, NotesDir: "/vault"},
			Home:    "/kowalski-home",
			KowPath: "/bin/kow",
		}
	}
	t.Run("when the session is the Kowalski bot's, gives the deputy's instructions with the Kowalski home, the kow binary and the notes vault, and the USER_ACTION rule, instead of the rules of a worker's session", func(t *testing.T) {
		impl := newImpl(model.HookSession{BotmuxSessionID: "s9", RootMessageID: "om_root", BotAppID: kowalskiBot}, kowalskiBot)

		rules := impl.ListCurrentSessionRules(ctx)

		assert.Contains(t, rules, "你是副手，不是干活 Bot")
		assert.Contains(t, rules, "绝对禁止自己动手排查、写代码、拉表")
		assert.Contains(t, rules, impl.DeputyRole())
		assert.Contains(t, rules, "KOWALSKI_HOME=/kowalski-home /bin/kow <子命令>")
		assert.Contains(t, rules, "方向笔记目录：/vault")
		assert.Contains(t, rules, (&service_impl.SendCheckServiceImpl{}).SendNeedsRule())
		assert.NotContains(t, rules, "这个会话由 Kowalski 管理")
		assert.NotContains(t, rules, taskRule)
	})
	t.Run("when the deputy gets a task, its instructions route it first, and hand it to an earlier task with kow task send, reopening a closed one, or to a new thread", func(t *testing.T) {
		impl := newImpl(model.HookSession{BotmuxSessionID: "s9", RootMessageID: "om_root", BotAppID: kowalskiBot}, kowalskiBot)

		rules := impl.ListCurrentSessionRules(ctx)

		assert.Contains(t, rules, "再用 kow task route 定去处")
		for _, part := range []string{"`reuse_active`：`kow task send <任务> --kind user_reply", "`reopen_closed`：`kow task send <任务> --reopen --kind user_reply", "`new_task`", "`kow task reopen <任务>`"} {
			assert.Contains(t, impl.DeputyRole(), part)
		}
	})
	t.Run("when the session is another bot's, even in the thread of a task, or no Kowalski bot is configured, gives the rules as before", func(t *testing.T) {
		worker := newImpl(model.HookSession{BotmuxSessionID: "s1", RootMessageID: "om_root", BotAppID: "cli_worker"}, kowalskiBot)
		unconfigured := newImpl(model.HookSession{BotmuxSessionID: "s9", RootMessageID: "om_root"}, "")

		workerRules, unconfiguredRules := worker.ListCurrentSessionRules(ctx), unconfigured.ListCurrentSessionRules(ctx)

		assert.Contains(t, workerRules, "这个会话由 Kowalski 管理")
		assert.Contains(t, workerRules, taskRule)
		assert.NotContains(t, workerRules, "你是副手")
		assert.Contains(t, unconfiguredRules, "这个会话由 Kowalski 管理")
		assert.NotContains(t, unconfiguredRules, "你是副手")
	})
}

// TestSessionRulesServiceImplDeputyRole covers:
// - returns the deputy's workflow and its two rules
// - tells the deputy to end a turn it already replied in with BOTMUX_NOTHING_TO_SEND and no summary, so botmux sends nothing twice
// - tells the deputy to keep the work chat's thread links and --mention-back out of a chat with other people
// - tells the deputy that only what can not wait reaches the user in private, and the rest waits on the dashboard's queue
func TestSessionRulesServiceImplDeputyRole(t *testing.T) {
	role := (&service_impl.SessionRulesServiceImpl{}).DeputyRole()
	t.Run("returns the deputy's workflow and its two rules", func(t *testing.T) {
		assert.Contains(t, role, "kow task start")
		assert.Contains(t, role, "只有你能 @用户")
		assert.Contains(t, role, "不要自己写代码、排查问题、拉表")
	})
	t.Run("tells the deputy to end a turn it already replied in with BOTMUX_NOTHING_TO_SEND and no summary, so botmux sends nothing twice", func(t *testing.T) {
		assert.Contains(t, role, "终端最终输出只写 `BOTMUX_NOTHING_TO_SEND`，不要再写总结")
	})
	t.Run("tells the deputy to keep the work chat's thread links and --mention-back out of a chat with other people", func(t *testing.T) {
		assert.Contains(t, role, "不要贴工作群（work_chat_id）的话题链接")
		assert.Contains(t, role, "话题链接只在和用户的单聊或内部群里给用户")
		assert.Contains(t, role, "用 `--mention <对方 open_id>` 或 `--no-mention`，不要用 `--mention-back`")
	})
	t.Run("tells the deputy that only what can not wait reaches the user in private, and the rest waits on the dashboard's queue", func(t *testing.T) {
		assert.Contains(t, role, "决策队列里的事用户在看板上统一处理")
		assert.Contains(t, role, "只有等不得的事（权限阻塞要用户授权、链接快过期、上线卡住、不可逆的操作要确认），kow run 才以你的名义私聊用户")
		assert.Contains(t, role, "不要把队列里不急的事私聊转达给用户")
		assert.NotContains(t, role, "决策队列并私聊用户")
	})
}
