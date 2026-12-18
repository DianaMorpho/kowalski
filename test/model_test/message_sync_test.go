package model

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestSessionSyncTotal covers:
// - when there are human, bot, session and system messages, adds them
func TestSessionSyncTotal(t *testing.T) {
	t.Run("when there are human, bot, session and system messages, adds them", func(t *testing.T) {
		s := &model.SessionSync{NewHuman: 2, NewBot: 5, NewSession: 3, NewSystem: 4}

		assert.Equal(t, 14, s.Total())
	})
}

// TestSyncReport covers:
// - when created, has empty lists and a copy of the unreachable bot app ids
// - when a session has new messages, adds it
// - when a session has no new messages, does not add it
// - when an error is added, keeps the session id and the error
func TestSyncReport(t *testing.T) {
	t.Run("when created, has empty lists and a copy of the unreachable bot app ids", func(t *testing.T) {
		unreachable := []string{"cli_a"}

		r := model.NewSyncReport(unreachable)
		unreachable[0] = "changed"

		assert.Equal(t, []*model.SessionSync{}, r.Sessions)
		assert.Equal(t, []*model.SessionSyncError{}, r.Errors)
		assert.Equal(t, []string{"cli_a"}, r.UnreachableBotAppIDs)
	})
	t.Run("when a session has new messages, adds it", func(t *testing.T) {
		r := model.NewSyncReport(nil)

		r.AddSession(&model.SessionSync{SessionID: "s1", NewHuman: 1})

		assert.Len(t, r.Sessions, 1)
	})
	t.Run("when a session has no new messages, does not add it", func(t *testing.T) {
		r := model.NewSyncReport(nil)

		r.AddSession(&model.SessionSync{SessionID: "s1"})

		assert.Empty(t, r.Sessions)
	})
	t.Run("when an error is added, keeps the session id and the error", func(t *testing.T) {
		r := model.NewSyncReport(nil)
		err := errors.New("boom")

		r.AddError("s1", err)

		assert.Equal(t, []*model.SessionSyncError{{SessionID: "s1", Err: err}}, r.Errors)
	})
}
