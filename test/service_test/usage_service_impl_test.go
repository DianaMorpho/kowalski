package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// usageFixture runs the usage service on a real database, as kow run does, so the records go through the transaction.
type usageFixture struct {
	now        time.Time
	dir        string
	service    *service_impl.UsageServiceImpl
	usageRepo  *repo_impl.TokenUsageRepoImpl
	directions *repo_impl.DirectionRepoImpl
	tasks      *repo_impl.ManagedThreadRepoImpl
}

func newUsageFixture(t *testing.T) *usageFixture {
	t.Helper()
	dir := t.TempDir()
	db, err := dal.Open(filepath.Join(dir, "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	f := &usageFixture{
		now:        time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		dir:        dir,
		usageRepo:  &repo_impl.TokenUsageRepoImpl{DB: db, TokenUsageDao: &dal.TokenUsageDao{}},
		directions: &repo_impl.DirectionRepoImpl{DB: db, DirectionDao: &dal.DirectionDao{}},
		tasks:      &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}},
	}
	f.service = &service_impl.UsageServiceImpl{
		TokenUsageRepo:    f.usageRepo,
		DirectionRepo:     f.directions,
		ManagedThreadRepo: f.tasks,
		ModelPriceRepo:    &repo_impl.ModelPriceRepoImpl{ModelPricingDao: &dal.ModelPricingDao{Path: filepath.Join(dir, "model_pricing.json")}},
		Config:            &model.Config{KowalskiBotAppID: "cli_kowalski", MonthlyBudgetUSD: 100},
		Now:               func() time.Time { return f.now },
	}
	return f
}

func usageSession(id, botAppID string, spawnedAt time.Time, input, output, cacheRead int64, turns int64) *model.Session {
	return &model.Session{
		ID: id, BotAppID: botAppID, BotName: "bot " + botAppID, CLI: "claude-code", Title: "title " + id, SpawnedAt: spawnedAt,
		TokenUsage: &model.SessionTokenUsage{Model: "claude-opus-5-5", Totals: model.TokenCounts{Input: input, Output: output, CacheRead: cacheRead}, Turns: turns},
	}
}

func (f *usageFixture) record(t *testing.T, sessions ...*model.Session) {
	t.Helper()
	require.NoError(t, f.service.RecordSessionTokens(context.Background(), sessions))
}

func (f *usageFixture) report(t *testing.T, window model.UsageWindow) *model.UsageReport {
	t.Helper()
	report, err := f.service.Report(context.Background(), window)
	require.NoError(t, err)
	return report
}

// TestUsageServiceImplRecordSessionTokens covers:
// - when kow first observes sessions that ran for a month, stores their totals as baselines that today's usage leaves out and all includes
// - when the sessions used more, records only the growth for today, with the session's direction, the Kowalski bot and the task marked
// - when a session's counts shrank after /clear, records the new counts as new usage and no negative delta
// - when a session began after counting started, counts all it used for today
// - when a session has no usage counted, records nothing for it
// - when the same counts are observed twice, records them once
func TestUsageServiceImplRecordSessionTokens(t *testing.T) {
	ctx := context.Background()
	monthAgo := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)

	t.Run("when kow first observes sessions that ran for a month, stores their totals as baselines that today's usage leaves out and all includes", func(t *testing.T) {
		f := newUsageFixture(t)

		f.record(t, usageSession("old", "cli_claude", monthAgo, 50_000_000, 10, 0, 100))

		today := f.report(t, model.UsageWindowToday)
		assert.Zero(t, today.Summary.Tokens.Total())
		assert.Zero(t, today.Daily[0].Roles[model.UsageRoleWorker].Tokens.Total())
		all := f.report(t, model.UsageWindowAll)
		assert.Equal(t, int64(50_000_010), all.Summary.Tokens.Total())
		assert.Equal(t, int64(50_000_010), all.Summary.BaselineTokens)
		assert.Zero(t, all.Daily[len(all.Daily)-1].Roles[model.UsageRoleWorker].Tokens.Total())
	})
	t.Run("when the sessions used more, records only the growth for today, with the session's direction, the Kowalski bot and the task marked", func(t *testing.T) {
		f := newUsageFixture(t)
		direction, err := model.NewDirection("proj", "")
		require.NoError(t, err)
		direction.SessionIDs = []string{"work"}
		require.NoError(t, f.directions.Create(ctx, direction))
		task := model.NewManagedThread(direction, &model.TaskStart{Title: "补单测", Goal: "g"}, &model.BotProfile{BotAppID: "cli_claude"}, "oc_work", &model.ThreadStart{RootMessageID: "om_root"})
		task.SessionID = "work"
		require.NoError(t, f.tasks.Create(ctx, task))
		f.record(t, usageSession("work", "cli_claude", monthAgo, 1000, 10, 0, 1), usageSession("deputy", "cli_kowalski", monthAgo, 500, 5, 0, 1))
		f.now = f.now.Add(5 * time.Minute)

		f.record(t, usageSession("work", "cli_claude", monthAgo, 1_001_000, 10, 2_000_000, 3), usageSession("deputy", "cli_kowalski", monthAgo, 100_500, 5, 0, 2))

		report := f.report(t, model.UsageWindowToday)
		assert.Equal(t, int64(1_000_000+2_000_000+100_000), report.Summary.Tokens.Total())
		require.Len(t, report.TopSessions, 2)
		work := report.TopSessions[0]
		assert.Equal(t, "work", work.SessionID)
		assert.Equal(t, "title work", work.Title)
		assert.Equal(t, "proj", work.DirectionName)
		assert.True(t, work.IsManagedTask)
		assert.InDelta(t, 4+0.4, work.CostUSD, 1e-9)
		assert.True(t, report.TopSessions[1].IsKowalskiBot)
		assert.Equal(t, int64(100_000), report.ByRole[1].Tokens.Total())
		assert.InDelta(t, 0.048, report.Summary.BudgetRatio(), 1e-9)
	})
	t.Run("when a session's counts shrank after /clear, records the new counts as new usage and no negative delta", func(t *testing.T) {
		f := newUsageFixture(t)
		f.record(t, usageSession("s1", "cli_claude", monthAgo, 1000, 100, 5000, 10))
		f.now = f.now.Add(5 * time.Minute)

		f.record(t, usageSession("s1", "cli_claude", monthAgo, 30, 3, 0, 1))

		rows, err := f.usageRepo.ListSessionUsage(ctx, "")
		require.NoError(t, err)
		require.Len(t, rows, 2)
		for _, row := range rows {
			assert.GreaterOrEqual(t, row.Tokens.Input, int64(0))
			assert.GreaterOrEqual(t, row.Tokens.CacheRead, int64(0))
		}
		assert.Equal(t, int64(33), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
	t.Run("when a session began after counting started, counts all it used for today", func(t *testing.T) {
		f := newUsageFixture(t)
		f.record(t, usageSession("old", "cli_claude", monthAgo, 10, 0, 0, 1))
		f.now = f.now.Add(time.Hour)

		f.record(t, usageSession("old", "cli_claude", monthAgo, 10, 0, 0, 1), usageSession("new", "cli_claude", f.now.Add(-time.Minute), 700, 7, 0, 1))

		assert.Equal(t, int64(707), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
	t.Run("when a session has no usage counted, records nothing for it", func(t *testing.T) {
		f := newUsageFixture(t)

		f.record(t, &model.Session{ID: "quiet", BotAppID: "cli_claude"})

		stored, err := f.usageRepo.ListSessionSnapshots(ctx, []string{"quiet"})
		require.NoError(t, err)
		assert.Empty(t, stored)
	})
	t.Run("when the same counts are observed twice, records them once", func(t *testing.T) {
		f := newUsageFixture(t)
		f.record(t, usageSession("s1", "cli_claude", monthAgo, 10, 0, 0, 1))
		f.record(t, usageSession("s1", "cli_claude", monthAgo, 20, 0, 0, 1))
		f.record(t, usageSession("s1", "cli_claude", monthAgo, 20, 0, 0, 1))

		rows, err := f.usageRepo.ListSessionUsage(ctx, "")
		require.NoError(t, err)
		assert.Len(t, rows, 2)
		assert.Equal(t, int64(10), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
}

// fakeSessionTokenReader answers the reads of single sessions from usageMap, failing the sessions of errMap, and keeps
// which sessions it read and how many reads ran at once at most.
type fakeSessionTokenReader struct {
	mu          sync.Mutex
	usageMap    map[string]*model.SessionTokenUsage
	errMap      map[string]error
	reads       []string
	running     int
	mostRunning int
}

func newFakeSessionTokenReader() *fakeSessionTokenReader {
	return &fakeSessionTokenReader{usageMap: map[string]*model.SessionTokenUsage{}, errMap: map[string]error{}}
}

func (r *fakeSessionTokenReader) Read(ctx context.Context, sessionID string) (*model.SessionTokenUsage, error) {
	r.mu.Lock()
	r.reads = append(r.reads, sessionID)
	r.running++
	r.mostRunning = max(r.mostRunning, r.running)
	usage, err := r.usageMap[sessionID], r.errMap[sessionID]
	r.mu.Unlock()
	time.Sleep(time.Millisecond)
	r.mu.Lock()
	r.running--
	r.mu.Unlock()
	return usage, err
}

// takeReads returns the sessions read since the last call.
func (r *fakeSessionTokenReader) takeReads() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	reads := r.reads
	r.reads = nil
	return reads
}

func (r *fakeSessionTokenReader) count(sessionID string, input, output int64, turns int64) {
	r.usageMap[sessionID] = &model.SessionTokenUsage{Model: "claude-opus-5-5", Totals: model.TokenCounts{Input: input, Output: output}, Turns: turns}
}

// openSession is an open session as botmux observe lists it, without its tokens.
func openSession(id string, spawnedAt, lastActivityAt time.Time) *model.Session {
	return &model.Session{
		ID: id, BotAppID: "cli_claude", BotName: "bot cli_claude", CLI: "claude-code", Title: "title " + id, SpawnedAt: spawnedAt, LastActivityAt: lastActivityAt,
		Task: model.Task{Kind: "delivered"},
	}
}

func (f *usageFixture) baselineRows(t *testing.T) map[string]bool {
	t.Helper()
	rows, err := f.usageRepo.ListSessionUsage(context.Background(), "")
	require.NoError(t, err)
	baselineMap := map[string]bool{}
	for _, row := range rows {
		baselineMap[row.SessionID] = row.IsBaseline
	}
	return baselineMap
}

// TestUsageServiceImplReadsOpenSessions covers:
// - when botmux observe lists open sessions without tokens, reads each once, records one that began before counting started as a baseline and one that began after in full, and reads no closed session
// - when the next round lists them neither active since nor at work, reads none
// - when a session was active since, reads it once more and records the growth for today
// - when a session was active since but its tokens did not grow, keeps the new read and reads it no more
// - when a session is at work, reads it every round and once more after it stops, as botmux moves the activity only when a message comes in
// - when botmux has not counted an open session's tokens yet, as it has not on the first read of an agy session, stores nothing and reads it again the next round
// - when more sessions need a read than one round reads, reads the latest active first, at most four at once, and the rest in the next rounds
// - when reading one session fails, records the others, returns the failure and reads it again the next round
// - when a session counted before is reopened, reads it and records only the growth
func TestUsageServiceImplReadsOpenSessions(t *testing.T) {
	ctx := context.Background()
	monthAgo := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	// newReadingFixture starts counting with a closed session, so the sessions that began before now began before
	// counting started.
	newReadingFixture := func(t *testing.T) (*usageFixture, *fakeSessionTokenReader) {
		f := newUsageFixture(t)
		reader := newFakeSessionTokenReader()
		f.service.SessionTokenReader = reader
		closed := usageSession("closed", "cli_claude", monthAgo, 1, 0, 0, 1)
		closed.Closed = true
		f.record(t, closed)
		f.now = f.now.Add(time.Hour)
		return f, reader
	}

	t.Run("when botmux observe lists open sessions without tokens, reads each once, records one that began before counting started as a baseline and one that began after in full, and reads no closed session", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		reader.count("old", 140_000_000, 1_000, 900)
		reader.count("new", 7_000, 70, 2)
		closedWithout := openSession("closed-agy", monthAgo, monthAgo)
		closedWithout.Closed = true

		f.record(t, openSession("old", monthAgo, f.now.Add(-time.Minute)), openSession("new", f.now.Add(-30*time.Minute), f.now.Add(-time.Minute)), closedWithout)

		assert.ElementsMatch(t, []string{"old", "new"}, reader.takeReads())
		assert.Equal(t, map[string]bool{"closed": true, "old": true, "new": false}, f.baselineRows(t))
		assert.Equal(t, int64(7_070), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
		assert.Equal(t, int64(140_001_000+7_070+1), f.report(t, model.UsageWindowAll).Summary.Tokens.Total())
	})
	t.Run("when the next round lists them neither active since nor at work, reads none", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		reader.count("old", 1_000, 10, 1)
		sessions := []*model.Session{openSession("old", monthAgo, f.now.Add(-time.Minute))}
		f.record(t, sessions...)
		reader.takeReads()
		f.now = f.now.Add(5 * time.Minute)

		f.record(t, sessions...)

		assert.Empty(t, reader.takeReads())
	})
	t.Run("when a session was active since, reads it once more and records the growth for today", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		reader.count("old", 1_000_000, 10, 1)
		f.record(t, openSession("old", monthAgo, f.now.Add(-time.Minute)))
		reader.takeReads()
		f.now = f.now.Add(5 * time.Minute)
		reader.count("old", 1_300_000, 20, 2)

		f.record(t, openSession("old", monthAgo, f.now.Add(-time.Minute)))

		assert.Equal(t, []string{"old"}, reader.takeReads())
		assert.Equal(t, int64(300_010), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
	t.Run("when a session was active since but its tokens did not grow, keeps the new read and reads it no more", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		reader.count("old", 1_000, 10, 1)
		f.record(t, openSession("old", monthAgo, f.now.Add(-time.Minute)))
		f.now = f.now.Add(5 * time.Minute)
		f.record(t, openSession("old", monthAgo, f.now.Add(-time.Minute)))
		reader.takeReads()

		f.record(t, openSession("old", monthAgo, f.now.Add(-time.Minute)))

		assert.Empty(t, reader.takeReads())
		stored, err := f.usageRepo.ListSessionSnapshots(ctx, []string{"old"})
		require.NoError(t, err)
		assert.True(t, stored["old"][0].LastRead.ActivityAt.Equal(f.now.Add(-time.Minute)))
		assert.Zero(t, f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
	t.Run("when a session is at work, reads it every round and once more after it stops, as botmux moves the activity only when a message comes in", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		messageAt := f.now.Add(-time.Minute)
		working := openSession("work", f.now.Add(-time.Hour), messageAt)
		working.Task.Kind = "working"
		reader.count("work", 100, 1, 1)
		f.record(t, working)
		f.now = f.now.Add(5 * time.Minute)
		reader.count("work", 5_000, 50, 5)
		f.record(t, working)
		assert.Equal(t, []string{"work", "work"}, reader.takeReads())

		f.now = f.now.Add(5 * time.Minute)
		reader.count("work", 9_000, 90, 9)
		f.record(t, openSession("work", f.now.Add(-time.Hour), messageAt))
		f.record(t, openSession("work", f.now.Add(-time.Hour), messageAt))

		assert.Equal(t, []string{"work"}, reader.takeReads())
		assert.Equal(t, int64(9_090), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
	t.Run("when botmux has not counted an open session's tokens yet, as it has not on the first read of an agy session, stores nothing and reads it again the next round", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		agy := openSession("agy", monthAgo, f.now.Add(-time.Minute))
		agy.CLI = "antigravity"
		f.record(t, agy)
		stored, err := f.usageRepo.ListSessionSnapshots(ctx, []string{"agy"})
		require.NoError(t, err)
		assert.Empty(t, stored)
		reader.count("agy", 145_000_000, 400_000, 528)

		f.record(t, agy)

		assert.Equal(t, []string{"agy", "agy"}, reader.takeReads())
		assert.Equal(t, map[string]bool{"closed": true, "agy": true}, f.baselineRows(t))
	})
	t.Run("when more sessions need a read than one round reads, reads the latest active first, at most four at once, and the rest in the next rounds", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		var sessions []*model.Session
		for i := range 35 {
			id := fmt.Sprintf("s%02d", i)
			reader.count(id, 10, 1, 1)
			sessions = append(sessions, openSession(id, monthAgo, f.now.Add(-time.Duration(i)*time.Minute)))
		}

		f.record(t, sessions...)
		first := reader.takeReads()
		f.record(t, sessions...)
		second := reader.takeReads()

		require.Len(t, first, 30)
		assert.NotContains(t, first, "s30")
		assert.ElementsMatch(t, []string{"s30", "s31", "s32", "s33", "s34"}, second)
		assert.LessOrEqual(t, reader.mostRunning, 4)
		f.record(t, sessions...)
		assert.Empty(t, reader.takeReads())
		assert.Len(t, f.baselineRows(t), 36)
	})
	t.Run("when reading one session fails, records the others, returns the failure and reads it again the next round", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		reader.count("good", 10, 1, 1)
		reader.errMap["bad"] = errors.New("botmux observe timed out")
		sessions := []*model.Session{openSession("good", monthAgo, f.now), openSession("bad", monthAgo, f.now)}

		err := f.service.RecordSessionTokens(ctx, sessions)

		assert.ErrorContains(t, err, "bad")
		assert.ErrorContains(t, err, "botmux observe timed out")
		assert.Contains(t, f.baselineRows(t), "good")
		reader.takeReads()
		delete(reader.errMap, "bad")
		reader.count("bad", 20, 2, 1)
		f.record(t, sessions...)
		assert.Equal(t, []string{"bad"}, reader.takeReads())
	})
	t.Run("when a session counted before is reopened, reads it and records only the growth", func(t *testing.T) {
		f, reader := newReadingFixture(t)
		reader.count("closed", 501, 0, 3)

		f.record(t, openSession("closed", monthAgo, f.now))

		assert.Equal(t, []string{"closed"}, reader.takeReads())
		assert.Equal(t, int64(500), f.report(t, model.UsageWindowToday).Summary.Tokens.Total())
	})
}

// TestUsageServiceImplReport covers:
// - when model_pricing.json gives a model a price, the report prices it, and lists a model it does not price as unpriced
// - when model_pricing.json is not valid, returns the error
func TestUsageServiceImplReport(t *testing.T) {
	t.Run("when model_pricing.json gives a model a price, the report prices it, and lists a model it does not price as unpriced", func(t *testing.T) {
		f := newUsageFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(f.dir, "model_pricing.json"), []byte(`{"models":[{"prefix":"gemini-4","input_per_m":2,"output_per_m":10}]}`), 0o600))
		gemini := usageSession("g", "cli_agy", f.now.Add(time.Minute), 1_000_000, 100_000, 0, 1)
		gemini.TokenUsage.Model = "gemini-4-neon"
		codex := usageSession("c", "cli_codex", f.now.Add(time.Minute), 5, 5, 0, 1)
		codex.TokenUsage.Model = "gpt-5.6-terra"
		f.record(t, usageSession("seed", "cli_claude", f.now.Add(-time.Hour), 1, 0, 0, 0))
		f.now = f.now.Add(2 * time.Minute)

		f.record(t, gemini, codex)

		report := f.report(t, model.UsageWindowToday)
		assert.InDelta(t, 3.0, report.Summary.CostUSD, 1e-9)
		assert.Equal(t, []string{"gpt-5.6-terra"}, report.Summary.UnpricedModels)
	})
	t.Run("when model_pricing.json is not valid, returns the error", func(t *testing.T) {
		f := newUsageFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(f.dir, "model_pricing.json"), []byte(`{"models":[{"prefix":""}]}`), 0o600))

		_, err := f.service.Report(context.Background(), model.UsageWindowToday)

		assert.ErrorIs(t, err, model.ErrBadModelPrice)
	})
}

// TestLLMCallRecorder covers:
// - when a call ends, records it under the recorder's purpose with the scope of its context, its tokens, model, time and cost
// - when a call failed with estimated usage, records it as failed and estimated
// - when the call's context is done, still records the call
// - when recording fails, writes why to the error log and lets the call be
func TestLLMCallRecorder(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	newRecorder := func(t *testing.T, purpose model.LLMPurpose) (*service_impl.LLMCallRecorder, *repo_impl.TokenUsageRepoImpl) {
		f := newUsageFixture(t)
		return &service_impl.LLMCallRecorder{Purpose: purpose, TokenUsageRepo: f.usageRepo, Now: func() time.Time { return now }}, f.usageRepo
	}
	callRows := func(t *testing.T, r *repo_impl.TokenUsageRepoImpl) []*model.LLMCallUsageRow {
		rows, err := r.ListLLMCallUsage(context.Background(), "")
		require.NoError(t, err)
		return rows
	}

	t.Run("when a call ends, records it under the recorder's purpose with the scope of its context, its tokens, model, time and cost", func(t *testing.T) {
		recorder, r := newRecorder(t, model.LLMPurposeTriage)
		ctx := llm.WithCallScope(context.Background(), llm.CallScope{DirectionID: 4, SessionID: "s1"})

		recorder.ObserveCall(ctx, &llm.Call{
			CLI: llm.CLIClaude, Model: "claude-opus-5-5", Duration: 2 * time.Second,
			Usage: llm.Usage{InputTokens: 10, OutputTokens: 20, CacheReadTokens: 30, CacheCreateTokens: 40, ReportedCostUSD: 0.01},
		})

		rows := callRows(t, r)
		require.Len(t, rows, 1)
		assert.Equal(t, &model.LLMCallUsageRow{
			Day: "2026-12-15", Purpose: model.LLMPurposeTriage, CLI: "claude", Model: "claude-opus-5-5", DirectionID: 4, SessionID: "s1", Calls: 1,
			Duration: 2 * time.Second, Tokens: model.TokenCounts{Input: 10, Output: 20, CacheRead: 30, CacheCreate: 40}, ReportedCostUSD: 0.01,
		}, rows[0])
	})
	t.Run("when a call failed with estimated usage, records it as failed and estimated", func(t *testing.T) {
		recorder, r := newRecorder(t, model.LLMPurposeNotes)

		recorder.ObserveCall(context.Background(), &llm.Call{CLI: llm.CLIAgy, Err: llm.ErrTimeout, Usage: llm.Usage{InputTokens: 5, Estimated: true}})

		rows := callRows(t, r)
		require.Len(t, rows, 1)
		assert.Equal(t, model.LLMPurposeNotes, rows[0].Purpose)
		assert.Equal(t, int64(1), rows[0].FailedCalls)
		assert.True(t, rows[0].Estimated)
	})
	t.Run("when the call's context is done, still records the call", func(t *testing.T) {
		recorder, r := newRecorder(t, model.LLMPurposeGrade)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		recorder.ObserveCall(ctx, &llm.Call{CLI: llm.CLIClaude, Err: llm.ErrTimeout})

		assert.Len(t, callRows(t, r), 1)
	})
	t.Run("when recording fails, writes why to the error log and lets the call be", func(t *testing.T) {
		var log errorLog
		recorder := &service_impl.LLMCallRecorder{Purpose: model.LLMPurposeRoute, TokenUsageRepo: failingUsageRepo{}, Now: func() time.Time { return now }, ErrorLog: &log}

		recorder.ObserveCall(context.Background(), &llm.Call{CLI: llm.CLIClaude})

		assert.Contains(t, string(log), "route llm call not recorded: disk full")
	})
}

type errorLog []byte

func (l *errorLog) Write(p []byte) (int, error) {
	*l = append(*l, p...)
	return len(p), nil
}

type failingUsageRepo struct {
	*repo_impl.TokenUsageRepoImpl
}

func (failingUsageRepo) SaveLLMCall(ctx context.Context, call *model.LLMCall) error {
	return errors.New("disk full")
}

type fakeTokenRecorder struct {
	sessions []*model.Session
	err      error
}

func (r *fakeTokenRecorder) RecordSessionTokens(ctx context.Context, sessions []*model.Session) error {
	r.sessions = sessions
	return r.err
}

// TestMessageSyncServiceImplRecordsTokens covers:
// - when sync lists the sessions, gives all of them to the token recorder
// - when recording fails, reports the failure among the errors and still syncs the sessions
func TestMessageSyncServiceImplRecordsTokens(t *testing.T) {
	ctx := context.Background()
	t.Run("when sync lists the sessions, gives all of them to the token recorder", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", nil)
		f.lister.sessions = append(f.lister.sessions, &model.Session{ID: "sub", HeadlessID: "hl_sub"})
		recorder := &fakeTokenRecorder{}
		f.service.TokenRecorder = recorder

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Len(t, recorder.sessions, 2)
	})
	t.Run("when recording fails, reports the failure among the errors and still syncs the sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1"), readBytes: 10})
		f.service.TokenRecorder = &fakeTokenRecorder{err: errors.New("database locked")}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "token-usage", report.Errors[0].SessionID)
		assert.Len(t, report.Sessions, 1)
	})
}
