package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestKowalskiHooks covers:
// - when the target is botmux, wakes kow run on replies, sends, thread replies and session exits, and records received messages in full
// - when the target is claude, gives the session rules and checks sends, with the claude runtime
// - when the target is codex, also records what each send sent, with the codex runtime
// - when the target is antigravity, gives the rules before each invocation and matches run_command, with the antigravity runtime
// - when the target is cursor, gives the rules at session start, checks and records sends of the Shell tool alone, with the cursor runtime
// - when the target is unknown, returns no hooks
func TestKowalskiHooks(t *testing.T) {
	t.Run("when the target is botmux, wakes kow run on replies, sends, thread replies and session exits, and records received messages in full", func(t *testing.T) {
		hooks := model.KowalskiHooks(model.HookTargetBotmux)

		require.Len(t, hooks, 6)
		wake := xslices.Filter(hooks, func(h *model.HookSpec) bool { return h.Args[0] == "wake" })
		assert.Equal(t, []string{"outbound.reply", "outbound.send", "thread.reply", "session.exit"},
			xslices.Map(wake, func(h *model.HookSpec) string { return h.Event }))
		assert.True(t, xslices.All(wake, func(h *model.HookSpec) bool { return !h.FullContent }))
		received := xslices.Filter(hooks, func(h *model.HookSpec) bool { return h.Args[0] == "record-received" })
		assert.Equal(t, []string{"topic.new", "thread.reply"}, xslices.Map(received, func(h *model.HookSpec) string { return h.Event }))
		assert.True(t, xslices.All(received, func(h *model.HookSpec) bool { return h.FullContent }))
		assert.True(t, xslices.All(hooks, func(h *model.HookSpec) bool {
			return h.Timeout == 3*time.Second && h.Matcher == "" && len(h.Args) == 1
		}))
	})
	t.Run("when the target is claude, gives the session rules and checks sends, with the claude runtime", func(t *testing.T) {
		assert.Equal(t, []*model.HookSpec{
			{Event: "SessionStart", Args: []string{"session-rules", "--runtime", "claude"}, Timeout: 10 * time.Second},
			{Event: "PreToolUse", Matcher: "Bash", Args: []string{"check-send", "--runtime", "claude"}, Timeout: 10 * time.Second},
		}, model.KowalskiHooks(model.HookTargetClaude))
	})
	t.Run("when the target is codex, also records what each send sent, with the codex runtime", func(t *testing.T) {
		assert.Equal(t, []*model.HookSpec{
			{Event: "SessionStart", Args: []string{"session-rules", "--runtime", "codex"}, Timeout: 10 * time.Second},
			{Event: "PreToolUse", Matcher: "Bash", Args: []string{"check-send", "--runtime", "codex"}, Timeout: 10 * time.Second},
			{Event: "PostToolUse", Matcher: "Bash", Args: []string{"record-send", "--runtime", "codex"}, Timeout: 10 * time.Second},
		}, model.KowalskiHooks(model.HookTargetCodex))
	})
	t.Run("when the target is antigravity, gives the rules before each invocation and matches run_command, with the antigravity runtime", func(t *testing.T) {
		assert.Equal(t, []*model.HookSpec{
			{Event: "PreInvocation", Args: []string{"session-rules", "--runtime", "antigravity"}, Timeout: 10 * time.Second},
			{Event: "PreToolUse", Matcher: "run_command", Args: []string{"check-send", "--runtime", "antigravity"}, Timeout: 10 * time.Second},
			{Event: "PostToolUse", Matcher: "run_command", Args: []string{"record-send", "--runtime", "antigravity"}, Timeout: 10 * time.Second},
		}, model.KowalskiHooks(model.HookTargetAntigravity))
	})
	t.Run("when the target is cursor, gives the rules at session start, checks and records sends of the Shell tool alone, with the cursor runtime", func(t *testing.T) {
		assert.Equal(t, []*model.HookSpec{
			{Event: "sessionStart", Args: []string{"session-rules", "--runtime", "cursor"}, Timeout: 10 * time.Second},
			{Event: "preToolUse", Matcher: "^Shell$", Args: []string{"check-send", "--runtime", "cursor"}, Timeout: 10 * time.Second},
			{Event: "postToolUse", Matcher: "^Shell$", Args: []string{"record-send", "--runtime", "cursor"}, Timeout: 10 * time.Second},
		}, model.KowalskiHooks(model.HookTargetCursor))
	})
	t.Run("when the target is unknown, returns no hooks", func(t *testing.T) {
		assert.Empty(t, model.KowalskiHooks("kiro"))
	})
}

// TestHookTarget covers:
// - when the target is antigravity, its binary is agy
// - when the target is cursor, its binary is cursor-agent
// - when the target is another CLI, its binary is its name
// - when the target is codex, it asks for trust, and no other target does
func TestHookTarget(t *testing.T) {
	t.Run("when the target is antigravity, its binary is agy", func(t *testing.T) {
		assert.Equal(t, "agy", model.HookTargetAntigravity.Binary())
	})
	t.Run("when the target is cursor, its binary is cursor-agent", func(t *testing.T) {
		assert.Equal(t, "cursor-agent", model.HookTargetCursor.Binary())
	})
	t.Run("when the target is another CLI, its binary is its name", func(t *testing.T) {
		assert.Equal(t, "botmux", model.HookTargetBotmux.Binary())
		assert.Equal(t, "claude", model.HookTargetClaude.Binary())
		assert.Equal(t, "codex", model.HookTargetCodex.Binary())
	})
	t.Run("when the target is codex, it asks for trust, and no other target does", func(t *testing.T) {
		assert.True(t, model.HookTargetCodex.AsksTrust())
		for _, target := range []model.HookTarget{model.HookTargetBotmux, model.HookTargetClaude, model.HookTargetAntigravity, model.HookTargetCursor} {
			assert.False(t, target.AsksTrust(), target)
		}
	})
}
