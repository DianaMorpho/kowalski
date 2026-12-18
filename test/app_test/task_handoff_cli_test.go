package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sessionHealthJSON struct {
	SessionID          string   `json:"sessionId"`
	DirectionName      string   `json:"directionName"`
	IsManaged          bool     `json:"isManaged"`
	ManagedTaskID      int64    `json:"managedTaskId"`
	ManagedStatus      string   `json:"managedStatus"`
	HandoffRecommended bool     `json:"handoffRecommended"`
	HandoffReasons     []string `json:"handoffReasons"`
}

type handoffJSON struct {
	DryRun     bool              `json:"dryRun"`
	Source     sessionHealthJSON `json:"source"`
	Direction  string            `json:"direction"`
	Brief      string            `json:"brief"`
	BriefByLLM bool              `json:"briefByLlm"`
	Bot        struct {
		AppID string `json:"appId"`
	} `json:"bot"`
	Task         *taskJSON `json:"task"`
	SourceClosed bool      `json:"sourceClosed"`
	Warnings     []string  `json:"warnings"`
}

// TestTaskHandoffCLI hands the work of a task's session to a new task with a fake botmux and a fake LLM, each step on
// what the step before left:
// - when a task's session is inspected, kow task inspect-session says a task runs it in its direction and a fresh session needs no handoff, and a session Kowalski never saw is not found
// - when the handoff is a dry run, kow task handoff prints the brief the LLM distilled and the bot, and posts and closes nothing
// - when the handoff runs with --close-source, kow opens a new task whose first message carries the brief, closes the source task with its session, and the new task is the only open one
func TestTaskHandoffCLI(t *testing.T) {
	c := newTaskCLI(t)
	for _, args := range [][]string{
		{"init"},
		{"dir", "add", "proj", "--desc", "美区延迟"},
		{"task", "start", "--direction", "proj", "--bot", "Claude", "--title", "补单测", "--goal", "给 sync 补单测"},
	} {
		output, err := c.run(nil, "", args...)
		require.NoError(t, err, output)
	}
	require.NoError(t, os.WriteFile(filepath.Join(c.state, "session.json"), []byte(workerSessionJSON), 0o600))
	output, err := c.run(nil, "", "sync")
	require.NoError(t, err, output)

	t.Run("when a task's session is inspected, kow task inspect-session says a task runs it in its direction and a fresh session needs no handoff, and a session Kowalski never saw is not found", func(t *testing.T) {
		var byTask, bySession sessionHealthJSON
		c.mustRunJSON(&byTask, "task", "inspect-session", "1", "--json")
		c.mustRunJSON(&bySession, "task", "inspect-session", cliSessionID, "--json")
		unknown, unknownErr := c.run(nil, "", "task", "inspect-session", "99999999-2222-3333-4444-555555555555")
		text, textErr := c.run(nil, "", "task", "inspect-session", "1")

		for _, health := range []sessionHealthJSON{byTask, bySession} {
			assert.Equal(t, cliSessionID, health.SessionID)
			assert.Equal(t, "proj", health.DirectionName)
			assert.True(t, health.IsManaged)
			assert.Equal(t, int64(1), health.ManagedTaskID)
			assert.False(t, health.HandoffRecommended)
		}
		require.Error(t, unknownErr)
		assert.Contains(t, unknown, "not found")
		require.NoError(t, textErr, text)
		assert.Contains(t, text, "handoff: not needed")
	})
	t.Run("when the handoff is a dry run, kow task handoff prints the brief the LLM distilled and the bot, and posts and closes nothing", func(t *testing.T) {
		var view handoffJSON
		c.mustRunJSON(&view, "task", "handoff", "--from-session", "1", "--goal", "补关闭路径的单测", "--dry-run", "--close-source", "--json")
		text, textErr := c.run(nil, "", "task", "handoff", "--from-session", "1", "--goal", "补关闭路径的单测", "--dry-run")

		assert.True(t, view.DryRun)
		assert.Equal(t, "proj", view.Direction)
		assert.Equal(t, "cli_claude", view.Bot.AppID)
		assert.True(t, view.BriefByLLM)
		assert.Contains(t, view.Brief, "1. 当前精确状态与在途单据：\n单测已补完，MR !12 待审")
		assert.Contains(t, view.Brief, "4. 防撞车护栏：\n先只读查 MR !12 的状态")
		assert.Nil(t, view.Task)
		assert.False(t, view.SourceClosed)
		require.NoError(t, textErr, text)
		assert.Contains(t, text, "handoff brief (distilled by the LLM):")
		assert.Contains(t, text, "dry run: no thread opened, nothing closed")
		assert.Equal(t, "1\n", c.file("posts"))
		assert.NotContains(t, c.file("calls.log"), "delete ")
	})
	t.Run("when the handoff runs with --close-source, kow opens a new task whose first message carries the brief, closes the source task with its session, and the new task is the only open one", func(t *testing.T) {
		var view handoffJSON
		c.mustRunJSON(&view, "task", "handoff", "--from-session", "1", "--goal", "补关闭路径的单测", "--close-source", "--json")

		require.NotNil(t, view.Task)
		assert.Equal(t, int64(2), view.Task.TaskID)
		assert.Equal(t, "proj", view.Task.Direction)
		assert.True(t, view.SourceClosed)
		assert.Equal(t, "closed", view.Source.ManagedStatus)
		assert.Empty(t, view.Warnings)
		brief := c.file("post-2.txt")
		assert.True(t, strings.HasPrefix(brief, `<at user_id="ou_claude_in_kowalski">Claude</at> 【Kowalski 托管任务】补关闭路径的单测`), brief)
		assert.Contains(t, brief, "接力交接：这个任务接手会话 "+cliSessionID+" 的工作")
		assert.Contains(t, brief, "单测已补完，MR !12 待审")
		assert.LessOrEqual(t, len(brief), 8192)
		assert.Contains(t, c.file("calls.log"), "delete "+cliSessionID+"\n")
		var open []taskJSON
		c.mustRunJSON(&open, "task", "ls", "--json")
		require.Len(t, open, 1)
		assert.Equal(t, int64(2), open[0].TaskID)
	})
}
