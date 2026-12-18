package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestIsNeeds covers:
// - when the value is decide, review, operate, track or info, returns true
// - when the value is an old level, the old urgent or anything else, returns false
func TestIsNeeds(t *testing.T) {
	t.Run("when the value is decide, review, operate, track or info, returns true", func(t *testing.T) {
		for _, needs := range []string{"decide", "review", "operate", "track", "info"} {
			assert.True(t, model.IsNeeds(needs))
		}
	})
	t.Run("when the value is an old level, the old urgent or anything else, returns false", func(t *testing.T) {
		for _, needs := range []string{"", "P0", "P1", "P2", "urgent", "Decide"} {
			assert.False(t, model.IsNeeds(needs))
		}
	})
}

// TestMessagePositionCompare covers:
// - when the send times differ, orders by send time
// - when the send times are equal, orders by session id, then by message id
// - when everything is equal, returns 0
func TestMessagePositionCompare(t *testing.T) {
	position := func(second int64, sessionID, messageID string) model.MessagePosition {
		return model.MessagePosition{At: time.Unix(second, 0), SessionID: sessionID, MessageID: messageID}
	}

	t.Run("when the send times differ, orders by send time", func(t *testing.T) {
		assert.Equal(t, -1, position(1, "s9", "m9").Compare(position(2, "s1", "m1")))
		assert.Equal(t, 1, position(2, "s1", "m1").Compare(position(1, "s9", "m9")))
	})
	t.Run("when the send times are equal, orders by session id, then by message id", func(t *testing.T) {
		assert.Equal(t, -1, position(1, "s1", "m9").Compare(position(1, "s2", "m1")))
		assert.Equal(t, -1, position(1, "s1", "m1").Compare(position(1, "s1", "m2")))
		assert.Equal(t, 1, position(1, "s1", "m1").Compare(model.MessagePosition{At: time.Unix(1, 0)}))
	})
	t.Run("when everything is equal, returns 0", func(t *testing.T) {
		assert.Zero(t, position(1, "s1", "m1").Compare(position(1, "s1", "m1")))
	})
}
