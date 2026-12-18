package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	// fakeClaudeWithUsageScript picks the first bot and reports the usage of the call as claude -p does.
	fakeClaudeWithUsageScript = `#!/bin/sh
cat > /dev/null
echo '{"is_error":false,"result":"","structured_output":{"bot":1,"reason":"擅长写代码"},"total_cost_usd":0.002,` +
		`"usage":{"input_tokens":100,"cache_creation_input_tokens":0,"cache_read_input_tokens":900,"output_tokens":20},` +
		`"modelUsage":{"claude-haiku-5-5":{"inputTokens":100,"outputTokens":20,"cacheReadInputTokens":900,"cacheCreationInputTokens":0,"costUSD":0.002}}}'
`
	// usageSessionsJSON is a worker session and a session of the Kowalski bot that started long before kow counted.
	usageSessionsJSON = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_claude","probe":{"status":"ok"},"sessions":[
{"identity":{"sessionId":"%[1]s","larkAppId":"cli_claude","chatId":"oc_other","chatType":"group","botName":"Claude"},
 "cli":{"id":"claude-code"},"liveness":"alive","closed":false,"lastActivityAt":1797000000000,"workingDirectory":"/work",
 "raw":{"title":"修延迟","spawnedAt":1790000000000,"tokenUsage":{"inputTokens":%[2]d,"outputTokens":%[3]d,"cacheReadTokens":%[4]d,"cacheCreateTokens":0,"model":"claude-opus-5-5","turns":%[5]d}}},
{"identity":{"sessionId":"22222222-3333-4444-5555-666666666666","larkAppId":"cli_kowalski","chatId":"oc_dm","chatType":"p2p","botName":"Kowalski"},
 "cli":{"id":"claude-code"},"liveness":"alive","closed":false,"lastActivityAt":1797000000000,"workingDirectory":"/work",
 "raw":{"title":"副手","spawnedAt":1790000000000,"tokenUsage":{"inputTokens":%[6]d,"outputTokens":0,"cacheReadTokens":0,"cacheCreateTokens":0,"model":"claude-haiku-5-5","turns":1}}}]}]}`
)

const (
	// openSessionJSON is a worker session botmux observe lists open and, as botmux does, without its tokens.
	openSessionJSON = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_claude","probe":{"status":"ok"},"sessions":[
{"identity":{"sessionId":"%[1]s","larkAppId":"cli_claude","chatId":"oc_other","chatType":"group","botName":"Claude"},
 "cli":{"id":"claude-code"},"liveness":"alive","closed":false,"lastActivityAt":%[2]d,"workingDirectory":"/work","task":{"kind":"delivered"},
 "raw":{"title":"修延迟","spawnedAt":1790000000000,"tokenUsage":null}}]}]}`
	// sessionTokensJSON is what botmux observe --session prints for the session: the session itself, with its tokens.
	sessionTokensJSON = `{"schemaVersion":1,"probe":{"status":"ok"},"identity":{"sessionId":"%[1]s"},"closed":false,"lastActivityAt":%[2]d,
 "raw":{"tokenUsage":{"inputTokens":%[3]d,"outputTokens":%[4]d,"cacheReadTokens":0,"cacheCreateTokens":0,"model":"claude-opus-5-5","turns":%[5]d}}}`
)

// observeOpenSession has botmux list the session open at its last activity, count its tokens when asked for it alone,
// and syncs, which must report no error.
func (c *taskCLI) observeOpenSession(lastActivityMs, input, output, turns int64) {
	c.t.Helper()
	require.NoError(c.t, os.WriteFile(filepath.Join(c.state, "session.json"), []byte(fmt.Sprintf(openSessionJSON, cliSessionID, lastActivityMs)), 0o600))
	tokens := fmt.Sprintf(sessionTokensJSON, cliSessionID, lastActivityMs, input, output, turns)
	require.NoError(c.t, os.WriteFile(filepath.Join(c.state, "session-"+cliSessionID+".json"), []byte(tokens), 0o600))
	var report struct {
		Errors []any `json:"errors"`
	}
	c.mustRunJSON(&report, "sync")
	require.Empty(c.t, report.Errors)
}

func (c *taskCLI) sessionReads() int {
	return strings.Count(c.file("calls.log"), "observe --session "+cliSessionID+" --include-raw")
}

// TestUsageCLIReadsOpenSessions counts an open session through kow with a fake botmux, each step on what the step before left:
// - when botmux observe lists an open session without its tokens, kow reads them for the session alone and keeps what it used before as a baseline
// - when the session was active since, kow reads it again and counts the growth for today
// - when the session was neither active since nor at work, kow does not read it again
func TestUsageCLIReadsOpenSessions(t *testing.T) {
	c := newTaskCLI(t)
	output, err := c.run(nil, "", "init")
	require.NoError(t, err, output)

	t.Run("when botmux observe lists an open session without its tokens, kow reads them for the session alone and keeps what it used before as a baseline", func(t *testing.T) {
		c.observeOpenSession(1797000000000, 5_000_000, 10_000, 300)

		var today, all facade.UsageView
		c.mustRunJSON(&today, "usage", "--window", "today", "--json")
		c.mustRunJSON(&all, "usage", "--window", "all", "--json")
		assert.Equal(t, 1, c.sessionReads())
		assert.Zero(t, today.Summary.Tokens.Total)
		assert.Equal(t, int64(5_010_000), all.Summary.Tokens.Total)
	})
	t.Run("when the session was active since, kow reads it again and counts the growth for today", func(t *testing.T) {
		c.observeOpenSession(1797000060000, 5_100_000, 12_000, 302)

		var today facade.UsageView
		c.mustRunJSON(&today, "usage", "--window", "today", "--json")
		assert.Equal(t, 2, c.sessionReads())
		assert.Equal(t, int64(102_000), today.Summary.Tokens.Total)
	})
	t.Run("when the session was neither active since nor at work, kow does not read it again", func(t *testing.T) {
		c.observeOpenSession(1797000060000, 9_999_999, 12_000, 302)

		assert.Equal(t, 2, c.sessionReads())
	})
}

// fakeAgyScript picks the first bot and reports the usage of the call as agy does, without the model it ran.
const fakeAgyScript = `#!/bin/sh
echo '{"conversation_id":"c1","status":"SUCCESS","response":"","duration_seconds":1,"num_turns":1,` +
	`"structured_output":{"bot":1,"reason":"擅长写代码"},` +
	`"usage":{"input_tokens":1000,"output_tokens":20,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":1020}}'
`

// TestUsageCLINamesTheCLIOfCallsWithoutModel covers:
// - when Kowalski asks agy without llm_model, kow usage lists the calls by model under agy and says that llm_model names their model
func TestUsageCLINamesTheCLIOfCallsWithoutModel(t *testing.T) {
	c := newTaskCLI(t)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(c.kow), "bin", "agy"), []byte(fakeAgyScript), 0o700))
	for _, args := range [][]string{{"init"}, {"dir", "add", "proj", "--desc", "美区延迟"}} {
		output, err := c.run(nil, "", args...)
		require.NoError(t, err, output)
	}
	output, err := c.run([]string{"KOWALSKI_LLM_CLI=agy"}, "", "task", "route", "给 sync 补单测", "--direction", "proj")
	require.NoError(t, err, output)

	output, err = c.run(nil, "", "usage", "--window", "today")

	require.NoError(t, err, output)
	assert.Contains(t, output, "agy (model not given)")
	assert.Contains(t, output, "llm_model")
	assert.NotContains(t, output, "(unknown model)")
}

func (c *taskCLI) observeSessions(workerInput, workerOutput, workerCacheRead, workerTurns, deputyInput int64) {
	c.t.Helper()
	data := fmt.Sprintf(usageSessionsJSON, cliSessionID, workerInput, workerOutput, workerCacheRead, workerTurns, deputyInput)
	require.NoError(c.t, os.WriteFile(filepath.Join(c.state, "session.json"), []byte(data), 0o600))
	output, err := c.run(nil, "", "sync")
	require.NoError(c.t, err, output)
}

// TestUsageCLI counts usage through kow with a fake botmux and a fake LLM, each step on what the step before left:
// - when kow first syncs sessions that ran for weeks, today's usage leaves their totals out
// - when the sessions used more and Kowalski asked its LLM to route a task, today counts the growth, the Kowalski bot's share and the route call as reported
// - when all is asked, the report adds the baselines and says so, with the tables by role, purpose, bot, model and direction
// - when the window is unknown, kow usage fails and names the windows
func TestUsageCLI(t *testing.T) {
	c := newTaskCLI(t)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(c.kow), "bin", "claude"), []byte(fakeClaudeWithUsageScript), 0o700))
	for _, args := range [][]string{{"init"}, {"dir", "add", "proj", "--desc", "美区延迟"}} {
		output, err := c.run(nil, "", args...)
		require.NoError(t, err, output)
	}

	t.Run("when kow first syncs sessions that ran for weeks, today's usage leaves their totals out", func(t *testing.T) {
		c.observeSessions(5_000_000, 10_000, 40_000_000, 300, 2_000_000)

		var view facade.UsageView
		c.mustRunJSON(&view, "usage", "--window", "today", "--json")

		assert.Zero(t, view.Summary.Tokens.Total)
		assert.Equal(t, "today", view.Window)
	})
	t.Run("when the sessions used more and Kowalski asked its LLM to route a task, today counts the growth, the Kowalski bot's share and the route call as reported", func(t *testing.T) {
		c.observeSessions(5_100_000, 12_000, 41_000_000, 302, 2_050_000)
		output, err := c.run(nil, "", "task", "route", "给 sync 补单测", "--direction", "proj")
		require.NoError(t, err, output)

		var view facade.UsageView
		c.mustRunJSON(&view, "usage", "--window", "today", "--json")

		assert.Equal(t, int64(100_000+2_000+1_000_000+50_000+1_020), view.Summary.Tokens.Total)
		route := view.ByDaemonPurpose[len(view.ByDaemonPurpose)-2]
		assert.Equal(t, "route", route.Purpose)
		assert.Equal(t, int64(1), route.Calls)
		assert.Equal(t, int64(1_020), route.Tokens.Total)
		assert.Zero(t, route.EstimatedTokens)
		roles := map[string]int64{}
		for _, role := range view.ByRole {
			roles[role.Role] = role.Tokens.Total
		}
		assert.Equal(t, map[string]int64{"daemon": 1_020, "kowalski_bot": 50_000, "worker": 1_102_000}, roles)
		// Opus 5.5: 100k input $0.4, 2k output $0.04, 1M cache reads $0.2. Haiku 5.5: the deputy's 50k input $0.005, and
		// the route call's 100 input, 20 output and 900 cache reads $0.000029 at the price table's rates, not the $0.002 claude reported.
		assert.InDelta(t, 0.4+0.04+0.2+0.005+0.000029, view.Summary.CostUSD, 1e-9)
		require.NotEmpty(t, view.TopSessions)
		assert.Equal(t, cliSessionID, view.TopSessions[0].SessionID)
		assert.Equal(t, "修延迟", view.TopSessions[0].Title)
	})
	t.Run("when all is asked, the report adds the baselines and says so, with the tables by role, purpose, bot, model and direction", func(t *testing.T) {
		output, err := c.run(nil, "", "usage", "--window", "all")

		require.NoError(t, err, output)
		for _, part := range []string{"Usage all", "baseline", "By role", "Kowalski daemon by purpose", "By bot", "By model", "By direction", "claude-opus-5-5", "Kowalski bot", "route", "on the machines whose kow node reports to it", "bots on machines without kow node are not counted"} {
			assert.Contains(t, output, part)
		}
	})
	t.Run("when the window is unknown, kow usage fails and names the windows", func(t *testing.T) {
		output, err := c.run(nil, "", "usage", "--window", "week")

		require.Error(t, err)
		assert.Contains(t, output, "today, 7d, month, 30d or all")
	})
}
