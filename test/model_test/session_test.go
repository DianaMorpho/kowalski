package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestSessionRaisedHandAt covers:
// - when botmux says the session needs the user because it raised its hand, returns the time it raised it
// - when botmux says the session needs the user for another reason, returns zero
// - when the session does not need the user, returns zero
func TestSessionRaisedHandAt(t *testing.T) {
	at := time.UnixMilli(1700000050000)

	t.Run("when botmux says the session needs the user because it raised its hand, returns the time it raised it", func(t *testing.T) {
		s := &model.Session{Task: model.Task{Kind: model.TaskNeedsYou, Reason: model.TaskReasonAttention, At: at}}

		assert.True(t, s.RaisedHandAt().Equal(at))
	})
	t.Run("when botmux says the session needs the user for another reason, returns zero", func(t *testing.T) {
		s := &model.Session{Task: model.Task{Kind: model.TaskNeedsYou, Reason: "stalled", At: at}}

		assert.True(t, s.RaisedHandAt().IsZero())
	})
	t.Run("when the session does not need the user, returns zero", func(t *testing.T) {
		s := &model.Session{Task: model.Task{Kind: "delivered", At: at}}

		assert.True(t, s.RaisedHandAt().IsZero())
	})
}

// TestSessionIsAgentSubSession covers:
// - when the session is headless and the user did not start it from the dashboard, returns true
// - when the user started the headless session from the dashboard, returns false
// - when the session runs in a chat, returns false
func TestSessionIsAgentSubSession(t *testing.T) {
	t.Run("when the session is headless and the user did not start it from the dashboard, returns true", func(t *testing.T) {
		assert.True(t, (&model.Session{HeadlessID: "hl_1"}).IsAgentSubSession())
	})
	t.Run("when the user started the headless session from the dashboard, returns false", func(t *testing.T) {
		assert.False(t, (&model.Session{HeadlessID: "hl_1", StartedInKowalski: true}).IsAgentSubSession())
	})
	t.Run("when the session runs in a chat, returns false", func(t *testing.T) {
		assert.False(t, (&model.Session{ChatType: "group"}).IsAgentSubSession())
	})
}

// TestMarkStartedInKowalski covers:
// - when the user started some of the sessions, returns them marked and the others as they are, in order
// - when it marks a session, leaves the session it was given unmarked
func TestMarkStartedInKowalski(t *testing.T) {
	sessions := []*model.Session{{ID: "agent", HeadlessID: "hl_1"}, {ID: "mine", HeadlessID: "hl_2"}, {ID: "chat"}}

	marked := model.MarkStartedInKowalski(sessions, []string{"mine", "gone"})

	t.Run("when the user started some of the sessions, returns them marked and the others as they are, in order", func(t *testing.T) {
		require.Len(t, marked, 3)
		assert.Same(t, sessions[0], marked[0])
		assert.Equal(t, &model.Session{ID: "mine", HeadlessID: "hl_2", StartedInKowalski: true}, marked[1])
		assert.Same(t, sessions[2], marked[2])
	})
	t.Run("when it marks a session, leaves the session it was given unmarked", func(t *testing.T) {
		assert.False(t, sessions[1].StartedInKowalski)
	})
}
