package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
)

type observedCall struct {
	call  *llm.Call
	scope llm.CallScope
}

type callLog struct {
	calls []observedCall
}

func (l *callLog) ObserveCall(ctx context.Context, call *llm.Call) {
	l.calls = append(l.calls, observedCall{call: call, scope: llm.CallScopeFrom(ctx)})
}

func (l *callLog) only(t *testing.T) *llm.Call {
	t.Helper()
	require.Len(t, l.calls, 1)
	return l.calls[0].call
}

func codexRunPrinting(stdout, answer string) llm.RunFunc {
	return func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
		return []byte(stdout), nil, os.WriteFile(flagValue(args, "--output-last-message"), []byte(answer), 0o600)
	}
}

func chatBodyWithUsage(content, model string, usage map[string]any) string {
	body, _ := json.Marshal(map[string]any{
		"model":   model,
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
		"usage":   usage,
	})
	return string(body)
}

// TestCallObserver covers:
// - when claude reports usage, tells the observer the tokens, the cost claude reported and the model that cost the most
// - when agy reports usage, counts the input it read from the cache apart from the rest, and takes the client's model
// - when agy reports an error with usage, tells the observer the usage and the failure
// - when codex prints turn.completed events, adds up their usage with the cached input apart, skipping other lines
// - when cursor reports usage, counts the input it read from and wrote to the cache apart from the rest, the reasoning within the output, and takes the client's model
// - when cursor reports an error with usage, tells the observer the usage and the failure
// - when openai answers with usage, counts the cached prompt tokens apart and takes the model of the answer
// - when the LLM reports no usage, estimates it from the prompt and the answer and marks it estimated
// - when the command fails without an envelope, estimates the input from the prompt and passes the failure
// - when the answer does not match out, tells the observer the call failed with the usage it reported
// - when the context has a call scope, the observer reads it
// - when a factory of New gets an observer, its client tells the observer about each call
func TestCallObserver(t *testing.T) {
	t.Run("when claude reports usage, tells the observer the tokens, the cost claude reported and the model that cost the most", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIClaude, Observer: log, Run: fixedRun(readFixture(t, "claude_success_usage.json"), "", nil)}

		_, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		call := log.only(t)
		assert.Equal(t, llm.CLIClaude, call.CLI)
		assert.Equal(t, "claude-haiku-5-5", call.Model)
		assert.Equal(t, llm.Usage{Model: "claude-haiku-5-5", InputTokens: 2, OutputTokens: 4, CacheReadTokens: 649, CacheCreateTokens: 3098, ReportedCostUSD: 0.00062829}, call.Usage)
		assert.NoError(t, call.Err)
	})
	t.Run("when agy reports usage, counts the input it read from the cache apart from the rest, and takes the client's model", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIAgy, Model: "gemini-4-neon", Observer: log, Run: fixedRun(readFixture(t, "agy_success_usage.json"), "", nil)}

		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}))

		call := log.only(t)
		assert.Equal(t, "gemini-4-neon", call.Model)
		assert.Equal(t, llm.Usage{InputTokens: 22083 - 17841, OutputTokens: 76, CacheReadTokens: 17841}, call.Usage)
	})
	t.Run("when agy reports an error with usage, tells the observer the usage and the failure", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIAgy, Observer: log, Run: fixedRun(readFixture(t, "agy_error_usage.json"), "", nil)}

		_, err := c.AskText(context.Background(), "p")

		require.ErrorIs(t, err, llm.ErrReportedFailure)
		call := log.only(t)
		assert.ErrorIs(t, call.Err, llm.ErrReportedFailure)
		assert.Equal(t, llm.Usage{InputTokens: 1000, CacheReadTokens: 200}, call.Usage)
	})
	t.Run("when cursor reports usage, counts the input it read from and wrote to the cache apart from the rest, the reasoning within the output, and takes the client's model", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLICursor, Model: "sonnet-4", Observer: log, Run: fixedRun(readFixture(t, "cursor_success_usage.json"), "", nil)}

		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}))

		call := log.only(t)
		assert.Equal(t, llm.CLICursor, call.CLI)
		assert.Equal(t, "sonnet-4", call.Model)
		assert.Equal(t, llm.Usage{InputTokens: 12383 - 6643 - 100, OutputTokens: 59, CacheReadTokens: 6643, CacheCreateTokens: 100}, call.Usage)
	})
	t.Run("when cursor reports an error with usage, tells the observer the usage and the failure", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLICursor, Observer: log, Run: fixedRun(readFixture(t, "cursor_error.json"), "", nil)}

		_, err := c.AskText(context.Background(), "p")

		require.ErrorIs(t, err, llm.ErrReportedFailure)
		call := log.only(t)
		assert.ErrorIs(t, call.Err, llm.ErrReportedFailure)
		assert.Equal(t, llm.Usage{InputTokens: 500, CacheReadTokens: 300}, call.Usage)
	})
	t.Run("when codex prints turn.completed events, adds up their usage with the cached input apart, skipping other lines", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLICodex, Model: "gpt-test", Observer: log, Run: codexRunPrinting(readFixture(t, "codex_events.jsonl"), "OK")}

		_, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		call := log.only(t)
		assert.Equal(t, "gpt-test", call.Model)
		assert.Equal(t, llm.Usage{InputTokens: 9640 - 7552 + 1000, OutputTokens: 121, CacheReadTokens: 7552}, call.Usage)
	})
	t.Run("when openai answers with usage, counts the cached prompt tokens apart and takes the model of the answer", func(t *testing.T) {
		usage := map[string]any{"prompt_tokens": 1500, "completion_tokens": 30, "prompt_tokens_details": map[string]any{"cached_tokens": 1024}}
		server, _ := chatServer(t, http.StatusOK, chatBodyWithUsage("ok", "gpt-test-2026", usage))
		log := &callLog{}
		c := &llm.OpenAIClient{BaseURL: server.URL, Model: "gpt-test", APIKeyEnv: "K", Getenv: fixedEnv(map[string]string{"K": "key"}), HTTPClient: server.Client(), Observer: log}

		_, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		call := log.only(t)
		assert.Equal(t, llm.CLIOpenAI, call.CLI)
		assert.Equal(t, "gpt-test-2026", call.Model)
		assert.Equal(t, llm.Usage{Model: "gpt-test-2026", InputTokens: 476, OutputTokens: 30, CacheReadTokens: 1024}, call.Usage)
	})
	t.Run("when the LLM reports no usage, estimates it from the prompt and the answer and marks it estimated", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIClaude, Model: "claude-opus-5-5", Observer: log, Run: fixedRun(readFixture(t, "success_text.json"), "", nil)}

		text, err := c.AskText(context.Background(), "abcdefgh")

		require.NoError(t, err)
		call := log.only(t)
		assert.Equal(t, "claude-opus-5-5", call.Model)
		assert.Equal(t, llm.EstimateUsage("abcdefgh", text), call.Usage)
		assert.True(t, call.Usage.Estimated)
		assert.Equal(t, int64(2), call.Usage.InputTokens)
	})
	t.Run("when the command fails without an envelope, estimates the input from the prompt and passes the failure", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIAgy, Observer: log, Run: fixedRun("", "boom", exitError(t))}

		_, err := c.AskText(context.Background(), "abcdefgh")

		require.ErrorIs(t, err, llm.ErrCommandFailed)
		call := log.only(t)
		assert.ErrorIs(t, call.Err, llm.ErrCommandFailed)
		assert.Equal(t, llm.Usage{InputTokens: 2, Estimated: true}, call.Usage)
		assert.GreaterOrEqual(t, call.Duration, time.Duration(0))
	})
	t.Run("when the answer does not match out, tells the observer the call failed with the usage it reported", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIClaude, Observer: log, Run: fixedRun(readFixture(t, "claude_success_usage.json"), "", nil)}

		err := c.Ask(context.Background(), "p", nil, &answer{})

		require.ErrorIs(t, err, llm.ErrBadAnswer)
		call := log.only(t)
		assert.ErrorIs(t, call.Err, llm.ErrBadAnswer)
		assert.Equal(t, int64(3098), call.Usage.CacheCreateTokens)
	})
	t.Run("when the context has a call scope, the observer reads it", func(t *testing.T) {
		log := &callLog{}
		c := &llm.Client{CLI: llm.CLIClaude, Observer: log, Run: fixedRun(readFixture(t, "claude_success_usage.json"), "", nil)}
		ctx := llm.WithCallScope(context.Background(), llm.CallScope{DirectionID: 7, SessionID: "s1"})

		_, err := c.AskText(ctx, "p")

		require.NoError(t, err)
		require.Len(t, log.calls, 1)
		assert.Equal(t, llm.CallScope{DirectionID: 7, SessionID: "s1"}, log.calls[0].scope)
		assert.Equal(t, llm.CallScope{}, llm.CallScopeFrom(context.Background()))
	})
	t.Run("when a factory of New gets an observer, its client tells the observer about each call", func(t *testing.T) {
		binDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "claude"), []byte("#!/bin/sh\n"), 0o755))
		t.Setenv("PATH", binDir)
		newAsker, err := llm.New(llm.Options{CLI: llm.CLIClaude})
		require.NoError(t, err)
		log := &callLog{}
		client := newAsker(time.Minute, log).(*llm.Client)
		client.Run = fixedRun(readFixture(t, "claude_success_usage.json"), "", nil)

		_, err = client.AskText(context.Background(), "p")

		require.NoError(t, err)
		assert.Len(t, log.calls, 1)
	})
}

// TestEstimateUsage covers:
// - when the text is English, counts a token for about four bytes, rounding up
// - when the text is Chinese, counts a token for about one and a half characters
// - when the text mixes both, adds the two
// - when the text is empty, counts no token
func TestEstimateUsage(t *testing.T) {
	t.Run("when the text is English, counts a token for about four bytes, rounding up", func(t *testing.T) {
		assert.Equal(t, int64(3), llm.EstimateUsage("hello world", "").InputTokens)
	})
	t.Run("when the text is Chinese, counts a token for about one and a half characters", func(t *testing.T) {
		assert.Equal(t, int64(4), llm.EstimateUsage("", "决策队列方向").OutputTokens)
	})
	t.Run("when the text mixes both, adds the two", func(t *testing.T) {
		assert.Equal(t, int64(3), llm.EstimateUsage("ok 决策队", "").InputTokens)
	})
	t.Run("when the text is empty, counts no token", func(t *testing.T) {
		assert.Equal(t, llm.Usage{Estimated: true}, llm.EstimateUsage("", ""))
	})
}
