package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

var (
	tokenTrackingSince = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	tokenNow           = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	tokenActivity      = tokenNow.Add(-time.Minute)
)

func tokens(input, output, cacheRead, cacheCreate int64) model.TokenCounts {
	return model.TokenCounts{Input: input, Output: output, CacheRead: cacheRead, CacheCreate: cacheCreate}
}

func countedSession(spawnedAt time.Time, usage *model.SessionTokenUsage) *model.Session {
	return &model.Session{
		ID: "s1", BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", Title: "补单测", SpawnedAt: spawnedAt, LastActivityAt: tokenActivity, TokenUsage: usage,
	}
}

func storedSnapshot(name string, counts model.TokenCounts, turns int64) *model.SessionTokenSnapshot {
	return &model.SessionTokenSnapshot{
		SessionID: "s1", Model: name, Tokens: counts, Turns: turns, BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", Title: "补单测",
		LastRead: model.TokenRead{ActivityAt: tokenActivity}, CreatedAt: tokenTrackingSince, UpdatedAt: tokenTrackingSince,
	}
}

// TestTakeSessionTokens covers:
// - when Kowalski sees a session for the first time before it counted anything, records all it used as a baseline with its attribution, and keeps on the snapshot that it read the session at its activity
// - when Kowalski sees for the first time a session that began before counting started, records a baseline
// - when Kowalski sees for the first time a session that began after counting started, counts all it used as new
// - when the session used more, records the growth of each kind and of the turns, and keeps the new totals
// - when the counts shrank, as after /clear, records the new counts as new usage and never a negative delta
// - when nothing changed, records nothing and stores nothing
// - when only the title changed, stores the snapshot without a delta
// - when only the session's activity moved on, or it is at work now, stores the snapshot with the new read without a delta
// - when botmux gives no count per model and the session switched model, moves the totals to the new model and records only the growth
// - when botmux counts each model, records the growth of each, counts a new model from zero and keeps a model it no longer counts, all with the new read
// - when botmux counts nothing for the session, even one active since it was counted, changes nothing, so the session is read again
func TestTakeSessionTokens(t *testing.T) {
	attribution := model.SessionTokenAttribution{DirectionID: 3, IsKowalskiBot: true, IsManagedTask: true}

	t.Run("when Kowalski sees a session for the first time before it counted anything, records all it used as a baseline with its attribution, and keeps on the snapshot that it read the session at its activity", func(t *testing.T) {
		session := countedSession(tokenNow.Add(-time.Hour), &model.SessionTokenUsage{Model: "claude-opus-5-5", Totals: tokens(48, 14585, 2602513, 141810), Turns: 23})

		take := model.TakeSessionTokens(session, attribution, nil, time.Time{}, tokenNow)

		assert.True(t, take.Changed)
		require.Len(t, take.Deltas, 1)
		assert.Equal(t, &model.SessionTokenDelta{
			RecordedAt: tokenNow, SessionID: "s1", BotAppID: "cli_claude", BotName: "Claude", CLI: "claude-code", Model: "claude-opus-5-5",
			DirectionID: 3, IsKowalskiBot: true, IsManagedTask: true, IsBaseline: true, Tokens: tokens(48, 14585, 2602513, 141810), TurnsDelta: 23,
		}, take.Deltas[0])
		require.Len(t, take.Snapshots, 1)
		assert.Equal(t, &model.SessionTokenSnapshot{
			SessionID: "s1", Model: "claude-opus-5-5", Tokens: tokens(48, 14585, 2602513, 141810), Turns: 23, BotAppID: "cli_claude", BotName: "Claude",
			CLI: "claude-code", Title: "补单测", LastRead: model.TokenRead{ActivityAt: tokenActivity}, CreatedAt: tokenNow, UpdatedAt: tokenNow,
		}, take.Snapshots[0])
	})
	t.Run("when Kowalski sees for the first time a session that began before counting started, records a baseline", func(t *testing.T) {
		session := countedSession(tokenTrackingSince.Add(-24*time.Hour), &model.SessionTokenUsage{Model: "m", Totals: tokens(5_000_000, 1, 0, 0)})

		take := model.TakeSessionTokens(session, attribution, nil, tokenTrackingSince, tokenNow)

		require.Len(t, take.Deltas, 1)
		assert.True(t, take.Deltas[0].IsBaseline)
	})
	t.Run("when Kowalski sees for the first time a session that began after counting started, counts all it used as new", func(t *testing.T) {
		session := countedSession(tokenNow.Add(-time.Minute), &model.SessionTokenUsage{Model: "m", Totals: tokens(100, 10, 0, 0), Turns: 1})

		take := model.TakeSessionTokens(session, attribution, nil, tokenTrackingSince, tokenNow)

		require.Len(t, take.Deltas, 1)
		assert.False(t, take.Deltas[0].IsBaseline)
		assert.Equal(t, tokens(100, 10, 0, 0), take.Deltas[0].Tokens)
	})
	t.Run("when the session used more, records the growth of each kind and of the turns, and keeps the new totals", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "m", Totals: tokens(150, 30, 1000, 400), Turns: 5})
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(100, 10, 600, 400), 3)}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		assert.True(t, take.Changed)
		require.Len(t, take.Deltas, 1)
		assert.Equal(t, tokens(50, 20, 400, 0), take.Deltas[0].Tokens)
		assert.Equal(t, int64(2), take.Deltas[0].TurnsDelta)
		assert.False(t, take.Deltas[0].IsBaseline)
		require.Len(t, take.Snapshots, 1)
		assert.Equal(t, tokens(150, 30, 1000, 400), take.Snapshots[0].Tokens)
		assert.Equal(t, int64(5), take.Snapshots[0].Turns)
		assert.Equal(t, tokenTrackingSince, take.Snapshots[0].CreatedAt)
		assert.Equal(t, tokenNow, take.Snapshots[0].UpdatedAt)
	})
	t.Run("when the counts shrank, as after /clear, records the new counts as new usage and never a negative delta", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "m", Totals: tokens(20, 5, 300, 900), Turns: 1})
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(100, 10, 600, 400), 3)}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		require.Len(t, take.Deltas, 1)
		assert.Equal(t, tokens(20, 5, 300, 900), take.Deltas[0].Tokens)
		assert.Equal(t, int64(1), take.Deltas[0].TurnsDelta)
		assert.Equal(t, tokens(20, 5, 300, 900), take.Snapshots[0].Tokens)
	})
	t.Run("when nothing changed, records nothing and stores nothing", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "m", Totals: tokens(100, 10, 600, 400), Turns: 3})
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(100, 10, 600, 400), 3)}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		assert.False(t, take.Changed)
		assert.Empty(t, take.Deltas)
	})
	t.Run("when only the title changed, stores the snapshot without a delta", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "m", Totals: tokens(100, 10, 600, 400), Turns: 3})
		session.Title = "补单测（第二轮）"
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(100, 10, 600, 400), 3)}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		assert.True(t, take.Changed)
		assert.Empty(t, take.Deltas)
		assert.Equal(t, "补单测（第二轮）", take.Snapshots[0].Title)
	})
	t.Run("when only the session's activity moved on, or it is at work now, stores the snapshot with the new read without a delta", func(t *testing.T) {
		moved := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "m", Totals: tokens(100, 10, 600, 400), Turns: 3})
		moved.LastActivityAt = tokenNow
		working := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "m", Totals: tokens(100, 10, 600, 400), Turns: 3})
		working.Task.Kind = "working"
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(100, 10, 600, 400), 3)}

		for session, read := range map[*model.Session]model.TokenRead{moved: {ActivityAt: tokenNow}, working: {ActivityAt: tokenActivity, Working: true}} {
			take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

			assert.True(t, take.Changed)
			assert.Empty(t, take.Deltas)
			require.Len(t, take.Snapshots, 1)
			assert.Equal(t, read, take.Snapshots[0].LastRead)
		}
	})
	t.Run("when botmux gives no count per model and the session switched model, moves the totals to the new model and records only the growth", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, &model.SessionTokenUsage{Model: "claude-sonnet-5-5", Totals: tokens(110, 20, 600, 400), Turns: 4})
		stored := []*model.SessionTokenSnapshot{storedSnapshot("claude-opus-5-5", tokens(100, 10, 600, 400), 3)}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		require.Len(t, take.Deltas, 1)
		assert.Equal(t, "claude-sonnet-5-5", take.Deltas[0].Model)
		assert.Equal(t, tokens(10, 10, 0, 0), take.Deltas[0].Tokens)
		require.Len(t, take.Snapshots, 1)
		assert.Equal(t, "claude-sonnet-5-5", take.Snapshots[0].Model)
		assert.Equal(t, int64(4), take.Snapshots[0].Turns)
	})
	t.Run("when botmux counts each model, records the growth of each, counts a new model from zero and keeps a model it no longer counts, all with the new read", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, &model.SessionTokenUsage{
			Model:  "gemini-pro",
			Totals: tokens(330, 33, 0, 0),
			Turns:  6,
			ByModel: []model.ModelTokens{
				{Model: "gemini-flash", Tokens: tokens(200, 20, 0, 0)},
				{Model: "gemini-pro", Tokens: tokens(130, 13, 0, 0)},
			},
		})
		stored := []*model.SessionTokenSnapshot{
			storedSnapshot("gemini-flash", tokens(150, 15, 0, 0), 4),
			storedSnapshot("gemini-old", tokens(9, 9, 0, 0), 0),
		}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		require.Len(t, take.Deltas, 2)
		assert.Equal(t, "gemini-flash", take.Deltas[0].Model)
		assert.Equal(t, tokens(50, 5, 0, 0), take.Deltas[0].Tokens)
		assert.Zero(t, take.Deltas[0].TurnsDelta)
		assert.Equal(t, "gemini-pro", take.Deltas[1].Model)
		assert.Equal(t, tokens(130, 13, 0, 0), take.Deltas[1].Tokens)
		assert.Equal(t, int64(2), take.Deltas[1].TurnsDelta)
		models := make(map[string]int64, len(take.Snapshots))
		for _, snapshot := range take.Snapshots {
			models[snapshot.Model] = snapshot.Turns
		}
		assert.Equal(t, map[string]int64{"gemini-flash": 0, "gemini-pro": 6, "gemini-old": 0}, models)
		session.Task.Kind = "working"
		for _, snapshot := range model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow).Snapshots {
			assert.Equal(t, model.TokenRead{ActivityAt: tokenActivity, Working: true}, snapshot.LastRead, snapshot.Model)
		}
	})
	t.Run("when botmux counts nothing for the session, even one active since it was counted, changes nothing, so the session is read again", func(t *testing.T) {
		session := countedSession(tokenTrackingSince, nil)
		session.LastActivityAt = tokenNow
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(1, 1, 1, 1), 1)}

		take := model.TakeSessionTokens(session, attribution, stored, tokenTrackingSince, tokenNow)

		assert.False(t, take.Changed)
		assert.Equal(t, stored, take.Snapshots)
		assert.Empty(t, take.Deltas)
		assert.True(t, session.NeedsTokenRead(model.LastTokenRead(take.Snapshots)))
	})
}

// TestSessionNeedsTokenRead covers:
// - when botmux observe counted the session's tokens, the session needs no read of its own
// - when the session closed without a count, it needs no read
// - when Kowalski never read the open session's tokens, it needs a read
// - when the open session was active since Kowalski last read its tokens, it needs a read
// - when the open session is at work, it needs a read, since botmux moves the activity only when a message comes in
// - when the open session was at work at the last read, it needs one more read for what it used after
// - when the open session was neither active since nor at work, it needs no read
// - when the session is read, the read keeps its activity and whether it is at work
// - when snapshots keep a read, the last read is theirs, and nil without snapshots
func TestSessionNeedsTokenRead(t *testing.T) {
	open := func() *model.Session { return &model.Session{ID: "s1", LastActivityAt: tokenActivity} }
	readAt := func(at time.Time, working bool) *model.TokenRead {
		return &model.TokenRead{ActivityAt: at, Working: working}
	}

	t.Run("when botmux observe counted the session's tokens, the session needs no read of its own", func(t *testing.T) {
		session := open()
		session.TokenUsage = &model.SessionTokenUsage{Model: "m"}

		assert.False(t, session.NeedsTokenRead(nil))
	})
	t.Run("when the session closed without a count, it needs no read", func(t *testing.T) {
		session := open()
		session.Closed = true

		assert.False(t, session.NeedsTokenRead(nil))
	})
	t.Run("when Kowalski never read the open session's tokens, it needs a read", func(t *testing.T) {
		assert.True(t, open().NeedsTokenRead(nil))
	})
	t.Run("when the open session was active since Kowalski last read its tokens, it needs a read", func(t *testing.T) {
		assert.True(t, open().NeedsTokenRead(readAt(tokenActivity.Add(-time.Second), false)))
		assert.True(t, open().NeedsTokenRead(readAt(time.Time{}, false)))
	})
	t.Run("when the open session is at work, it needs a read, since botmux moves the activity only when a message comes in", func(t *testing.T) {
		session := open()
		session.Task.Kind = "working"

		assert.True(t, session.NeedsTokenRead(readAt(tokenActivity, false)))
	})
	t.Run("when the open session was at work at the last read, it needs one more read for what it used after", func(t *testing.T) {
		assert.True(t, open().NeedsTokenRead(readAt(tokenActivity, true)))
	})
	t.Run("when the open session was neither active since nor at work, it needs no read", func(t *testing.T) {
		assert.False(t, open().NeedsTokenRead(readAt(tokenActivity, false)))
	})
	t.Run("when the session is read, the read keeps its activity and whether it is at work", func(t *testing.T) {
		session := open()
		assert.Equal(t, model.TokenRead{ActivityAt: tokenActivity}, session.TokenRead())
		session.Task.Kind = "working"
		assert.Equal(t, model.TokenRead{ActivityAt: tokenActivity, Working: true}, session.TokenRead())
	})
	t.Run("when snapshots keep a read, the last read is theirs, and nil without snapshots", func(t *testing.T) {
		stored := []*model.SessionTokenSnapshot{storedSnapshot("m", tokens(1, 1, 1, 1), 1)}
		stored[0].LastRead.Working = true

		assert.Equal(t, readAt(tokenActivity, true), model.LastTokenRead(stored))
		assert.Nil(t, model.LastTokenRead(nil))
	})
}
