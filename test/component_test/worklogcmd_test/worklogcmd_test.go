package worklogcmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/worklogcmd"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// writeScript writes an executable shell script and returns its path.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worklog")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700))
	return path
}

// TestSourceRead covers:
// - when the command prints entries, returns them as efforts after it read the days as JSON on stdin
// - when the command prints nothing, returns no effort
// - when an entry has no session, a day other than YYYY-MM-DD or a negative number, fails the whole read
// - when the command fails, returns an error with what it printed on stderr
// - when the command runs past the timeout, stops it and returns an error
// - when the command line names no program, returns an error and runs nothing
func TestSourceRead(t *testing.T) {
	ctx := context.Background()

	t.Run("when the command prints entries, returns them as efforts after it read the days as JSON on stdin", func(t *testing.T) {
		stdin := filepath.Join(t.TempDir(), "stdin.json")
		script := writeScript(t, "cat > '"+stdin+"'\n"+`printf '%s' '{"entries":[{"date":"2026-12-16","sessionId":" s1 ","userDurationMs":300000,"agentDurationMs":420000,"interactions":3,"workName":" Fix login "}]}'`+"\n")

		efforts, err := worklogcmd.NewSource(script).Read(ctx, "2026-12-10", "2026-12-16")

		require.NoError(t, err)
		require.Len(t, efforts, 1)
		assert.Equal(t, &model.ExternalEffort{
			Day:          "2026-12-16",
			SessionID:    "s1",
			EffortTotals: model.EffortTotals{User: 5 * time.Minute, Agent: 7 * time.Minute, Interactions: 3},
			WorkName:     "Fix login",
		}, efforts[0])
		data, err := os.ReadFile(stdin)
		require.NoError(t, err)
		assert.JSONEq(t, `{"from":"2026-12-10","to":"2026-12-16"}`, string(data))
	})
	t.Run("when the command prints nothing, returns no effort", func(t *testing.T) {
		efforts, err := worklogcmd.NewSource(writeScript(t, "cat > /dev/null\necho\n")).Read(ctx, "2026-12-16", "2026-12-16")

		require.NoError(t, err)
		assert.Empty(t, efforts)
	})
	t.Run("when an entry has no session, a day other than YYYY-MM-DD or a negative number, fails the whole read", func(t *testing.T) {
		good := `{"date":"2026-12-16","sessionId":"s1","agentDurationMs":1000}`
		for _, bad := range []string{
			`{"date":"2026-12-16","sessionId":" ","agentDurationMs":1000}`,
			`{"date":"16/12/2026","sessionId":"s2","agentDurationMs":1000}`,
			`{"date":"2026-12-16","sessionId":"s2","userDurationMs":-1}`,
			`{"date":"2026-12-16","sessionId":"s2","interactions":-2}`,
		} {
			script := writeScript(t, "cat > /dev/null\nprintf '%s' '{\"entries\":["+good+","+bad+"]}'\n")

			efforts, err := worklogcmd.NewSource(script).Read(ctx, "2026-12-16", "2026-12-16")

			assert.ErrorContains(t, err, "entry 2", bad)
			assert.Nil(t, efforts, bad)
		}
	})
	t.Run("when the command fails, returns an error with what it printed on stderr", func(t *testing.T) {
		script := writeScript(t, "cat > /dev/null\necho 'tracker down' >&2\nexit 3\n")

		_, err := worklogcmd.NewSource(script).Read(ctx, "2026-12-16", "2026-12-16")

		assert.ErrorContains(t, err, "exit status 3")
		assert.ErrorContains(t, err, "tracker down")
	})
	t.Run("when the command runs past the timeout, stops it and returns an error", func(t *testing.T) {
		source := worklogcmd.NewSource(writeScript(t, "sleep 10\n"))
		source.Timeout = 200 * time.Millisecond
		started := time.Now()

		_, err := source.Read(ctx, "2026-12-16", "2026-12-16")

		assert.ErrorContains(t, err, "did not finish within 200ms")
		assert.Less(t, time.Since(started), 5*time.Second)
	})
	t.Run("when the command line names no program, returns an error and runs nothing", func(t *testing.T) {
		_, err := worklogcmd.NewSource("   ").Read(ctx, "2026-12-16", "2026-12-16")

		assert.ErrorContains(t, err, "names no program")
	})
}

// TestSyncSync covers:
// - when the command prints a result, returns it after it read the mode and the worklog as JSON on stdin
// - when the command names no mode, the result keeps the mode it was asked for
// - when the command prints no JSON, fails or runs past the timeout, returns model.ErrWorklogSyncFailed
// - when the command line names no program, returns an error
func TestSyncSync(t *testing.T) {
	ctx := context.Background()
	worklog := json.RawMessage(`{"window":"today","totals":{"userDurationMs":60000}}`)

	t.Run("when the command prints a result, returns it after it read the mode and the worklog as JSON on stdin", func(t *testing.T) {
		stdin := filepath.Join(t.TempDir(), "stdin.json")
		script := writeScript(t, "cat > '"+stdin+"'\n"+`printf '%s' '{"ok":true,"mode":"apply","summary":"1 issue logged","items":[{"direction":"billing","externalRef":"PROJ-1","action":"update","detail":"+1h","status":"synced","error":""}]}'`+"\n")

		result, err := worklogcmd.NewSync(script).Sync(ctx, model.WorklogSyncApply, worklog)

		require.NoError(t, err)
		assert.Equal(t, &model.WorklogSyncResult{
			OK:      true,
			Mode:    model.WorklogSyncApply,
			Summary: "1 issue logged",
			Items:   []*model.WorklogSyncItem{{Direction: "billing", ExternalRef: "PROJ-1", Action: "update", Detail: "+1h", Status: "synced"}},
		}, result)
		data, err := os.ReadFile(stdin)
		require.NoError(t, err)
		assert.JSONEq(t, `{"mode":"apply","worklog":{"window":"today","totals":{"userDurationMs":60000}}}`, string(data))
	})
	t.Run("when the command names no mode, the result keeps the mode it was asked for", func(t *testing.T) {
		script := writeScript(t, "cat > /dev/null\necho '{\"ok\":true}'\n")

		result, err := worklogcmd.NewSync(script).Sync(ctx, model.WorklogSyncPreview, worklog)

		require.NoError(t, err)
		assert.Equal(t, model.WorklogSyncPreview, result.Mode)
		assert.Empty(t, result.Items)
	})
	t.Run("when the command prints no JSON, fails or runs past the timeout, returns model.ErrWorklogSyncFailed", func(t *testing.T) {
		text := worklogcmd.NewSync(writeScript(t, "cat > /dev/null\necho 'done'\n"))
		failing := worklogcmd.NewSync(writeScript(t, "cat > /dev/null\necho 'no token' >&2\nexit 1\n"))
		slow := worklogcmd.NewSync(writeScript(t, "sleep 10\n"))
		slow.Timeout = 200 * time.Millisecond

		_, textErr := text.Sync(ctx, model.WorklogSyncPreview, worklog)
		_, failingErr := failing.Sync(ctx, model.WorklogSyncPreview, worklog)
		_, slowErr := slow.Sync(ctx, model.WorklogSyncPreview, worklog)

		assert.ErrorIs(t, textErr, model.ErrWorklogSyncFailed)
		assert.ErrorContains(t, textErr, "printed no result")
		assert.ErrorIs(t, failingErr, model.ErrWorklogSyncFailed)
		assert.ErrorContains(t, failingErr, "no token")
		assert.ErrorIs(t, slowErr, model.ErrWorklogSyncFailed)
		assert.ErrorContains(t, slowErr, "did not finish within 200ms")
	})
	t.Run("when the command line names no program, returns an error", func(t *testing.T) {
		_, err := worklogcmd.NewSync("").Sync(ctx, model.WorklogSyncPreview, worklog)

		assert.ErrorContains(t, err, "names no program")
	})
}
