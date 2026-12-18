package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestHookSessionManagedByKowalski covers:
// - when the session runs in botmux, Kowalski manages it
// - when the session does not run in botmux, Kowalski does not manage it
func TestHookSessionManagedByKowalski(t *testing.T) {
	t.Run("when the session runs in botmux, Kowalski manages it", func(t *testing.T) {
		assert.True(t, model.HookSession{BotmuxSessionID: "session-1"}.ManagedByKowalski())
	})
	t.Run("when the session does not run in botmux, Kowalski does not manage it", func(t *testing.T) {
		assert.False(t, model.HookSession{}.ManagedByKowalski())
	})
}

// TestHookSessionRunsKowalskiBot covers:
// - when the session's bot is the Kowalski bot, the session is the Kowalski bot's
// - when the session's bot is another, or no Kowalski bot is configured, the session is not the Kowalski bot's
func TestHookSessionRunsKowalskiBot(t *testing.T) {
	t.Run("when the session's bot is the Kowalski bot, the session is the Kowalski bot's", func(t *testing.T) {
		assert.True(t, model.HookSession{BotmuxSessionID: "s1", BotAppID: "cli_kowalski"}.RunsKowalskiBot("cli_kowalski"))
	})
	t.Run("when the session's bot is another, or no Kowalski bot is configured, the session is not the Kowalski bot's", func(t *testing.T) {
		assert.False(t, model.HookSession{BotmuxSessionID: "s1", BotAppID: "cli_worker"}.RunsKowalskiBot("cli_kowalski"))
		assert.False(t, model.HookSession{BotmuxSessionID: "s1"}.RunsKowalskiBot(""))
	})
}
