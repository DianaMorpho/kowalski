package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// worklogFixture runs the worklog service on a real database, as kow run does.
type worklogFixture struct {
	now        time.Time
	db         *gorm.DB
	service    *service_impl.WorklogServiceImpl
	directions *repo_impl.DirectionRepoImpl
	events     *repo_impl.ImpactEventRepoImpl
	sessions   *fakeSessionLister
}

func newWorklogFixture(t *testing.T) *worklogFixture {
	t.Helper()
	dir := t.TempDir()
	db, err := dal.Open(filepath.Join(dir, "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	f := &worklogFixture{
		now:        time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC),
		db:         db,
		directions: &repo_impl.DirectionRepoImpl{DB: db, DirectionDao: &dal.DirectionDao{}},
		events:     &repo_impl.ImpactEventRepoImpl{DB: db, ImpactEventDao: &dal.ImpactEventDao{}},
		sessions:   &fakeSessionLister{},
	}
	f.service = &service_impl.WorklogServiceImpl{
		WorklogRepo:       &repo_impl.WorklogRepoImpl{DB: db, WorklogDao: &dal.WorklogDao{}},
		ImpactEventRepo:   f.events,
		MessageRepo:       &repo_impl.MessageRepoImpl{DB: db, MessageDao: &dal.MessageDao{}},
		TokenUsageRepo:    &repo_impl.TokenUsageRepoImpl{DB: db, TokenUsageDao: &dal.TokenUsageDao{}},
		ModelPriceRepo:    &repo_impl.ModelPriceRepoImpl{ModelPricingDao: &dal.ModelPricingDao{Path: filepath.Join(dir, "model_pricing.json")}},
		DirectionRepo:     f.directions,
		ManagedThreadRepo: &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}},
		SessionLister:     f.sessions,
		Now:               func() time.Time { return f.now },
	}
	return f
}

// direction stores a direction with the sessions.
func (f *worklogFixture) direction(t *testing.T, name string, sessionIDs ...string) {
	t.Helper()
	direction, err := model.NewDirection(name, "")
	require.NoError(t, err)
	direction.Assign(sessionIDs...)
	require.NoError(t, f.directions.Create(context.Background(), direction))
}

// message stores a message of the session sent at the hour and minute of today.
func (f *worklogFixture) message(t *testing.T, sessionID, id, sender, text string, hour, minute int) {
	t.Helper()
	at := time.Date(2026, 12, 16, hour, minute, 0, 0, time.UTC)
	responseKind := ""
	if sender == model.SenderSession {
		responseKind = "final"
	}
	require.NoError(t, f.db.Create(&dal.Message{
		SessionID: sessionID, MessageID: id, Sender: sender, SentAt: at, Text: text, MentionOpenIDs: []string{}, ResponseKind: responseKind,
	}).Error)
}

func (f *worklogFixture) report(t *testing.T, query *model.WorklogQuery) *model.WorklogReport {
	t.Helper()
	report, err := f.service.Report(context.Background(), query)
	require.NoError(t, err)
	return report
}

type fakeWorklogSource struct {
	efforts  []*model.ExternalEffort
	err      error
	askedFor [2]string
}

func (s *fakeWorklogSource) Read(ctx context.Context, firstDay, lastDay string) ([]*model.ExternalEffort, error) {
	s.askedFor = [2]string{firstDay, lastDay}
	return s.efforts, s.err
}

type fakeWorklogSyncer struct {
	mode    model.WorklogSyncMode
	worklog json.RawMessage
}

func (s *fakeWorklogSyncer) Sync(ctx context.Context, mode model.WorklogSyncMode, worklog json.RawMessage) (*model.WorklogSyncResult, error) {
	s.mode, s.worklog = mode, worklog
	return &model.WorklogSyncResult{OK: true, Mode: mode, Summary: "nothing to change"}, nil
}

func findDirectionWorklog(report *model.WorklogReport, name string) *model.DirectionWorklog {
	for _, direction := range report.ByDirection {
		if direction.Name == name {
			return direction
		}
	}
	return nil
}

func findSessionWorklog(report *model.WorklogReport, sessionID string) *model.SessionWorklog {
	for _, direction := range report.ByDirection {
		for _, item := range direction.Items {
			if item.SessionID == sessionID {
				return item
			}
		}
	}
	return nil
}

// TestWorklogServiceImplReport covers:
// - when sessions have messages today, reckons their effort by direction, the sessions of no direction under 未归类, with the newest answer of each
// - when the worklog source command fails, keeps the estimates and says why in a warning
// - when the source measured a session's day, its measure takes the estimate's place, a session another agent started keeps no user time or prompts, and a session Kowalski never observed is left out
// - when Kowalski posted answers and push backs before it recorded its first triage, counts them once with the recorded triage, and leaves out those the recorded triage already covers
// - when the first triage was recorded before the range, counts only the recorded triage
func TestWorklogServiceImplReport(t *testing.T) {
	t.Run("when sessions have messages today, reckons their effort by direction, the sessions of no direction under 未归类, with the newest answer of each", func(t *testing.T) {
		f := newWorklogFixture(t)
		f.direction(t, "billing", "s1")
		f.message(t, "s1", "a", model.SenderHuman, "修一下登录", 10, 0)
		f.message(t, "s1", "b", model.SenderSession, "登录已修好", 10, 20)
		f.message(t, "s2", "c", model.SenderHuman, "看下日志", 11, 0)
		f.message(t, "s2", "d", model.SenderSession, "日志正常", 11, 10)
		f.message(t, "s2", "e", model.SenderHuman, "再看下指标", 11, 15)

		report := f.report(t, &model.WorklogQuery{})

		assert.Equal(t, "today", report.Range.Window)
		require.Len(t, report.ByDirection, 2)
		assert.Equal(t, "billing", report.ByDirection[0].Name)
		assert.Equal(t, model.EffortTotals{User: 5 * time.Minute, Agent: 20 * time.Minute, Interactions: 1}, report.ByDirection[0].EffortTotals)
		assert.Equal(t, model.UnassignedDirectionName, report.ByDirection[1].Name)
		assert.Equal(t, model.EffortTotals{User: 10 * time.Minute, Agent: 10 * time.Minute, Interactions: 2}, report.ByDirection[1].EffortTotals)
		assert.Equal(t, 15*time.Minute, report.Totals.User)
		assert.Equal(t, 30*time.Minute, report.Totals.Agent)
		assert.Equal(t, 2, report.Totals.ActiveSessions)
		assert.Equal(t, 1, report.Totals.ActiveDirections)
		assert.Equal(t, 2, report.Totals.EstimatedSessions)
		assert.Equal(t, "登录已修好", findSessionWorklog(report, "s1").LatestSummary)
		assert.Equal(t, model.EffortEstimated, findSessionWorklog(report, "s1").Source)
		assert.Empty(t, report.Warnings)
		assert.False(t, report.ExternalSourceConfigured)
		assert.False(t, report.SyncConfigured)
	})
	t.Run("when the worklog source command fails, keeps the estimates and says why in a warning", func(t *testing.T) {
		f := newWorklogFixture(t)
		f.direction(t, "billing", "s1")
		f.message(t, "s1", "a", model.SenderHuman, "修一下登录", 10, 0)
		f.message(t, "s1", "b", model.SenderSession, "登录已修好", 10, 20)
		source := &fakeWorklogSource{err: errors.New("tracker down")}
		f.service.Source = source

		report := f.report(t, &model.WorklogQuery{Window: "7d"})

		assert.True(t, report.ExternalSourceConfigured)
		assert.Equal(t, [2]string{"2026-12-10", "2026-12-16"}, source.askedFor)
		require.Len(t, report.Warnings, 1)
		assert.Contains(t, report.Warnings[0], "tracker down")
		assert.Equal(t, 20*time.Minute, report.Totals.Agent)
		assert.Equal(t, model.EffortEstimated, findSessionWorklog(report, "s1").Source)
	})
	t.Run("when the source measured a session's day, its measure takes the estimate's place, a session another agent started keeps no user time or prompts, and a session Kowalski never observed is left out", func(t *testing.T) {
		f := newWorklogFixture(t)
		f.direction(t, "billing", "s1")
		f.message(t, "s1", "a", model.SenderHuman, "修一下登录", 10, 0)
		f.message(t, "s1", "b", model.SenderSession, "登录已修好", 10, 20)
		f.message(t, "s3", "c", model.SenderHuman, "子任务", 12, 0)
		f.message(t, "s3", "d", model.SenderSession, "子任务完成", 12, 5)
		f.sessions.sessions = []*model.Session{{ID: "s3", HeadlessID: "h-3", BotName: "Codex", NodeID: "devbox"}}
		f.service.Source = &fakeWorklogSource{efforts: []*model.ExternalEffort{
			{Day: "2026-12-16", SessionID: "s1", EffortTotals: model.EffortTotals{User: time.Minute, Agent: 2 * time.Hour, Interactions: 4}, WorkName: "登录修复"},
			{Day: "2026-12-16", SessionID: "s3", EffortTotals: model.EffortTotals{User: 30 * time.Minute, Agent: time.Hour, Interactions: 7}},
			{Day: "2026-12-16", SessionID: "ghost", EffortTotals: model.EffortTotals{User: time.Hour, Agent: time.Hour, Interactions: 1}},
		}}

		report := f.report(t, &model.WorklogQuery{})

		s1 := findSessionWorklog(report, "s1")
		require.NotNil(t, s1)
		assert.Equal(t, model.EffortTotals{User: time.Minute, Agent: 2 * time.Hour, Interactions: 4}, s1.EffortTotals)
		assert.Equal(t, model.EffortExternal, s1.Source)
		s3 := findSessionWorklog(report, "s3")
		require.NotNil(t, s3)
		assert.Equal(t, model.EffortTotals{Agent: time.Hour}, s3.EffortTotals)
		assert.Equal(t, "Codex", s3.BotName)
		assert.Equal(t, "devbox", s3.NodeID)
		assert.Nil(t, findSessionWorklog(report, "ghost"))
		assert.Equal(t, 2, report.Totals.ExternalSessions)
		assert.Equal(t, time.Minute, report.Totals.User)
		assert.Equal(t, 3*time.Hour, report.Totals.Agent)
	})
	t.Run("when Kowalski posted answers and push backs before it recorded its first triage, counts them once with the recorded triage, and leaves out those the recorded triage already covers", func(t *testing.T) {
		f := newWorklogFixture(t)
		f.message(t, "s1", "a1", model.SenderBot, model.SendAnswer.Message("用方案 A"), 9, 0)
		f.message(t, "s1", "p1", model.SenderBot, model.SendPushback.Message("补测试"), 10, 0)
		f.message(t, "s1", "a2", model.SenderBot, model.SendAnswer.Message("用方案 B"), 13, 0)
		ctx := context.Background()
		require.NoError(t, f.events.SaveTriageEvent(ctx, &model.TriageEvent{ThreadID: 1, SessionID: "s1", MessageID: "w1", Decision: model.TriageAutoAnswer, CreatedAt: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}))
		require.NoError(t, f.events.SaveTriageEvent(ctx, &model.TriageEvent{ThreadID: 1, SessionID: "s1", MessageID: "w2", Decision: model.TriageComplete, CreatedAt: time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)}))

		deputy := f.report(t, &model.WorklogQuery{}).Impact.Deputy

		assert.Equal(t, 2, deputy.AutoAnswered)
		assert.Equal(t, 1, deputy.PushedBack)
		assert.Equal(t, 1, deputy.CompletedQuietly)
		assert.Equal(t, 4, deputy.TotalInterceptions())
		assert.True(t, deputy.HistoricalFallbackUsed)
	})
	t.Run("when the first triage was recorded before the range, counts only the recorded triage", func(t *testing.T) {
		f := newWorklogFixture(t)
		f.message(t, "s1", "a1", model.SenderBot, model.SendAnswer.Message("用方案 A"), 9, 0)
		ctx := context.Background()
		require.NoError(t, f.events.SaveTriageEvent(ctx, &model.TriageEvent{ThreadID: 1, SessionID: "s1", MessageID: "w0", Decision: model.TriageEscalate, CreatedAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}))
		require.NoError(t, f.events.SaveTriageEvent(ctx, &model.TriageEvent{ThreadID: 1, SessionID: "s1", MessageID: "w1", Decision: model.TriageAutoAnswer, CreatedAt: time.Date(2026, 12, 16, 9, 1, 0, 0, time.UTC)}))

		deputy := f.report(t, &model.WorklogQuery{}).Impact.Deputy

		assert.Equal(t, 1, deputy.AutoAnswered)
		assert.Zero(t, deputy.Escalated)
		assert.False(t, deputy.HistoricalFallbackUsed)
	})
}

// TestWorklogServiceImplSync covers:
// - when no sync command is set, Sync returns ErrWorklogSyncNotConfigured and the service says it is not configured
// - when a sync command is set, Sync hands it the mode and the worklog as given
func TestWorklogServiceImplSync(t *testing.T) {
	ctx := context.Background()
	t.Run("when no sync command is set, Sync returns ErrWorklogSyncNotConfigured and the service says it is not configured", func(t *testing.T) {
		f := newWorklogFixture(t)

		_, err := f.service.Sync(ctx, model.WorklogSyncPreview, json.RawMessage(`{}`))

		assert.ErrorIs(t, err, model.ErrWorklogSyncNotConfigured)
		assert.False(t, f.service.SyncConfigured())
	})
	t.Run("when a sync command is set, Sync hands it the mode and the worklog as given", func(t *testing.T) {
		f := newWorklogFixture(t)
		syncer := &fakeWorklogSyncer{}
		f.service.Syncer = syncer

		result, err := f.service.Sync(ctx, model.WorklogSyncApply, json.RawMessage(`{"window":"today"}`))

		require.NoError(t, err)
		assert.True(t, f.service.SyncConfigured())
		assert.True(t, result.OK)
		assert.Equal(t, model.WorklogSyncApply, syncer.mode)
		assert.JSONEq(t, `{"window":"today"}`, string(syncer.worklog))
		assert.True(t, f.report(t, &model.WorklogQuery{}).SyncConfigured)
	})
}

type fakeImpactEventRepo struct {
	triage []*model.TriageEvent
	routes []*model.RouteEvent
	err    error
}

func (r *fakeImpactEventRepo) SaveTriageEvent(ctx context.Context, event *model.TriageEvent) error {
	if r.err != nil {
		return r.err
	}
	r.triage = append(r.triage, event)
	return nil
}

func (r *fakeImpactEventRepo) SaveRouteEvent(ctx context.Context, event *model.RouteEvent) error {
	if r.err != nil {
		return r.err
	}
	r.routes = append(r.routes, event)
	return nil
}

func (r *fakeImpactEventRepo) ListTriageEvents(ctx context.Context, span model.TimeSpan) ([]*model.TriageEvent, error) {
	return r.triage, r.err
}

func (r *fakeImpactEventRepo) FirstTriageEventAt(ctx context.Context) (time.Time, error) {
	return time.Time{}, r.err
}

func (r *fakeImpactEventRepo) ListRouteEvents(ctx context.Context, span model.TimeSpan) ([]*model.RouteEvent, error) {
	return r.routes, r.err
}

// TestImpactRecorderTriage covers:
// - when Kowalski carries a verdict out, records what it decided about which message of which task
// - when the record fails, writes it to the error log and the triage goes through
func TestImpactRecorderTriage(t *testing.T) {
	t.Run("when Kowalski carries a verdict out, records what it decided about which message of which task", func(t *testing.T) {
		f := newTriageFixture(t)
		events := &fakeImpactEventRepo{}
		f.triage.ImpactRecorder = &service_impl.ImpactRecorder{ImpactEventRepo: events, Now: func() time.Time { return f.now }}
		f.say("m1", "已交付，MR 链接如下", time.Minute)
		f.answer("complete", "", "", "none", "", "", false)

		f.run(t)

		require.Len(t, events.triage, 1)
		assert.Equal(t, &model.TriageEvent{
			ThreadID: 1, SessionID: workerSessionID, DirectionID: f.directions.stored[0].ID, MessageID: "m1", Decision: model.TriageComplete, CreatedAt: f.now,
		}, events.triage[0])
	})
	t.Run("when the record fails, writes it to the error log and the triage goes through", func(t *testing.T) {
		f := newTriageFixture(t)
		var log bytes.Buffer
		f.triage.ImpactRecorder = &service_impl.ImpactRecorder{ImpactEventRepo: &fakeImpactEventRepo{err: errors.New("disk full")}, ErrorLog: &log, Now: func() time.Time { return f.now }}
		f.say("m1", "已交付", time.Minute)
		f.answer("complete", "", "", "none", "", "", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageComplete])
		assert.Equal(t, model.ManagedThreadCompleted, f.task(t).Status)
		assert.Contains(t, log.String(), "not recorded for the worklog")
		assert.Contains(t, log.String(), "disk full")
	})
}

// TestImpactRecorderRoute covers:
// - when Route sends the task to an earlier task's session, records the action, the task, its bot and whether its cache was warm
// - when Route opens a new task, records it with no earlier task and no warm cache
// - when the record fails, writes it to the error log and Route still returns the route
func TestImpactRecorderRoute(t *testing.T) {
	ctx := context.Background()
	t.Run("when Route sends the task to an earlier task's session, records the action, the task, its bot and whether its cache was warm", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		events := &fakeImpactEventRepo{}
		f.service.ImpactRecorder = &service_impl.ImpactRecorder{ImpactEventRepo: events, Now: func() time.Time { return f.now }}

		f.asker.answer = `{"action":"reuse_active","task_number":1,"bot":0,"reason":"缓存还热"}`
		reused, err := f.service.Route(ctx, "US 生日刷数", "proj")
		require.NoError(t, err)
		f.asker.answer = `{"action":"reopen_closed","task_number":2,"bot":0,"reason":"同一迁移"}`
		reopened, err := f.service.Route(ctx, "迁移后续", "proj")
		require.NoError(t, err)

		require.Len(t, events.routes, 2)
		proj := f.directions.stored[0].ID
		assert.Equal(t, &model.RouteEvent{DirectionID: proj, Action: model.RouteReuseActive, TaskID: reused.Task.ID, BotName: "Codex", CacheWarm: true, CreatedAt: f.now}, events.routes[0])
		assert.Equal(t, &model.RouteEvent{DirectionID: proj, Action: model.RouteReopenClosed, TaskID: reopened.Task.ID, BotName: "Claude", CreatedAt: f.now}, events.routes[1])
	})
	t.Run("when Route opens a new task, records it with no earlier task and no warm cache", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		events := &fakeImpactEventRepo{}
		f.service.ImpactRecorder = &service_impl.ImpactRecorder{ImpactEventRepo: events, Now: func() time.Time { return f.now }}
		f.asker.answer = `{"action":"new_task","task_number":0,"bot":2,"reason":"新课题"}`

		_, err := f.service.Route(ctx, "评审一个 MR", "proj")

		require.NoError(t, err)
		require.Len(t, events.routes, 1)
		assert.Equal(t, &model.RouteEvent{DirectionID: f.directions.stored[0].ID, Action: model.RouteNewTask, BotName: "Codex", CreatedAt: f.now}, events.routes[0])
	})
	t.Run("when the record fails, writes it to the error log and Route still returns the route", func(t *testing.T) {
		f := newRouteFixture(t, claudeProfile(), codexProfile())
		var log bytes.Buffer
		f.service.ImpactRecorder = &service_impl.ImpactRecorder{ImpactEventRepo: &fakeImpactEventRepo{err: errors.New("disk full")}, ErrorLog: &log, Now: func() time.Time { return f.now }}
		f.asker.answer = `{"action":"new_task","task_number":0,"bot":1,"reason":"新课题"}`

		route, err := f.service.Route(ctx, "评审一个 MR", "proj")

		require.NoError(t, err)
		assert.Equal(t, model.RouteNewTask, route.Action)
		assert.Contains(t, log.String(), "disk full")
	})
}
