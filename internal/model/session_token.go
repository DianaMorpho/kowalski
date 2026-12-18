package model

import (
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// ModelTokens is what one model of a session used since the session began.
type ModelTokens struct {
	Model  string
	Tokens TokenCounts
}

// SessionTokenUsage is what botmux counts a session used since it began.
type SessionTokenUsage struct {
	// Model is the model the session runs now.
	Model  string
	Totals TokenCounts
	Turns  int64
	// ByModel splits Totals by model; nil when botmux does not count each model on its own.
	ByModel []ModelTokens
}

// SessionTokenSnapshot is the last usage Kowalski stored for one model of a session. The session's turns are kept on
// the snapshot of the model it runs now, so the snapshots of a session add up to its turns.
type SessionTokenSnapshot struct {
	SessionID string
	Model     string
	Tokens    TokenCounts
	Turns     int64
	BotAppID  string
	BotName   string
	CLI       string
	Title     string
	// LastRead is the read of the session's tokens the snapshot was stored at; all snapshots of a session share it, and
	// it is zero on the snapshots a kow before it stored.
	LastRead  TokenRead
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TokenRead is what Kowalski saw of a session when it read the session's tokens.
type TokenRead struct {
	// ActivityAt is the session's last activity then, which botmux moves when a message comes in, not while the session
	// works.
	ActivityAt time.Time
	// Working says the session was at work then, so its tokens may have grown after the read.
	Working bool
}

func (r TokenRead) Equal(other TokenRead) bool {
	return r.ActivityAt.Equal(other.ActivityAt) && r.Working == other.Working
}

// TokenRead is the read of the session's tokens now.
func (s *Session) TokenRead() TokenRead {
	return TokenRead{ActivityAt: s.LastActivityAt, Working: s.State() == SessionWorking}
}

// NeedsTokenRead says whether botmux must be asked for the session's tokens on their own: botmux observe of all
// sessions counts them only for the closed ones. An open session needs a read when Kowalski never read its tokens
// (last is nil), when it was active since the last read, and when it is at work now or was at the last read, as its
// tokens grow while it works with no activity botmux records.
func (s *Session) NeedsTokenRead(last *TokenRead) bool {
	if s.TokenUsage != nil || s.Closed {
		return false
	}
	return last == nil || last.Working || s.State() == SessionWorking || s.LastActivityAt.After(last.ActivityAt)
}

// NeedsTokenReadAfterClose says whether a session that closed since its tokens were last read needs one more read, for
// what it used between that read and its end: some botmux versions count the tokens of no session in botmux observe
// of all sessions, the closed ones included. A closed session whose tokens were never read needs none.
func (s *Session) NeedsTokenReadAfterClose(last *TokenRead) bool {
	if s.TokenUsage != nil || !s.Closed || last == nil {
		return false
	}
	return last.Working || s.LastActivityAt.After(last.ActivityAt)
}

// SelectTokenReads picks the sessions whose tokens to read in one round, at most limit of those needsRead takes: the
// ones at work first, then the latest active.
func SelectTokenReads(sessions []*Session, needsRead func(session *Session) bool, limit int) []*Session {
	working, idle := xslices.Partition(xslices.Filter(sessions, needsRead), func(session *Session) bool { return session.State() == SessionWorking })
	latestActiveFirst := func(a, b *Session) int { return b.LastActivityAt.Compare(a.LastActivityAt) }
	slices.SortStableFunc(working, latestActiveFirst)
	slices.SortStableFunc(idle, latestActiveFirst)
	return xslices.Take(append(working, idle...), limit)
}

// LastTokenRead returns the read the snapshots of a session were stored at, nil when there are none.
func LastTokenRead(snapshots []*SessionTokenSnapshot) *TokenRead {
	if len(snapshots) == 0 {
		return nil
	}
	read := snapshots[0].LastRead
	return &read
}

// SessionTokenDelta is what a session used between two observations of botmux, or, as a baseline, all it used before
// Kowalski first saw it.
type SessionTokenDelta struct {
	RecordedAt    time.Time
	SessionID     string
	BotAppID      string
	BotName       string
	CLI           string
	Model         string
	DirectionID   int64
	IsKowalskiBot bool
	IsManagedTask bool
	// IsBaseline marks what a session used before Kowalski started counting, which no day's usage includes.
	IsBaseline bool
	Tokens     TokenCounts
	TurnsDelta int64
}

// SessionTokenAttribution is what a session's usage counts for when Kowalski records it.
type SessionTokenAttribution struct {
	DirectionID   int64
	IsKowalskiBot bool
	IsManagedTask bool
}

// SessionTokenTake is what one observation of a session changes: the snapshots that replace the session's stored ones,
// and the deltas to record. Changed is false when nothing needs storing.
type SessionTokenTake struct {
	Snapshots []*SessionTokenSnapshot
	Deltas    []*SessionTokenDelta
	Changed   bool
}

// TakeSessionTokens compares the usage botmux counts for the session now with the snapshots stored for it.
//
// A session Kowalski sees the first time records all it used as a baseline, which no day's usage includes, unless it
// began after Kowalski started counting at trackingSince; then all it used counts for now. A count below the stored
// one means the session's counter started anew, as /clear does, so the new count is all new usage, never a negative
// delta. Without a count per model, the session's totals move to the model it runs now. The snapshots keep the read, so
// a session neither active since nor at work needs no new one. Without a count, as botmux gives on the first read of an
// agy session, nothing changes, so the session is read again.
func TakeSessionTokens(session *Session, attribution SessionTokenAttribution, stored []*SessionTokenSnapshot, trackingSince, now time.Time) *SessionTokenTake {
	usage := session.TokenUsage
	if usage == nil {
		return &SessionTokenTake{Snapshots: stored}
	}
	read := session.TokenRead()
	firstSeen := len(stored) == 0
	baseline := firstSeen && (trackingSince.IsZero() || session.SpawnedAt.IsZero() || session.SpawnedAt.Before(trackingSince))
	createdAt := now
	if first, found := xslices.MinBy(stored, func(a, b *SessionTokenSnapshot) bool { return a.CreatedAt.Before(b.CreatedAt) }); found {
		createdAt = first.CreatedAt
	}
	take := &SessionTokenTake{}
	addDelta := func(model string, tokens TokenCounts, turns int64) {
		if tokens.IsZero() && turns == 0 {
			return
		}
		take.Deltas = append(take.Deltas, &SessionTokenDelta{
			RecordedAt:    now,
			SessionID:     session.ID,
			BotAppID:      session.BotAppID,
			BotName:       session.BotName,
			CLI:           session.CLI,
			Model:         model,
			DirectionID:   attribution.DirectionID,
			IsKowalskiBot: attribution.IsKowalskiBot,
			IsManagedTask: attribution.IsManagedTask,
			IsBaseline:    baseline,
			Tokens:        tokens,
			TurnsDelta:    turns,
		})
	}
	turns := counterDelta(usage.Turns, xslices.SumBy(stored, func(snapshot *SessionTokenSnapshot) int64 { return snapshot.Turns }))
	counts := usage.modelTokens()
	turnsModel := usage.turnsModel(counts)
	for _, modelTokens := range counts {
		before := sumTokens(stored)
		if usage.ByModel != nil {
			before = tokensOf(stored, modelTokens.Model)
		}
		modelTurns := int64(0)
		if modelTokens.Model == turnsModel {
			modelTurns = turns
		}
		addDelta(modelTokens.Model, tokenDelta(modelTokens.Tokens, before), modelTurns)
		take.Snapshots = append(take.Snapshots, &SessionTokenSnapshot{
			SessionID: session.ID,
			Model:     modelTokens.Model,
			Tokens:    modelTokens.Tokens,
			BotAppID:  session.BotAppID,
			BotName:   session.BotName,
			CLI:       session.CLI,
			Title:     session.Title,
			LastRead:  read,
			CreatedAt: createdAt,
			UpdatedAt: now,
		})
	}
	if usage.ByModel != nil {
		take.keepUnseenModels(stored, read)
	}
	take.keepTurns(turnsModel, usage.Turns)
	take.Changed = firstSeen || len(take.Deltas) > 0 || !sameSnapshots(stored, take.Snapshots)
	return take
}

// modelTokens lists the counts to compare: one per model when botmux counts each model, else the totals under the
// model the session runs now.
func (u *SessionTokenUsage) modelTokens() []ModelTokens {
	if u.ByModel != nil {
		return u.ByModel
	}
	return []ModelTokens{{Model: u.Model, Tokens: u.Totals}}
}

// turnsModel is the model whose snapshot keeps the session's turns: the one the session runs now, else the first one
// counted.
func (u *SessionTokenUsage) turnsModel(counts []ModelTokens) string {
	if len(counts) == 0 || slices.ContainsFunc(counts, func(count ModelTokens) bool { return count.Model == u.Model }) {
		return u.Model
	}
	return counts[0].Model
}

// keepUnseenModels keeps the snapshots of models botmux no longer counts for the session, so they count from where
// they were if they come back.
func (t *SessionTokenTake) keepUnseenModels(stored []*SessionTokenSnapshot, read TokenRead) {
	for _, snapshot := range stored {
		if slices.ContainsFunc(t.Snapshots, func(taken *SessionTokenSnapshot) bool { return taken.Model == snapshot.Model }) {
			continue
		}
		kept := *snapshot
		kept.Turns = 0
		kept.LastRead = read
		t.Snapshots = append(t.Snapshots, &kept)
	}
}

func (t *SessionTokenTake) keepTurns(model string, turns int64) {
	if snapshot, found := xslices.Find(t.Snapshots, func(snapshot *SessionTokenSnapshot) bool { return snapshot.Model == model }); found {
		snapshot.Turns = turns
	}
}

// tokenDelta is what counters that now show after counted since they showed before; counters that shrank started
// anew, so all of after is new.
func tokenDelta(after, before TokenCounts) TokenCounts {
	if after.ShrankFrom(before) {
		return after
	}
	return after.Sub(before)
}

func counterDelta(after, before int64) int64 {
	if after < before {
		return after
	}
	return after - before
}

func tokensOf(snapshots []*SessionTokenSnapshot, model string) TokenCounts {
	if snapshot, found := xslices.Find(snapshots, func(snapshot *SessionTokenSnapshot) bool { return snapshot.Model == model }); found {
		return snapshot.Tokens
	}
	return TokenCounts{}
}

func sumTokens(snapshots []*SessionTokenSnapshot) TokenCounts {
	sum := TokenCounts{}
	for _, snapshot := range snapshots {
		sum = sum.Add(snapshot.Tokens)
	}
	return sum
}

// sameSnapshots says whether storing taken would change nothing but the time of the snapshots.
func sameSnapshots(stored, taken []*SessionTokenSnapshot) bool {
	return len(stored) == len(taken) && xslices.All(taken, func(b *SessionTokenSnapshot) bool {
		return slices.ContainsFunc(stored, func(a *SessionTokenSnapshot) bool {
			return a.Model == b.Model && a.Tokens == b.Tokens && a.Turns == b.Turns && a.BotName == b.BotName && a.Title == b.Title &&
				a.LastRead.Equal(b.LastRead)
		})
	})
}
