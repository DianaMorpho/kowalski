package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeThreadClaimer struct {
	sessions []*model.Session
	claimed  []*model.ManagedThread
	err      error
}

func (c *fakeThreadClaimer) ClaimSessions(ctx context.Context, sessions []*model.Session) ([]*model.ManagedThread, error) {
	c.sessions = sessions
	return c.claimed, c.err
}

// TestMessageSyncServiceImplSyncClaimsTaskSessions covers:
// - when sync lists the sessions, gives all of them to the claimer, sub-sessions included, and reports the tasks it bound
// - when the claimer fails, reports the failure among the errors and still syncs the sessions
// - when no claimer is set, syncs as before
func TestMessageSyncServiceImplSyncClaimsTaskSessions(t *testing.T) {
	ctx := context.Background()
	t.Run("when sync lists the sessions, gives all of them to the claimer, sub-sessions included, and reports the tasks it bound", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", nil)
		f.lister.sessions = append(f.lister.sessions, &model.Session{ID: "sub", HeadlessID: "hl_sub"})
		claimer := &fakeThreadClaimer{claimed: []*model.ManagedThread{{ID: 7}}}
		f.service.ThreadClaimer = claimer

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Len(t, claimer.sessions, 2)
		assert.Equal(t, []*model.ManagedThread{{ID: 7}}, report.ClaimedThreads)
	})
	t.Run("when the claimer fails, reports the failure among the errors and still syncs the sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1"), readBytes: 10})
		f.service.ThreadClaimer = &fakeThreadClaimer{err: errors.New("database locked")}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "managed-threads", report.Errors[0].SessionID)
		assert.Len(t, report.Sessions, 1)
	})
	t.Run("when no claimer is set, syncs as before", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1"), readBytes: 10})

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.ClaimedThreads)
		assert.Empty(t, report.Errors)
	})
}

// TestSessionRulesServiceImplTaskRule covers:
// - when the session is bound to an open task, adds the rule that only Kowalski mentions the user on top of the usual rules
// - when the session is the task's bot in the task's thread before Kowalski bound it, adds the rule
// - when the session runs in the thread but as another bot, or the task is closed, gives only the usual rules
// - when the tasks can not be read, gives only the usual rules
// - when the session runs a task, tells it that the user's own word in the thread wins over a push back or an answer Kowalski posts after it
func TestSessionRulesServiceImplTaskRule(t *testing.T) {
	ctx := context.Background()
	const taskRule = "只有 Kowalski 能 @用户"
	newImpl := func(session model.HookSession, threads ...*model.ManagedThread) *service_impl.SessionRulesServiceImpl {
		return &service_impl.SessionRulesServiceImpl{
			HookSessionReader: &fakeHookSessionReader{session: session},
			ManagedThreadRepo: &fakeManagedThreadRepo{stored: threads},
		}
	}
	openTask := func(sessionID string) *model.ManagedThread {
		return &model.ManagedThread{ID: 1, ThreadRootID: "om_root", WorkerBotAppID: "cli_worker", SessionID: sessionID, Status: model.ManagedThreadActive}
	}
	t.Run("when the session is bound to an open task, adds the rule that only Kowalski mentions the user on top of the usual rules", func(t *testing.T) {
		rules := newImpl(model.HookSession{BotmuxSessionID: "s1"}, openTask("s1")).ListCurrentSessionRules(ctx)

		assert.Contains(t, rules, "这个会话由 Kowalski 管理")
		assert.Contains(t, rules, "USER_ACTION")
		assert.Contains(t, rules, taskRule)
		assert.Contains(t, rules, "--no-mention")
	})
	t.Run("when the session is the task's bot in the task's thread before Kowalski bound it, adds the rule", func(t *testing.T) {
		session := model.HookSession{BotmuxSessionID: "s1", RootMessageID: "om_root", BotAppID: "cli_worker"}

		assert.Contains(t, newImpl(session, openTask("")).ListCurrentSessionRules(ctx), taskRule)
	})
	t.Run("when the session runs in the thread but as another bot, or the task is closed, gives only the usual rules", func(t *testing.T) {
		closed := openTask("")
		closed.Close("done", closed.UpdatedAt)
		for _, impl := range []*service_impl.SessionRulesServiceImpl{
			newImpl(model.HookSession{BotmuxSessionID: "s2", RootMessageID: "om_root", BotAppID: "cli_other"}, openTask("")),
			newImpl(model.HookSession{BotmuxSessionID: "s1", RootMessageID: "om_root", BotAppID: "cli_worker"}, closed),
			newImpl(model.HookSession{BotmuxSessionID: "s2", RootMessageID: "om_root", BotAppID: "cli_worker"}, openTask("s1")),
		} {
			rules := impl.ListCurrentSessionRules(ctx)

			assert.Contains(t, rules, "USER_ACTION")
			assert.NotContains(t, rules, taskRule)
		}
	})
	t.Run("when the tasks can not be read, gives only the usual rules", func(t *testing.T) {
		impl := &service_impl.SessionRulesServiceImpl{HookSessionReader: &fakeHookSessionReader{session: model.HookSession{BotmuxSessionID: "s1", RootMessageID: "om_root"}}}

		rules := impl.ListCurrentSessionRules(ctx)

		assert.Contains(t, rules, "USER_ACTION")
		assert.NotContains(t, rules, taskRule)
	})
	t.Run("when the session runs a task, tells it that the user's own word in the thread wins over a push back or an answer Kowalski posts after it", func(t *testing.T) {
		rules := newImpl(model.HookSession{BotmuxSessionID: "s1"}, openTask("s1")).ListCurrentSessionRules(ctx)

		assert.Contains(t, rules, "用户的直接指示永远高于 Kowalski 的自动打回或代答")
		assert.Contains(t, rules, "一律按用户的指示做，忽略与之冲突的打回或代答")
		assert.Contains(t, rules, "【打回修改】或【Kowalski 代答】")
	})
}

// TestDecisionItemServiceImplCloseSessionItems covers:
// - when the session has pending items, closes them, leaves the other sessions' items and handled ones alone, and tells the dashboard
// - when the session has no pending item, changes nothing
func TestDecisionItemServiceImplCloseSessionItems(t *testing.T) {
	ctx := context.Background()
	newImpl := func() (*service_impl.DecisionItemServiceImpl, *fakeDecisionItemRepo, *fakeEventPublisher) {
		repo := newFakeDecisionItemRepo()
		repo.items["s1/m1"] = &model.DecisionItem{SessionID: "s1", MessageID: "m1", Status: model.DecisionItemPending}
		repo.items["s1/m2"] = &model.DecisionItem{SessionID: "s1", MessageID: "m2", Status: model.DecisionItemHandled}
		repo.items["s2/m3"] = &model.DecisionItem{SessionID: "s2", MessageID: "m3", Status: model.DecisionItemPending}
		events := &fakeEventPublisher{}
		return &service_impl.DecisionItemServiceImpl{DecisionItemRepo: repo, Events: events}, repo, events
	}
	t.Run("when the session has pending items, closes them, leaves the other sessions' items and handled ones alone, and tells the dashboard", func(t *testing.T) {
		impl, repo, events := newImpl()

		count, err := impl.CloseSessionItems(ctx, "s1")

		require.NoError(t, err)
		assert.Equal(t, 1, count)
		assert.Equal(t, model.DecisionItemClosed, repo.items["s1/m1"].Status)
		assert.Equal(t, model.DecisionItemHandled, repo.items["s1/m2"].Status)
		assert.Equal(t, model.DecisionItemPending, repo.items["s2/m3"].Status)
		assert.Equal(t, []model.EventType{model.EventQueueUpdated}, events.types())
	})
	t.Run("when the session has no pending item, changes nothing", func(t *testing.T) {
		impl, _, events := newImpl()

		count, err := impl.CloseSessionItems(ctx, "s3")

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Empty(t, events.events)
	})
}

// TestDecisionItemServiceImplHandleSessionItems covers:
// - when the session has pending items, marks them handled, leaves the other sessions' items and closed ones alone, and tells the dashboard
// - when the session has no pending item, changes nothing
func TestDecisionItemServiceImplHandleSessionItems(t *testing.T) {
	ctx := context.Background()
	newImpl := func() (*service_impl.DecisionItemServiceImpl, *fakeDecisionItemRepo, *fakeEventPublisher) {
		repo := newFakeDecisionItemRepo()
		repo.items["s1/m1"] = &model.DecisionItem{SessionID: "s1", MessageID: "m1", Status: model.DecisionItemPending}
		repo.items["s1/m2"] = &model.DecisionItem{SessionID: "s1", MessageID: "m2", Status: model.DecisionItemPending}
		repo.items["s1/m3"] = &model.DecisionItem{SessionID: "s1", MessageID: "m3", Status: model.DecisionItemClosed}
		repo.items["s2/m4"] = &model.DecisionItem{SessionID: "s2", MessageID: "m4", Status: model.DecisionItemPending}
		events := &fakeEventPublisher{}
		return &service_impl.DecisionItemServiceImpl{DecisionItemRepo: repo, Events: events}, repo, events
	}
	t.Run("when the session has pending items, marks them handled, leaves the other sessions' items and closed ones alone, and tells the dashboard", func(t *testing.T) {
		impl, repo, events := newImpl()

		count, err := impl.HandleSessionItems(ctx, "s1")

		require.NoError(t, err)
		assert.Equal(t, 2, count)
		assert.Equal(t, model.DecisionItemHandled, repo.items["s1/m1"].Status)
		assert.Equal(t, model.DecisionItemHandled, repo.items["s1/m2"].Status)
		assert.Equal(t, model.DecisionItemClosed, repo.items["s1/m3"].Status)
		assert.Equal(t, model.DecisionItemPending, repo.items["s2/m4"].Status)
		assert.Equal(t, []model.EventType{model.EventQueueUpdated}, events.types())
	})
	t.Run("when the session has no pending item, changes nothing", func(t *testing.T) {
		impl, _, events := newImpl()

		count, err := impl.HandleSessionItems(ctx, "s3")

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Empty(t, events.events)
	})
}
