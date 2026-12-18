package facade

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

type fakeSessionRulesService struct {
	rules string
}

func (s *fakeSessionRulesService) ListCurrentSessionRules(ctx context.Context) string {
	return s.rules
}

const (
	claudeSessionStart        = `{"session_id":"s1","transcript_path":"/t/s1.jsonl","cwd":"/w","hook_event_name":"SessionStart","source":"startup"}`
	antigravityFirstModelCall = `{"conversationId":"c1","hookEventName":"PreInvocation","invocationNum":0,"initialNumSteps":1}`
	antigravityLaterModelCall = `{"conversationId":"c1","hookEventName":"PreInvocation","invocationNum":2,"initialNumSteps":1}`
	cursorSessionStart        = `{"conversation_id":"c1","generation_id":"","model":"auto","session_id":"c1","hook_event_name":"sessionStart","cursor_version":"2026.12.15","workspace_roots":["/w"],"user_email":null,"transcript_path":null,"is_background_agent":false,"composer_mode":"agent"}`
)

// TestSessionRulesFacadeGiveRules covers:
// - when a Claude Code session Kowalski manages starts, prints the rules as SessionStart context
// - when a Codex session Kowalski manages starts, answers like Claude Code
// - when Antigravity makes the first model call of a turn, injects the rules as a system message
// - when Antigravity makes a later model call of the turn, prints nothing
// - when a Cursor session Kowalski manages starts, prints the rules as additional_context
// - when Cursor runs Claude Code's SessionStart hook at its own sessionStart, the claude runtime prints nothing, so the session does not get the rules twice
// - when Kowalski does not manage the session, prints nothing
// - when the Antigravity input is not JSON, returns an error
// - when the runtime is unknown, returns ErrUnknownRuntime
func TestSessionRulesFacadeGiveRules(t *testing.T) {
	t.Run("when a Claude Code session Kowalski manages starts, prints the rules as SessionStart context", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		output, err := f.GiveRules(context.Background(), facade.RuntimeClaude, []byte(claudeSessionStart))

		require.NoError(t, err)
		assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"rules"}}`, output.Stdout)
		assert.Empty(t, output.Stderr)
		assert.Zero(t, output.ExitCode)
	})
	t.Run("when a Codex session Kowalski manages starts, answers like Claude Code", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}
		input := `{"session_id":"c1","transcript_path":null,"cwd":"/w","hook_event_name":"SessionStart","model":"gpt-5","source":"startup"}`

		output, err := f.GiveRules(context.Background(), facade.RuntimeCodex, []byte(input))

		require.NoError(t, err)
		assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"rules"}}`, output.Stdout)
	})
	t.Run("when Antigravity makes the first model call of a turn, injects the rules as a system message", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		output, err := f.GiveRules(context.Background(), facade.RuntimeAntigravity, []byte(antigravityFirstModelCall))

		require.NoError(t, err)
		assert.JSONEq(t, `{"injectSteps":[{"systemMessage":{"systemMessage":"rules"}}]}`, output.Stdout)
		assert.Empty(t, output.Stderr)
		assert.Zero(t, output.ExitCode)
	})
	t.Run("when Antigravity makes a later model call of the turn, prints nothing", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		output, err := f.GiveRules(context.Background(), facade.RuntimeAntigravity, []byte(antigravityLaterModelCall))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{}, output)
	})
	t.Run("when a Cursor session Kowalski manages starts, prints the rules as additional_context", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		output, err := f.GiveRules(context.Background(), facade.RuntimeCursor, []byte(cursorSessionStart))

		require.NoError(t, err)
		assert.JSONEq(t, `{"additional_context":"rules"}`, output.Stdout)
		assert.Empty(t, output.Stderr)
		assert.Zero(t, output.ExitCode)
	})
	t.Run("when Cursor runs Claude Code's SessionStart hook at its own sessionStart, the claude runtime prints nothing, so the session does not get the rules twice", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		output, err := f.GiveRules(context.Background(), facade.RuntimeClaude, []byte(cursorSessionStart))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{}, output)
	})
	t.Run("when Kowalski does not manage the session, prints nothing", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{}}

		claude, err := f.GiveRules(context.Background(), facade.RuntimeClaude, []byte(claudeSessionStart))
		require.NoError(t, err)
		antigravity, err := f.GiveRules(context.Background(), facade.RuntimeAntigravity, []byte(antigravityFirstModelCall))
		require.NoError(t, err)
		cursor, err := f.GiveRules(context.Background(), facade.RuntimeCursor, []byte(cursorSessionStart))

		require.NoError(t, err)
		assert.Equal(t, &facade.HookOutput{}, claude)
		assert.Equal(t, &facade.HookOutput{}, antigravity)
		assert.Equal(t, &facade.HookOutput{}, cursor)
	})
	t.Run("when the Antigravity input is not JSON, returns an error", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		_, err := f.GiveRules(context.Background(), facade.RuntimeAntigravity, []byte("nope"))

		assert.Error(t, err)
	})
	t.Run("when the runtime is unknown, returns ErrUnknownRuntime", func(t *testing.T) {
		f := &facade.SessionRulesFacade{SessionRulesService: &fakeSessionRulesService{rules: "rules"}}

		_, err := f.GiveRules(context.Background(), "kiro", []byte(claudeSessionStart))

		assert.ErrorIs(t, err, facade.ErrUnknownRuntime)
	})
}
