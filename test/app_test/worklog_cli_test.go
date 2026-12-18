package app

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

// TestWorklogCLI drives the worklog and the external refs through kow, each step on what the step before left:
// - when a direction is tied to an outside item, kow dir show prints the ref, and "" clears it
// - when the ref is a link of another scheme, kow dir set-ref fails and keeps the ref
// - when the worklog is asked for as JSON, kow prints the window, the days, the totals, the impact, the days and the directions
// - when the worklog is asked for as text, kow prints the totals and the impact lines
// - when no sync command is set, kow worklog sync fails and names worklog_sync_cmd
// - when the task does not exist, kow task set-ref fails and says so
func TestWorklogCLI(t *testing.T) {
	c := newTaskCLI(t)
	output, err := c.run(nil, "", "init")
	require.NoError(t, err, output)
	output, err = c.run(nil, "", "dir", "add", "billing", "--desc", "计费")
	require.NoError(t, err, output)

	t.Run(`when a direction is tied to an outside item, kow dir show prints the ref, and "" clears it`, func(t *testing.T) {
		var tied, shown, cleared facade.DirectionView
		c.mustRunJSON(&tied, "dir", "set-ref", "billing", " PROJ-1 ")
		c.mustRunJSON(&shown, "dir", "show", "billing")
		c.mustRunJSON(&cleared, "dir", "set-ref", "billing", "")

		assert.Equal(t, "PROJ-1", tied.ExternalRef)
		assert.Equal(t, "PROJ-1", shown.ExternalRef)
		assert.Empty(t, cleared.ExternalRef)
	})
	t.Run("when the ref is a link of another scheme, kow dir set-ref fails and keeps the ref", func(t *testing.T) {
		var tied, shown facade.DirectionView
		c.mustRunJSON(&tied, "dir", "set-ref", "billing", "https://tracker.example.com/PROJ-2")

		output, err := c.run(nil, "", "dir", "set-ref", "billing", "ftp://tracker.example.com/PROJ-3")
		c.mustRunJSON(&shown, "dir", "show", "billing")

		assert.Error(t, err)
		assert.Contains(t, output, "external ref")
		assert.Equal(t, "https://tracker.example.com/PROJ-2", shown.ExternalRef)
	})
	t.Run("when the worklog is asked for as JSON, kow prints the window, the days, the totals, the impact, the days and the directions", func(t *testing.T) {
		output, err := c.run(nil, "", "worklog", "--window", "7d", "--json")
		require.NoError(t, err, output)

		var keys map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(output), &keys), output)
		for _, key := range []string{"window", "from", "to", "syncConfigured", "externalSourceConfigured", "warnings", "totals", "impact", "daily", "byDirection"} {
			assert.Contains(t, keys, key)
		}
		var view facade.WorklogView
		require.NoError(t, json.Unmarshal([]byte(output), &view))
		assert.Equal(t, "7d", view.Window)
		assert.Len(t, view.Daily, 7)
		assert.Zero(t, view.Totals.TotalDurationMs)
		assert.False(t, view.SyncConfigured)
		require.NotNil(t, view.Impact)
	})
	t.Run("when the worklog is asked for as text, kow prints the totals and the impact lines", func(t *testing.T) {
		output, err := c.run(nil, "", "worklog", "--from", "2026-12-01", "--to", "2026-12-02")
		require.NoError(t, err, output)

		for _, part := range []string{"Worklog custom, 2026-12-01 to 2026-12-02", "you", "agents", "leverage", "filtered", "deputy", "decisions", "memory"} {
			assert.Contains(t, output, part)
		}
	})
	t.Run("when no sync command is set, kow worklog sync fails and names worklog_sync_cmd", func(t *testing.T) {
		output, err := c.run(nil, "", "worklog", "sync")

		assert.Error(t, err)
		assert.Contains(t, output, "worklog_sync_cmd")
	})
	t.Run("when the task does not exist, kow task set-ref fails and says so", func(t *testing.T) {
		output, err := c.run(nil, "", "task", "set-ref", "99", "PROJ-1")

		assert.Error(t, err)
		assert.Contains(t, output, "not found")
	})
}
