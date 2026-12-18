package repo

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newWorklogDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return db
}

func storeWorkMessage(t *testing.T, db *gorm.DB, sessionID, id, sender, responseKind, text string, at time.Time) {
	t.Helper()
	require.NoError(t, db.Create(&dal.Message{
		SessionID: sessionID, MessageID: id, Sender: sender, SentAt: at.UTC(), Text: text, MentionOpenIDs: []string{}, ResponseKind: responseKind,
	}).Error)
}

// TestDirectionRepoImplExternalRef covers:
// - when a direction is referred and updated, List and GetByName return the ref, and a later update keeps it
// - when the ref is cleared, the direction is stored with no ref
func TestDirectionRepoImplExternalRef(t *testing.T) {
	ctx := context.Background()
	t.Run("when a direction is referred and updated, List and GetByName return the ref, and a later update keeps it", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing", "sess-1")
		d.Refer("https://tracker.example.com/PROJ-1")
		require.NoError(t, r.Update(ctx, d))

		d.Describe("new description")
		require.NoError(t, r.Update(ctx, d))
		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)
		list, err := r.List(ctx)
		require.NoError(t, err)

		assert.Equal(t, model.ExternalRef("https://tracker.example.com/PROJ-1"), got.ExternalRef)
		assert.Equal(t, "new description", got.Description)
		require.Len(t, list, 1)
		assert.Equal(t, model.ExternalRef("https://tracker.example.com/PROJ-1"), list[0].ExternalRef)
	})
	t.Run("when the ref is cleared, the direction is stored with no ref", func(t *testing.T) {
		r, _ := newTestRepo(t)
		d := createDirection(t, r, "billing")
		d.Refer("PROJ-1")
		require.NoError(t, r.Update(ctx, d))

		d.Refer("")
		require.NoError(t, r.Update(ctx, d))
		got, err := r.GetByName(ctx, "billing")
		require.NoError(t, err)

		assert.Empty(t, got.ExternalRef)
	})
}

// TestManagedThreadRepoImplSaveExternalRef covers:
// - when a task was started with a ref, Create stores it
// - when the task is open or closed, SaveExternalRef stores the ref and leaves the status and the rounds as stored
// - when the task does not exist, SaveExternalRef returns ErrNotFound
func TestManagedThreadRepoImplSaveExternalRef(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	t.Run("when a task was started with a ref, Create stores it", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		thread := model.NewManagedThread(&model.Direction{ID: 1}, &model.TaskStart{Title: "t", Goal: "g", ExternalRef: "PROJ-7"},
			&model.BotProfile{BotAppID: "cli_worker"}, "oc_work", &model.ThreadStart{RootMessageID: "om_ref"})
		require.NoError(t, r.Create(ctx, thread))

		got, err := r.Get(ctx, thread.ID)

		require.NoError(t, err)
		assert.Equal(t, model.ExternalRef("PROJ-7"), got.ExternalRef)
	})
	t.Run("when the task is open or closed, SaveExternalRef stores the ref and leaves the status and the rounds as stored", func(t *testing.T) {
		r := newManagedThreadRepo(t)
		open := storeThread(t, r, 1, "om_open")
		closed := storeThread(t, r, 1, "om_closed")
		closed.Close("done", now)
		require.NoError(t, r.SaveState(ctx, closed))

		open.Refer("PROJ-1")
		open.AutoRoundCount = 9
		closed.Refer("https://tracker.example.com/PROJ-2")
		require.NoError(t, r.SaveExternalRef(ctx, open))
		require.NoError(t, r.SaveExternalRef(ctx, closed))
		gotOpen, err := r.Get(ctx, open.ID)
		require.NoError(t, err)
		gotClosed, err := r.Get(ctx, closed.ID)
		require.NoError(t, err)

		assert.Equal(t, model.ExternalRef("PROJ-1"), gotOpen.ExternalRef)
		assert.Zero(t, gotOpen.AutoRoundCount)
		assert.Equal(t, model.ManagedThreadActive, gotOpen.Status)
		assert.Equal(t, model.ExternalRef("https://tracker.example.com/PROJ-2"), gotClosed.ExternalRef)
		assert.Equal(t, model.ManagedThreadClosed, gotClosed.Status)
	})
	t.Run("when the task does not exist, SaveExternalRef returns ErrNotFound", func(t *testing.T) {
		r := newManagedThreadRepo(t)

		err := r.SaveExternalRef(ctx, &model.ManagedThread{ID: 42, ExternalRef: "PROJ-1"})

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestImpactEventRepoImpl covers:
// - when nothing is recorded, FirstTriageEventAt is zero and the lists are empty
// - when triage events are recorded, ListTriageEvents returns those of the span oldest first, and FirstTriageEventAt the first
// - when route events are recorded, ListRouteEvents returns those of the span, a zero start reaching back to the first
func TestImpactEventRepoImpl(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, pst)
	newRepo := func(t *testing.T) *repo_impl.ImpactEventRepoImpl {
		return &repo_impl.ImpactEventRepoImpl{DB: newWorklogDB(t), ImpactEventDao: &dal.ImpactEventDao{}}
	}
	triage := func(messageID string, decision model.TriageDecision, at time.Time) *model.TriageEvent {
		return &model.TriageEvent{ThreadID: 3, SessionID: "s1", DirectionID: 2, MessageID: messageID, Decision: decision, UserAction: "decide", Urgent: true, Forced: true, CreatedAt: at}
	}
	t.Run("when nothing is recorded, FirstTriageEventAt is zero and the lists are empty", func(t *testing.T) {
		r := newRepo(t)
		span := model.TimeSpan{End: at}

		first, err := r.FirstTriageEventAt(ctx)
		require.NoError(t, err)
		events, err := r.ListTriageEvents(ctx, span)
		require.NoError(t, err)
		routes, err := r.ListRouteEvents(ctx, span)
		require.NoError(t, err)

		assert.True(t, first.IsZero())
		assert.Empty(t, events)
		assert.Empty(t, routes)
	})
	t.Run("when triage events are recorded, ListTriageEvents returns those of the span oldest first, and FirstTriageEventAt the first", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, r.SaveTriageEvent(ctx, triage("m3", model.TriageComplete, at.Add(2*time.Hour))))
		require.NoError(t, r.SaveTriageEvent(ctx, triage("m1", model.TriageAutoAnswer, at.Add(-time.Hour))))
		require.NoError(t, r.SaveTriageEvent(ctx, triage("m2", model.TriagePushBack, at)))

		events, err := r.ListTriageEvents(ctx, model.TimeSpan{Start: at.Add(-time.Hour), End: at.Add(2 * time.Hour)})
		require.NoError(t, err)
		first, err := r.FirstTriageEventAt(ctx)
		require.NoError(t, err)

		require.Len(t, events, 2)
		assert.Equal(t, triage("m1", model.TriageAutoAnswer, at.Add(-time.Hour).UTC()), events[0])
		assert.Equal(t, "m2", events[1].MessageID)
		assert.Equal(t, model.TriagePushBack, events[1].Decision)
		assert.True(t, first.Equal(at.Add(-time.Hour)))
	})
	t.Run("when route events are recorded, ListRouteEvents returns those of the span, a zero start reaching back to the first", func(t *testing.T) {
		r := newRepo(t)
		reuse := &model.RouteEvent{DirectionID: 2, Action: model.RouteReuseActive, TaskID: 5, BotName: "Claude", CacheWarm: true, CreatedAt: at.Add(-48 * time.Hour)}
		created := &model.RouteEvent{DirectionID: 2, Action: model.RouteNewTask, BotName: "Codex", CreatedAt: at}
		require.NoError(t, r.SaveRouteEvent(ctx, reuse))
		require.NoError(t, r.SaveRouteEvent(ctx, created))

		all, err := r.ListRouteEvents(ctx, model.TimeSpan{End: at.Add(time.Minute)})
		require.NoError(t, err)
		recent, err := r.ListRouteEvents(ctx, model.TimeSpan{Start: at.Add(-time.Hour), End: at.Add(time.Minute)})
		require.NoError(t, err)

		require.Len(t, all, 2)
		assert.Equal(t, &model.RouteEvent{DirectionID: 2, Action: model.RouteReuseActive, TaskID: 5, BotName: "Claude", CacheWarm: true, CreatedAt: at.Add(-48 * time.Hour).UTC()}, all[0])
		require.Len(t, recent, 1)
		assert.Equal(t, model.RouteNewTask, recent[0].Action)
		assert.False(t, recent[0].CacheWarm)
	})
}

// TestWorklogRepoImplListWorkSessions covers:
// - when sessions have messages, returns the whole history before the span's end of each session with a message in the span, oldest first
// - when botmux stored a message Kowalski passed on after its mention lead, the start read keeps the mark
// - when a message is read, its text is cut to its start, a final or unsaid response kind ends the turn, and a botmux sender reads as a system message
func TestWorklogRepoImplListWorkSessions(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	span := model.TimeSpan{Start: day, End: day.Add(24 * time.Hour)}
	t.Run("when sessions have messages, returns the whole history before the span's end of each session with a message in the span, oldest first", func(t *testing.T) {
		db := newWorklogDB(t)
		storeWorkMessage(t, db, "active", "a2", model.SenderSession, "final", "done", day.Add(time.Hour))
		storeWorkMessage(t, db, "active", "a1", model.SenderHuman, "", "start", day.Add(-48*time.Hour))
		storeWorkMessage(t, db, "active", "a3", model.SenderHuman, "", "later", day.Add(30*time.Hour))
		storeWorkMessage(t, db, "idle", "i1", model.SenderHuman, "", "old", day.Add(-time.Hour))
		r := &repo_impl.WorklogRepoImpl{DB: db, WorklogDao: &dal.WorklogDao{}}

		sessions, err := r.ListWorkSessions(ctx, span)

		require.NoError(t, err)
		assert.Equal(t, []string{"active"}, keysOf(sessions))
		ids := []string{}
		for _, message := range sessions["active"] {
			ids = append(ids, message.ID)
		}
		assert.Equal(t, []string{"a1", "a2"}, ids)
	})
	t.Run("when botmux stored a message Kowalski passed on after its mention lead, the start read keeps the mark", func(t *testing.T) {
		db := newWorklogDB(t)
		relayed := "[来自 Kowalski 的 @mention]\n@Codex - DeepSeek " + model.SendUserReply.Message("【用户在原话题要求】原话：「按照最终的 100% 切流评估容量」")
		storeWorkMessage(t, db, "s1", "m1", model.SenderBot, "", relayed, day.Add(time.Minute))
		r := &repo_impl.WorklogRepoImpl{DB: db, WorklogDao: &dal.WorklogDao{}}

		sessions, err := r.ListWorkSessions(ctx, span)

		require.NoError(t, err)
		require.Len(t, sessions["s1"], 1)
		kind, marked := model.SendKindOf(sessions["s1"][0].Text)
		assert.True(t, marked)
		assert.Equal(t, model.SendUserReply, kind)
	})
	t.Run("when a message is read, its text is cut to its start, a final or unsaid response kind ends the turn, and a botmux sender reads as a system message", func(t *testing.T) {
		db := newWorklogDB(t)
		longReply := model.SendUserReply.Message(strings.Repeat("请按方案 B 继续，并补上回归测试和文档说明。", 10))
		storeWorkMessage(t, db, "s1", "m1", model.SenderBot, "", longReply, day.Add(time.Minute))
		storeWorkMessage(t, db, "s1", "m2", model.SenderSession, "progress", "working on it", day.Add(2*time.Minute))
		storeWorkMessage(t, db, "s1", "m3", model.SenderSession, "", "done", day.Add(3*time.Minute))
		storeWorkMessage(t, db, "s1", "m4", model.SenderSession, "final", "done again", day.Add(4*time.Minute))
		storeWorkMessage(t, db, "s1", "m5", dal.SystemSender, "", "scheduled", day.Add(5*time.Minute))
		r := &repo_impl.WorklogRepoImpl{DB: db, WorklogDao: &dal.WorklogDao{}}

		sessions, err := r.ListWorkSessions(ctx, span)

		require.NoError(t, err)
		messages := sessions["s1"]
		require.Len(t, messages, 5)
		assert.Equal(t, []rune(longReply)[:120], []rune(messages[0].Text))
		kind, marked := model.SendKindOf(messages[0].Text)
		assert.True(t, marked)
		assert.Equal(t, model.SendUserReply, kind)
		assert.True(t, messages[0].At.Equal(day.Add(time.Minute)))
		assert.False(t, messages[1].Final)
		assert.True(t, messages[2].Final)
		assert.True(t, messages[3].Final)
		assert.Equal(t, model.SenderSystem, messages[4].Sender)
		assert.False(t, messages[4].Final)
	})
}

func keysOf[V any](m map[string]V) []string {
	keys := []string{}
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}

// TestWorklogRepoImplCounts covers:
// - when grades are stored, CountGrades counts those given in the span by needs, whatever time zone they were stored in, and leaves out grades with no time
// - when bot messages carry marks, CountPostedSends counts only the bot messages of the requested kinds in the span
// - when botmux stored the marked bot messages after their mention lead, CountPostedSends counts them by the first mark, not one the message only quotes
// - when decision items are stored, ListDecisionItems returns the digests of the items of messages sent in the span
// - when notes calls are recorded, CountNotesUpdates counts the notes calls that went through on the range's days
// - when comments are resolved, CountResolvedComments counts those resolved in the span
func TestWorklogRepoImplCounts(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	span := model.TimeSpan{Start: day, End: day.Add(24 * time.Hour)}
	newRepo := func(t *testing.T) (*repo_impl.WorklogRepoImpl, *gorm.DB) {
		db := newWorklogDB(t)
		return &repo_impl.WorklogRepoImpl{DB: db, WorklogDao: &dal.WorklogDao{}}, db
	}
	t.Run("when grades are stored, CountGrades counts those given in the span by needs, whatever time zone they were stored in, and leaves out grades with no time", func(t *testing.T) {
		r, db := newRepo(t)
		tokyo := time.FixedZone("JST", 9*3600)
		grades := []*dal.Grade{
			{SessionID: "s1", MessageID: "in-utc", Needs: model.NeedsInfo, Rule: "r", Reason: "x", GmtCreated: day.Add(time.Hour)},
			// 2026-12-16 08:30 in Tokyo is 2026-12-15 23:30 UTC, before the span: only a comparison of times, not of the
			// stored text, leaves it out.
			{SessionID: "s1", MessageID: "before-in-tokyo", Needs: model.NeedsInfo, Rule: "r", Reason: "x", GmtCreated: time.Date(2026, 12, 16, 8, 30, 0, 0, tokyo)},
			// 2026-12-17 07:00 in Tokyo is 2026-12-16 22:00 UTC, in the span.
			{SessionID: "s1", MessageID: "in-tokyo", Needs: model.NeedsDecide, Rule: "r", Reason: "x", GmtCreated: time.Date(2026, 12, 17, 7, 0, 0, 0, tokyo)},
			{SessionID: "s1", MessageID: "after", Needs: model.NeedsInfo, Rule: "r", Reason: "x", GmtCreated: day.Add(25 * time.Hour)},
		}
		require.NoError(t, db.Create(&grades).Error)
		require.NoError(t, db.Exec("INSERT INTO grades (session_id, message_id, needs, rule, reason) VALUES ('s1', 'no-time', 'info', 'r', 'x')").Error)

		counts, err := r.CountGrades(ctx, span)

		require.NoError(t, err)
		assert.Equal(t, map[string]int{model.NeedsInfo: 1, model.NeedsDecide: 1}, counts)
	})
	t.Run("when bot messages carry marks, CountPostedSends counts only the bot messages of the requested kinds in the span", func(t *testing.T) {
		r, db := newRepo(t)
		storeWorkMessage(t, db, "s1", "a1", model.SenderBot, "", model.SendAnswer.Message("用方案 A"), day.Add(time.Hour))
		storeWorkMessage(t, db, "s1", "a2", model.SenderBot, "", model.SendAnswer.Message("用方案 B"), day.Add(2*time.Hour))
		storeWorkMessage(t, db, "s1", "p1", model.SenderBot, "", model.SendPushback.Message("补测试"), day.Add(3*time.Hour))
		storeWorkMessage(t, db, "s1", "u1", model.SenderBot, "", model.SendUserReply.Message("好的"), day.Add(4*time.Hour))
		storeWorkMessage(t, db, "s1", "h1", model.SenderHuman, "", model.SendAnswer.Message("我自己写的"), day.Add(5*time.Hour))
		storeWorkMessage(t, db, "s1", "old", model.SenderBot, "", model.SendAnswer.Message("昨天的"), day.Add(-time.Hour))

		counts, err := r.CountPostedSends(ctx, span, model.SendAnswer, model.SendPushback)

		require.NoError(t, err)
		assert.Equal(t, map[model.SendKind]int{model.SendAnswer: 2, model.SendPushback: 1}, counts)
	})
	t.Run("when botmux stored the marked bot messages after their mention lead, CountPostedSends counts them by the first mark, not one the message only quotes", func(t *testing.T) {
		r, db := newRepo(t)
		const lead = "[来自 Kowalski 的 @mention]\n@Claude "
		storeWorkMessage(t, db, "s1", "a1", model.SenderBot, "", lead+model.SendAnswer.Message("按笔记用方案 A"), day.Add(time.Hour))
		storeWorkMessage(t, db, "s1", "p1", model.SenderBot, "", "@Antigravity "+model.SendPushback.Message("第 2 项缺对比"), day.Add(2*time.Hour))
		storeWorkMessage(t, db, "s1", "p2", model.SenderBot, "", lead+model.SendPushback.Message("补上风险对比"), day.Add(3*time.Hour))
		storeWorkMessage(t, db, "s1", "t1", model.SenderBot, "", lead+"【Kowalski 托管任务】接手前先读"+model.SendAnswer.Mark(), day.Add(4*time.Hour))
		storeWorkMessage(t, db, "s1", "far", model.SenderBot, "", lead+strings.Repeat("长", 130)+model.SendAnswer.Mark(), day.Add(5*time.Hour))

		counts, err := r.CountPostedSends(ctx, span, model.SendAnswer, model.SendPushback)

		require.NoError(t, err)
		assert.Equal(t, map[model.SendKind]int{model.SendAnswer: 1, model.SendPushback: 2}, counts)
	})
	t.Run("when decision items are stored, ListDecisionItems returns the digests of the items of messages sent in the span", func(t *testing.T) {
		r, db := newRepo(t)
		sent := day.Add(2 * time.Hour)
		items := []*dal.DecisionItem{
			{SessionID: "s1", MessageID: "urgent", Needs: "decide", MessageAt: day.Add(time.Hour), Status: model.DecisionItemHandled, Urgent: true, UrgentMessageSentAt: sent},
			{SessionID: "s1", MessageID: "quiet", Needs: "review", MessageAt: day.Add(3 * time.Hour), Status: model.DecisionItemPending, Urgent: true},
			{SessionID: "s1", MessageID: "old", Needs: "decide", MessageAt: day.Add(-time.Hour), Status: model.DecisionItemHandled},
		}
		require.NoError(t, db.Create(&items).Error)
		require.NoError(t, db.Create(&dal.DecisionSummary{SessionID: "s1", MessageID: "quiet", Title: "t", Options: []dal.DecisionOption{}, GmtCreated: day}).Error)

		digests, err := r.ListDecisionItems(ctx, span)

		require.NoError(t, err)
		assert.ElementsMatch(t, []*model.DecisionItemDigest{
			{Status: model.DecisionItemHandled, Urgent: true, UrgentSent: true},
			{Status: model.DecisionItemPending, Urgent: true, Summarized: true},
		}, digests)
	})
	t.Run("when notes calls are recorded, CountNotesUpdates counts the notes calls that went through on the range's days", func(t *testing.T) {
		r, db := newRepo(t)
		calls := []*dal.KowalskiLLMCall{
			{CalledAt: day, Day: "2026-12-15", Purpose: string(model.LLMPurposeNotes), OK: true},
			{CalledAt: day, Day: "2026-12-16", Purpose: string(model.LLMPurposeNotes), OK: true},
			{CalledAt: day, Day: "2026-12-16", Purpose: string(model.LLMPurposeNotes), OK: false},
			{CalledAt: day, Day: "2026-12-16", Purpose: string(model.LLMPurposeTriage), OK: true},
			{CalledAt: day, Day: "2026-12-17", Purpose: string(model.LLMPurposeNotes), OK: true},
		}
		require.NoError(t, db.Create(&calls).Error)

		oneDay, err := r.CountNotesUpdates(ctx, &model.WorklogRange{FirstDay: "2026-12-16", LastDay: "2026-12-16", Location: time.UTC})
		require.NoError(t, err)
		allDays, err := r.CountNotesUpdates(ctx, &model.WorklogRange{LastDay: "2026-12-16", Location: time.UTC})
		require.NoError(t, err)

		assert.Equal(t, 1, oneDay)
		assert.Equal(t, 2, allDays)
	})
	t.Run("when comments are resolved, CountResolvedComments counts those resolved in the span", func(t *testing.T) {
		r, db := newRepo(t)
		comments := []*dal.NoteComment{
			{DirectionID: 1, Source: "dashboard", Body: "a", Status: string(model.NoteCommentResolved), GmtCreated: day, GmtResolved: day.Add(time.Hour)},
			{DirectionID: 1, Source: "dashboard", Body: "b", Status: string(model.NoteCommentResolved), GmtCreated: day, GmtResolved: day.Add(-time.Hour)},
			{DirectionID: 1, Source: "dashboard", Body: "c", Status: string(model.NoteCommentOpen), GmtCreated: day.Add(time.Hour)},
		}
		require.NoError(t, db.Create(&comments).Error)

		count, err := r.CountResolvedComments(ctx, span)

		require.NoError(t, err)
		assert.Equal(t, 1, count)
	})
}
