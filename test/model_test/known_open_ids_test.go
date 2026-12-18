package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestKnownOpenIDs covers:
// - when the open id is one of the user's, IsUser returns true and IsBot returns false
// - when the open id is a bot's, IsBot returns true and IsUser returns false
// - when the open id is unknown, both return false
// - when the open ids are nil, both return false
func TestKnownOpenIDs(t *testing.T) {
	openIDs := &model.KnownOpenIDs{UserOpenIDs: []string{"ou_user1", "ou_user2"}, BotOpenIDs: []string{"ou_bot1"}}

	t.Run("when the open id is one of the user's, IsUser returns true and IsBot returns false", func(t *testing.T) {
		assert.True(t, openIDs.IsUser("ou_user2"))
		assert.False(t, openIDs.IsBot("ou_user2"))
	})
	t.Run("when the open id is a bot's, IsBot returns true and IsUser returns false", func(t *testing.T) {
		assert.True(t, openIDs.IsBot("ou_bot1"))
		assert.False(t, openIDs.IsUser("ou_bot1"))
	})
	t.Run("when the open id is unknown, both return false", func(t *testing.T) {
		assert.False(t, openIDs.IsUser("ou_other"))
		assert.False(t, openIDs.IsBot("ou_other"))
	})
	t.Run("when the open ids are nil, both return false", func(t *testing.T) {
		var missing *model.KnownOpenIDs

		assert.False(t, missing.IsUser("ou_user1"))
		assert.False(t, missing.IsBot("ou_bot1"))
	})
}
