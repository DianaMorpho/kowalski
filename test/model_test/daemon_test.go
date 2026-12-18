package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestRunLogHealthy covers:
// - when the last round finished without errors and nothing came after it, returns true
// - when no round finished, returns false
// - when the last round has step errors, returns false
// - when lines came after the last round, returns false
func TestRunLogHealthy(t *testing.T) {
	const round = "14:42:26 newMessages=1 graded=1 took=1.3s"

	t.Run("when the last round finished without errors and nothing came after it, returns true", func(t *testing.T) {
		assert.True(t, (&model.RunLog{LastRound: round}).Healthy())
	})
	t.Run("when no round finished, returns false", func(t *testing.T) {
		assert.False(t, (&model.RunLog{}).Healthy())
	})
	t.Run("when the last round has step errors, returns false", func(t *testing.T) {
		assert.False(t, (&model.RunLog{LastRound: round, LastRoundErrors: []string{"sync: boom"}}).Healthy())
	})
	t.Run("when lines came after the last round, returns false", func(t *testing.T) {
		assert.False(t, (&model.RunLog{LastRound: round, Trailing: []string{"Error: database locked"}}).Healthy())
	})
}
