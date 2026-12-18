package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestSendNeedsCheck covers:
// - when every send declares decide, review, operate, track or info, passes
// - when a send declares nothing or another value, fails and returns those values
// - when there is no send, passes
// - when a send of a task asks the user to act without final, fails though every value is known
func TestSendNeedsCheck(t *testing.T) {
	t.Run("when every send declares decide, review, operate, track or info, passes", func(t *testing.T) {
		check := &model.SendNeedsCheck{Values: []string{"decide", "review", "operate", "track", "info"}}

		assert.True(t, check.Passed())
		assert.Empty(t, check.InvalidValues())
	})
	t.Run("when a send declares nothing or another value, fails and returns those values", func(t *testing.T) {
		check := &model.SendNeedsCheck{Values: []string{"info", "", "urgent", "later"}}

		assert.False(t, check.Passed())
		assert.Equal(t, []string{"", "urgent", "later"}, check.InvalidValues())
	})
	t.Run("when there is no send, passes", func(t *testing.T) {
		assert.True(t, (&model.SendNeedsCheck{}).Passed())
	})
	t.Run("when a send of a task asks the user to act without final, fails though every value is known", func(t *testing.T) {
		check := &model.SendNeedsCheck{Values: []string{"decide"}, AsksUserWithoutFinal: true}

		assert.True(t, check.NeedsPassed())
		assert.False(t, check.Passed())
	})
}

// TestSessionMessageAsksUserWithoutFinal covers:
// - when a send asks the user to decide, review, operate or track as progress, auxiliary or with no kind said, it asks without final
// - when a send asks the user as final, or only informs, or declares nothing, it does not
func TestSessionMessageAsksUserWithoutFinal(t *testing.T) {
	t.Run("when a send asks the user to decide, review, operate or track as progress, auxiliary or with no kind said, it asks without final", func(t *testing.T) {
		for _, needs := range model.DecisionItemNeeds() {
			for _, kind := range []string{"progress", "auxiliary", ""} {
				assert.True(t, (&model.SessionMessage{Needs: needs, ResponseKind: kind}).AsksUserWithoutFinal(), needs+"/"+kind)
			}
		}
	})
	t.Run("when a send asks the user as final, or only informs, or declares nothing, it does not", func(t *testing.T) {
		assert.False(t, (&model.SessionMessage{Needs: model.NeedsDecide, ResponseKind: "final"}).AsksUserWithoutFinal())
		assert.False(t, (&model.SessionMessage{Needs: model.NeedsInfo, ResponseKind: "progress"}).AsksUserWithoutFinal())
		assert.False(t, (&model.SessionMessage{ResponseKind: "progress"}).AsksUserWithoutFinal())
	})
}
