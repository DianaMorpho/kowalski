package model

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func boardIDs(board *model.SessionBoard) []string {
	return xslices.Map(board.Entries, func(entry *model.SessionBoardEntry) string { return entry.ID })
}

// TestSessionState covers:
// - when botmux says the session is closed or its task is closed, returns closed
// - when its task needs the user, returns needs_you
// - when its task is working, returns working
// - when its task delivered, is idle or unfinished, returns idle
func TestSessionState(t *testing.T) {
	t.Run("when botmux says the session is closed or its task is closed, returns closed", func(t *testing.T) {
		assert.Equal(t, model.SessionClosed, (&model.Session{Closed: true}).State())
		assert.Equal(t, model.SessionClosed, (&model.Session{Task: model.Task{Kind: "closed"}}).State())
	})
	t.Run("when its task needs the user, returns needs_you", func(t *testing.T) {
		assert.Equal(t, model.SessionNeedsYou, (&model.Session{Task: model.Task{Kind: "needs_you"}}).State())
	})
	t.Run("when its task is working, returns working", func(t *testing.T) {
		assert.Equal(t, model.SessionWorking, (&model.Session{Task: model.Task{Kind: "working"}}).State())
	})
	t.Run("when its task delivered, is idle or unfinished, returns idle", func(t *testing.T) {
		for _, kind := range []string{"delivered", "idle", "unfinished", ""} {
			assert.Equal(t, model.SessionIdle, (&model.Session{Task: model.Task{Kind: kind}}).State(), kind)
		}
	})
}

// TestNewSessionBoard covers:
// - when botmux lists sessions, shows them with their direction, pending and urgent counts, and the title Kowalski read first
// - when botmux does not list a session that is in a direction or has pending items, shows it as unknown
// - when botmux does not list a session nothing tracks, leaves it out
// - when botmux could not list the sessions, shows every session Kowalski knows as unknown and keeps the error
// - when sessions are closed, puts them last, newest activity first otherwise
func TestNewSessionBoard(t *testing.T) {
	direction := &model.Direction{Name: "proj", SessionIDs: []string{"s1", "s3"}}
	pending := []*model.DecisionItem{{SessionID: "s1", Urgent: true}, {SessionID: "s1"}, {SessionID: "s4"}}
	known := []*model.KnownSession{{ID: "s1", Title: "read title"}, {ID: "s3", Title: "gone"}, {ID: "s4"}, {ID: "s5"}}

	t.Run("when botmux lists sessions, shows them with their direction, pending and urgent counts, and the title Kowalski read first", func(t *testing.T) {
		board := model.NewSessionBoard(&model.SessionBoardSources{
			Sessions:     []*model.Session{{ID: "s1", Title: "botmux title"}, {ID: "s2", Title: "fresh"}},
			Known:        known,
			Directions:   []*model.Direction{direction},
			PendingItems: pending,
		})

		first := board.Entries[0]
		assert.Equal(t, "read title", first.Title)
		assert.Equal(t, "proj", first.Direction.Name)
		assert.Equal(t, 2, first.PendingItems)
		assert.Equal(t, 1, first.UrgentItems)
		assert.Equal(t, "fresh", board.Entries[1].Title)
	})
	t.Run("when botmux does not list a session that is in a direction or has pending items, shows it as unknown", func(t *testing.T) {
		board := model.NewSessionBoard(&model.SessionBoardSources{
			Sessions:     []*model.Session{{ID: "s1"}},
			Known:        known,
			Directions:   []*model.Direction{direction},
			PendingItems: pending,
		})

		assert.ElementsMatch(t, []string{"s1", "s3", "s4"}, boardIDs(board))
		entry, _ := xslices.Find(board.Entries, func(entry *model.SessionBoardEntry) bool { return entry.ID == "s3" })
		assert.Equal(t, model.SessionUnknown, entry.State())
	})
	t.Run("when botmux does not list a session nothing tracks, leaves it out", func(t *testing.T) {
		board := model.NewSessionBoard(&model.SessionBoardSources{Known: known})

		assert.NotContains(t, boardIDs(board), "s5")
	})
	t.Run("when botmux could not list the sessions, shows every session Kowalski knows as unknown and keeps the error", func(t *testing.T) {
		errObserve := errors.New("botmux down")

		board := model.NewSessionBoard(&model.SessionBoardSources{Known: known, SessionsErr: errObserve})

		assert.ElementsMatch(t, []string{"s1", "s3", "s4", "s5"}, boardIDs(board))
		assert.ErrorIs(t, board.SessionsErr, errObserve)
	})
	t.Run("when sessions are closed, puts them last, newest activity first otherwise", func(t *testing.T) {
		board := model.NewSessionBoard(&model.SessionBoardSources{Sessions: []*model.Session{
			{ID: "old", LastActivityAt: time.Unix(100, 0)},
			{ID: "closed", Closed: true, LastActivityAt: time.Unix(900, 0)},
			{ID: "new", LastActivityAt: time.Unix(500, 0)},
		}})

		assert.Equal(t, []string{"new", "old", "closed"}, boardIDs(board))
	})
}

// TestNewMessageWindow covers:
// - when there is no message to center on, picks the newest limit messages
// - when there is a message to center on, picks it with about as many before as after, limit in all
// - when the limit is not positive or too large, uses the default or the most
func TestNewMessageWindow(t *testing.T) {
	t.Run("when there is no message to center on, picks the newest limit messages", func(t *testing.T) {
		assert.Equal(t, &model.MessageWindow{SessionID: "s1", Before: 10}, model.NewMessageWindow("s1", "", 10))
	})
	t.Run("when there is a message to center on, picks it with about as many before as after, limit in all", func(t *testing.T) {
		assert.Equal(t, &model.MessageWindow{SessionID: "s1", AroundMessageID: "m1", Before: 4, After: 5}, model.NewMessageWindow("s1", "m1", 10))
	})
	t.Run("when the limit is not positive or too large, uses the default or the most", func(t *testing.T) {
		assert.Equal(t, 40, model.NewMessageWindow("s1", "", 0).Before)
		assert.Equal(t, 200, model.NewMessageWindow("s1", "", 5000).Before)
	})
}
