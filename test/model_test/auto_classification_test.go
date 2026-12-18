package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func newUnassignedMessage(id string, second int64) *model.Message {
	return &model.Message{SessionID: "u1", ID: id, Sender: model.SenderHuman, At: time.Unix(second, 0), Text: "text " + id}
}

// TestListUnassignedOpenSessions covers:
// - when a session is in a direction or closed, leaves it out and keeps the others in order
// - when another agent started a headless session, leaves it out and keeps the one the user started
func TestListUnassignedOpenSessions(t *testing.T) {
	t.Run("when another agent started a headless session, leaves it out and keeps the one the user started", func(t *testing.T) {
		sessions := []*model.Session{{ID: "agent", HeadlessID: "hl_1"}, {ID: "mine", HeadlessID: "hl_2", StartedInKowalski: true}}

		unassigned := model.ListUnassignedOpenSessions(sessions, nil)

		assert.Equal(t, []*model.Session{sessions[1]}, unassigned)
	})
	t.Run("when a session is in a direction or closed, leaves it out and keeps the others in order", func(t *testing.T) {
		direction, err := model.NewDirection("billing", "")
		require.NoError(t, err)
		direction.Assign("held")
		sessions := []*model.Session{{ID: "u2"}, {ID: "held"}, {ID: "closed", Closed: true}, {ID: "u1"}}

		unassigned := model.ListUnassignedOpenSessions(sessions, []*model.Direction{direction})

		assert.Equal(t, []*model.Session{sessions[0], sessions[3]}, unassigned)
	})
}

// TestUnassignedSessionIsBlank covers:
// - when the session has neither a title nor messages, returns true
// - when the title is only spaces and there are no messages, returns true
// - when the session has a title or messages, returns false
func TestUnassignedSessionIsBlank(t *testing.T) {
	t.Run("when the session has neither a title nor messages, returns true", func(t *testing.T) {
		assert.True(t, (&model.UnassignedSession{ID: "u1"}).IsBlank())
	})
	t.Run("when the title is only spaces and there are no messages, returns true", func(t *testing.T) {
		assert.True(t, (&model.UnassignedSession{ID: "u1", Title: " \n"}).IsBlank())
	})
	t.Run("when the session has a title or messages, returns false", func(t *testing.T) {
		assert.False(t, (&model.UnassignedSession{ID: "u1", Title: "billing"}).IsBlank())
		assert.False(t, (&model.UnassignedSession{ID: "u1", Messages: []*model.Message{newUnassignedMessage("h1", 1)}}).IsBlank())
	})
}

// TestUnassignedSessionHasNewsSince covers:
// - when the session was never tried, returns true
// - when the newest message is after the cursor, returns true
// - when the newest message is the one the cursor saw, returns false
// - when the session has no messages and was tried, returns false
func TestUnassignedSessionHasNewsSince(t *testing.T) {
	session := &model.UnassignedSession{ID: "u1", Messages: []*model.Message{newUnassignedMessage("h1", 1), newUnassignedMessage("h2", 2)}}

	t.Run("when the session was never tried, returns true", func(t *testing.T) {
		assert.True(t, session.HasNewsSince(nil))
	})
	t.Run("when the newest message is after the cursor, returns true", func(t *testing.T) {
		assert.True(t, session.HasNewsSince(&model.ClassifyCursor{SessionID: "u1", SeenUntil: session.Messages[0].Position()}))
	})
	t.Run("when the newest message is the one the cursor saw, returns false", func(t *testing.T) {
		assert.False(t, session.HasNewsSince(&model.ClassifyCursor{SessionID: "u1", SeenUntil: session.Messages[1].Position()}))
	})
	t.Run("when the session has no messages and was tried, returns false", func(t *testing.T) {
		assert.False(t, (&model.UnassignedSession{ID: "u1", Title: "billing"}).HasNewsSince(&model.ClassifyCursor{SessionID: "u1"}))
	})
}

// TestUnassignedSessionCursor covers:
// - when the session has messages, points at the newest one
// - when the session has no messages, points before every message
func TestUnassignedSessionCursor(t *testing.T) {
	t.Run("when the session has messages, points at the newest one", func(t *testing.T) {
		session := &model.UnassignedSession{ID: "u1", Messages: []*model.Message{newUnassignedMessage("h1", 1), newUnassignedMessage("h2", 2)}}

		cursor := session.Cursor()

		assert.Equal(t, "u1", cursor.SessionID)
		assert.Equal(t, session.Messages[1].Position(), cursor.SeenUntil)
		assert.False(t, cursor.TriedAt.IsZero())
	})
	t.Run("when the session has no messages, points before every message", func(t *testing.T) {
		cursor := (&model.UnassignedSession{ID: "u1", Title: "billing"}).Cursor()

		assert.Equal(t, model.MessagePosition{}, cursor.SeenUntil)
	})
}

// TestUnassignedSessionMessageLines covers:
// - when called, starts each line with the sender and cuts the text to 300 letters
func TestUnassignedSessionMessageLines(t *testing.T) {
	t.Run("when called, starts each line with the sender and cuts the text to 300 letters", func(t *testing.T) {
		long := newUnassignedMessage("m1", 2)
		long.Sender, long.Text = model.SenderSession, strings.Repeat("字", 301)
		session := &model.UnassignedSession{ID: "u1", Messages: []*model.Message{newUnassignedMessage("h1", 1), long}}

		lines := session.MessageLines()

		assert.Equal(t, []string{"[human] text h1", "[session] " + strings.Repeat("字", 300)}, lines)
	})
}

// TestDirectionMatchShouldAssign covers:
// - when the match names a direction with high confidence, returns true
// - when the confidence is low or no direction is named, returns false
func TestDirectionMatchShouldAssign(t *testing.T) {
	t.Run("when the match names a direction with high confidence, returns true", func(t *testing.T) {
		assert.True(t, (&model.DirectionMatch{DirectionName: "billing", Confidence: model.ConfidenceHigh}).ShouldAssign())
	})
	t.Run("when the confidence is low or no direction is named, returns false", func(t *testing.T) {
		assert.False(t, (&model.DirectionMatch{DirectionName: "billing", Confidence: model.ConfidenceLow}).ShouldAssign())
		assert.False(t, (&model.DirectionMatch{Confidence: model.ConfidenceHigh}).ShouldAssign())
	})
}
