package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	cliSessionID = "11111111-2222-3333-4444-555555555555"

	// fakeBotmuxScript records each call and answers like botmux: the first post opens the thread om_msg_1, observe lists
	// the session file the test writes, observe --session prints the session's own file, a session without tokens when
	// the test wrote none, and delete closes the session once.
	fakeBotmuxScript = `#!/bin/sh
state="$FAKE_BOTMUX_STATE"
printf '%s\n' "$*" >> "$state/calls.log"
case "$1" in
observe)
	if [ "$2" = "--session" ]; then
		if [ -f "$state/session-$3.json" ]; then cat "$state/session-$3.json"; else echo '{"schemaVersion":1,"probe":{"status":"ok"},"raw":{}}'; fi
	elif [ -f "$state/session.json" ]; then cat "$state/session.json"; else echo '{"schemaVersion":1,"daemons":[]}'; fi ;;
grant)
	echo '{"ok":true,"operation":"grant","grantsTalk":true}' ;;
post)
	n=$(( $(cat "$state/posts" 2>/dev/null || echo 0) + 1 ))
	echo "$n" > "$state/posts"
	cat > "$state/post-$n.txt"
	echo "{\"ok\":true,\"messageId\":\"om_msg_$n\"}" ;;
delete)
	if [ -f "$state/deleted" ]; then echo "❌ 未找到匹配 \"$2\" 的活跃会话" >&2; exit 1; fi
	touch "$state/deleted"
	echo "已关闭 1 个会话" ;;
*)
	echo "unexpected botmux $*" >&2; exit 2 ;;
esac
`
	// fakeClaudeScript answers a handoff with the five parts of its brief, and every other LLM call by picking the first
	// bot.
	fakeClaudeScript = `#!/bin/sh
input=$(cat)
case "$input" in
*"hand the work of one AI coding bot session"*)
	echo '{"is_error":false,"result":"","structured_output":{"current_state":"单测已补完，MR !12 待审","resources":"仓库 /work","boundaries":"不改公共接口","collision_guard":"先只读查 MR !12 的状态","next_steps":"补关闭路径的单测"}}' ;;
*)
	echo '{"is_error":false,"result":"","structured_output":{"bot":1,"reason":"擅长写代码"}}' ;;
esac
`
	taskConfigJSON = `{
  "llm_cli": "claude",
  "kowalski_bot_app_id": "cli_kowalski",
  "work_chat_id": "oc_work",
  "bot_profiles": [
    {"bot_app_id": "cli_claude", "name": "Claude", "harness": "claude-code", "provider": "anthropic", "strengths": ["coding"]},
    {"bot_app_id": "cli_codex", "name": "Codex", "open_id": "ou_codex_in_kowalski", "harness": "codex", "provider": "openai", "strengths": ["review"]}
  ]
}`
	workerSessionJSON = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_claude","probe":{"status":"ok"},"sessions":[{
  "identity":{"sessionId":"` + cliSessionID + `","larkAppId":"cli_claude","chatId":"oc_work","chatType":"group","threadId":"omt_1",
    "rootMessageId":"om_msg_1","botName":"Claude","feishuThreadLink":"https://chat.example.com/thread/1"},
  "cli":{"id":"claude-code"},"liveness":"alive","closed":false,"lastActivityAt":1797000000000,"workingDirectory":"/work"}]}]}`
)

type taskCLI struct {
	t     *testing.T
	kow   string
	home  string
	env   []string
	state string
}

// newTaskCLI builds kow and gives it a fresh Kowalski home, a user home where botmux recorded the open id the Kowalski
// bot's app gives Claude, and a fake botmux and claude on the PATH.
func newTaskCLI(t *testing.T) *taskCLI {
	t.Helper()
	dir := t.TempDir()
	kow := filepath.Join(dir, "kow")
	build := exec.Command("go", "build", "-o", kow, "../../cmd/kow")
	output, err := build.CombinedOutput()
	require.NoError(t, err, string(output))
	bin, state, home, userHome := filepath.Join(dir, "bin"), filepath.Join(dir, "state"), filepath.Join(dir, "home"), filepath.Join(dir, "user")
	dataDir := filepath.Join(userHome, ".botmux", "data")
	for _, path := range []string{bin, state, home, dataDir} {
		require.NoError(t, os.MkdirAll(path, 0o700))
	}
	for name, script := range map[string]string{"botmux": fakeBotmuxScript, "claude": fakeClaudeScript} {
		require.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "bot-openids-cli_kowalski.json"), []byte(`{"Claude":"ou_claude_in_kowalski"}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(home, "config.json"), []byte(taskConfigJSON), 0o600))
	var env []string
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "BOTMUX_") && !strings.HasPrefix(variable, "KOWALSKI_") && !strings.HasPrefix(variable, "PATH=") && !strings.HasPrefix(variable, "HOME=") {
			env = append(env, variable)
		}
	}
	env = append(env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "HOME="+userHome, "KOWALSKI_HOME="+home, "FAKE_BOTMUX_STATE="+state)
	return &taskCLI{t: t, kow: kow, home: home, env: env, state: state}
}

// run runs kow and returns what it printed on stdout and whether it succeeded.
func (c *taskCLI) run(extraEnv []string, stdin string, args ...string) (string, error) {
	c.t.Helper()
	cmd := exec.Command(c.kow, args...)
	cmd.Env = append(append([]string{}, c.env...), extraEnv...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		return string(stdout) + stderr.String(), err
	}
	return string(stdout), nil
}

func (c *taskCLI) mustRunJSON(into any, args ...string) {
	c.t.Helper()
	output, err := c.run(nil, "", args...)
	require.NoError(c.t, err, output)
	require.NoError(c.t, json.Unmarshal([]byte(output), into), output)
}

func (c *taskCLI) file(name string) string {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(c.state, name))
	require.NoError(c.t, err)
	return string(data)
}

type taskJSON struct {
	TaskID       int64  `json:"taskId"`
	Direction    string `json:"direction"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	ThreadRootID string `json:"threadRootId"`
	ThreadLink   string `json:"threadLink"`
	SessionID    string `json:"sessionId"`
	WorkerBot    struct {
		AppID string `json:"appId"`
		Name  string `json:"name"`
	} `json:"workerBot"`
	Route *struct {
		Reason string `json:"reason"`
		ByLLM  bool   `json:"byLlm"`
	} `json:"route"`
	Kind          string `json:"kind"`
	MessageID     string `json:"messageId"`
	SessionClosed bool   `json:"sessionClosed"`
}

// TestTaskCLI walks one task through kow with a fake botmux and a fake LLM, each step on what the step before left:
// - when the task is routed, the LLM picks among the bots of config.json
// - when the task starts without a bot, kow grants the Kowalski bot talk on Claude's side, posts the brief as the Kowalski bot mentioning Claude by the open id the Kowalski bot's app gives it, and stores the task with no session yet
// - when kow sync sees Claude's session in the thread, it binds the session to the task and puts it in the direction
// - when the session starts, kow session-rules gives it the rule that only Kowalski mentions the user, and gives another session in the chat only the usual rules
// - when the Kowalski bot's session starts in the task's thread, kow session-rules gives it the deputy's instructions with the home and the kow it runs, kow check-send lets it mention the user, and kow task role prints the instructions
// - when Claude's session sends with --mention-back, kow check-send blocks it as only Kowalski mentions the user, and lets --no-mention and another session's mention back through
// - when the worker runs on Cursor, kow session-rules gives it the rules as additional_context once, kow check-send denies a decision it does not send as final, and kow record-send puts what a send sent in the inbox
// - when the user's reply is sent, kow posts it into the thread to Claude
// - when the task closes by its thread, kow closes the session with its full id, and the task takes no more messages
// - when the tasks are listed, the closed one shows only with --status all
func TestTaskCLI(t *testing.T) {
	c := newTaskCLI(t)
	output, err := c.run(nil, "", "init")
	require.NoError(t, err, output)
	output, err = c.run(nil, "", "dir", "add", "proj", "--desc", "美区延迟")
	require.NoError(t, err, output)

	t.Run("when the task is routed, the LLM picks among the bots of config.json", func(t *testing.T) {
		var route struct {
			Bot struct {
				AppID string `json:"appId"`
			} `json:"bot"`
			Reason string `json:"reason"`
			ByLLM  bool   `json:"byLlm"`
		}
		c.mustRunJSON(&route, "task", "route", "给 sync 补单测", "--direction", "proj", "--json")

		assert.Equal(t, "cli_claude", route.Bot.AppID)
		assert.Equal(t, "擅长写代码", route.Reason)
		assert.True(t, route.ByLLM)
	})
	t.Run("when the task starts without a bot, kow grants the Kowalski bot talk on Claude's side, posts the brief as the Kowalski bot mentioning Claude by the open id the Kowalski bot's app gives it, and stores the task with no session yet", func(t *testing.T) {
		var started taskJSON
		c.mustRunJSON(&started, "task", "start", "--direction", "proj", "--title", "补单测", "--goal", "给 sync 补单测", "--json")

		assert.Equal(t, int64(1), started.TaskID)
		assert.Equal(t, "proj", started.Direction)
		assert.Equal(t, "cli_claude", started.WorkerBot.AppID)
		assert.Equal(t, "om_msg_1", started.ThreadRootID)
		assert.Equal(t, "active", started.Status)
		assert.Empty(t, started.SessionID)
		require.NotNil(t, started.Route)
		assert.True(t, started.Route.ByLLM)
		calls := c.file("calls.log")
		assert.Contains(t, calls, "grant chat --bot cli_claude --chat-id oc_work --subject-bot cli_kowalski\n")
		assert.Contains(t, calls, "post --bot cli_kowalski --chat-id oc_work --request-id kow-")
		brief := c.file("post-1.txt")
		assert.True(t, strings.HasPrefix(brief, `<at user_id="ou_claude_in_kowalski">Claude</at> 【Kowalski 托管任务】补单测`), brief)
		assert.Contains(t, brief, "方向描述：美区延迟")
		assert.Contains(t, brief, "只有 Kowalski 能 @用户")
		assert.LessOrEqual(t, len(brief), 8192)
	})
	t.Run("when kow sync sees Claude's session in the thread, it binds the session to the task and puts it in the direction", func(t *testing.T) {
		require.NoError(t, os.WriteFile(filepath.Join(c.state, "session.json"), []byte(workerSessionJSON), 0o600))
		var report struct {
			ClaimedTasks []int64 `json:"claimedTasks"`
		}
		c.mustRunJSON(&report, "sync")

		assert.Equal(t, []int64{1}, report.ClaimedTasks)
		var tasks []taskJSON
		c.mustRunJSON(&tasks, "task", "ls", "--json")
		require.Len(t, tasks, 1)
		assert.Equal(t, cliSessionID, tasks[0].SessionID)
		assert.Equal(t, "https://chat.example.com/thread/1", tasks[0].ThreadLink)
		var direction struct {
			SessionIDs []string `json:"sessionIds"`
		}
		c.mustRunJSON(&direction, "dir", "show", "proj")
		assert.Equal(t, []string{cliSessionID}, direction.SessionIDs)
	})
	t.Run("when the session starts, kow session-rules gives it the rule that only Kowalski mentions the user, and gives another session in the chat only the usual rules", func(t *testing.T) {
		const sessionStart = `{"hook_event_name":"SessionStart","source":"startup"}`
		worker, err := c.run([]string{"BOTMUX_SESSION_ID=" + cliSessionID, "BOTMUX_ROOT_MESSAGE_ID=om_msg_1", "BOTMUX_LARK_APP_ID=cli_claude"}, sessionStart, "session-rules", "--runtime", "claude")
		require.NoError(t, err, worker)
		other, err := c.run([]string{"BOTMUX_SESSION_ID=22222222-2222-3333-4444-555555555555", "BOTMUX_ROOT_MESSAGE_ID=om_other", "BOTMUX_LARK_APP_ID=cli_claude"}, sessionStart, "session-rules", "--runtime", "claude")
		require.NoError(t, err, other)

		assert.Contains(t, worker, "只有 Kowalski 能 @用户")
		assert.Contains(t, worker, "USER_ACTION")
		assert.Contains(t, other, "USER_ACTION")
		assert.NotContains(t, other, "只有 Kowalski 能 @用户")
	})
	t.Run("when the Kowalski bot's session starts in the task's thread, kow session-rules gives it the deputy's instructions with the home and the kow it runs, kow check-send lets it mention the user, and kow task role prints the instructions", func(t *testing.T) {
		kowalskiEnv := []string{"BOTMUX_SESSION_ID=33333333-2222-3333-4444-555555555555", "BOTMUX_ROOT_MESSAGE_ID=om_msg_1", "BOTMUX_LARK_APP_ID=cli_kowalski"}
		hookCall, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": `USER_ACTION=decide botmux send --mention-back "选 A 还是 B"`}})
		require.NoError(t, err)

		rules, rulesErr := c.run(kowalskiEnv, `{"hook_event_name":"SessionStart","source":"startup"}`, "session-rules", "--runtime", "claude")
		checked, checkErr := c.run(kowalskiEnv, string(hookCall), "check-send", "--runtime", "claude")
		role, roleErr := c.run(nil, "", "task", "role")

		require.NoError(t, rulesErr, rules)
		rules = gjson.Get(rules, "hookSpecificOutput.additionalContext").String()
		assert.Contains(t, rules, "你是副手，不是干活 Bot")
		assert.Contains(t, rules, "KOWALSKI_HOME="+c.home+" "+c.kow+" <子命令>")
		assert.Contains(t, rules, "USER_ACTION")
		assert.NotContains(t, rules, "这个会话由 Kowalski 管理")
		require.NoError(t, checkErr, checked)
		assert.Empty(t, checked)
		require.NoError(t, roleErr, role)
		assert.Contains(t, role, "# Kowalski 副手")
	})
	t.Run("when Claude's session sends with --mention-back, kow check-send blocks it as only Kowalski mentions the user, blocks a decision it does not send as final, and lets a final --no-mention and another session's sends through", func(t *testing.T) {
		hookCall := func(command string) string {
			data, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": command}})
			require.NoError(t, err)
			return string(data)
		}
		workerEnv := []string{"BOTMUX_SESSION_ID=" + cliSessionID, "BOTMUX_ROOT_MESSAGE_ID=om_msg_1", "BOTMUX_LARK_APP_ID=cli_claude"}
		otherEnv := []string{"BOTMUX_SESSION_ID=22222222-2222-3333-4444-555555555555", "BOTMUX_ROOT_MESSAGE_ID=om_other", "BOTMUX_LARK_APP_ID=cli_claude"}

		blocked, blockedErr := c.run(workerEnv, hookCall(`USER_ACTION=decide botmux send --mention-back --response-kind final "选 A 还是 B"`), "check-send", "--runtime", "claude")
		notFinal, notFinalErr := c.run(workerEnv, hookCall(`USER_ACTION=decide botmux send --no-mention "选 A 还是 B"`), "check-send", "--runtime", "claude")
		passed, passedErr := c.run(workerEnv, hookCall(`USER_ACTION=decide botmux send --no-mention --response-kind final "选 A 还是 B"`), "check-send", "--runtime", "claude")
		progress, progressErr := c.run(workerEnv, hookCall(`USER_ACTION=info botmux send --no-mention "跑到一半了"`), "check-send", "--runtime", "claude")
		other, otherErr := c.run(otherEnv, hookCall(`USER_ACTION=decide botmux send --mention-back "选 A 还是 B"`), "check-send", "--runtime", "claude")

		require.Error(t, blockedErr)
		assert.Contains(t, blocked, "只有 Kowalski 有 @用户的权利")
		assert.NotContains(t, blocked, "--response-kind final 重发")
		require.Error(t, notFinalErr)
		assert.Contains(t, notFinal, "--response-kind final 重发")
		require.NoError(t, passedErr, passed)
		assert.Empty(t, passed)
		require.NoError(t, progressErr, progress)
		assert.Empty(t, progress)
		require.NoError(t, otherErr, other)
		assert.Empty(t, other)
	})
	t.Run("when the worker runs on Cursor, kow session-rules gives it the rules as additional_context once, kow check-send denies a decision it does not send as final, and kow record-send puts what a send sent in the inbox", func(t *testing.T) {
		workerEnv := []string{"BOTMUX_SESSION_ID=" + cliSessionID, "BOTMUX_ROOT_MESSAGE_ID=om_msg_1", "BOTMUX_LARK_APP_ID=cli_claude"}
		sessionStart := `{"conversation_id":"c1","session_id":"c1","hook_event_name":"sessionStart","workspace_roots":["/w"]}`
		shellCall := func(event, command, output string) string {
			call := map[string]any{"hook_event_name": event, "tool_name": "Shell", "tool_use_id": "tool_1", "tool_input": map[string]string{"command": command, "cwd": "/w"}, "cwd": "/w"}
			if output != "" {
				call["tool_output"] = output
			}
			data, err := json.Marshal(call)
			require.NoError(t, err)
			return string(data)
		}

		rules, rulesErr := c.run(workerEnv, sessionStart, "session-rules", "--runtime", "cursor")
		claudeRules, claudeRulesErr := c.run(workerEnv, sessionStart, "session-rules", "--runtime", "claude")
		denied, deniedErr := c.run(workerEnv, shellCall("preToolUse", `USER_ACTION=decide botmux send --no-mention "选 A 还是 B"`, ""), "check-send", "--runtime", "cursor")
		passed, passedErr := c.run(workerEnv, shellCall("preToolUse", `USER_ACTION=info botmux send --no-mention "跑到一半了"`, ""), "check-send", "--runtime", "cursor")
		recorded, recordedErr := c.run(workerEnv, shellCall("postToolUse", `USER_ACTION=info botmux send --no-mention "跑到一半了"`, `{"output":"✓ 已发送 om_cursor_1\n","exitCode":0}`), "record-send", "--runtime", "cursor")

		require.NoError(t, rulesErr, rules)
		assert.Contains(t, gjson.Get(rules, "additional_context").String(), "只有 Kowalski 能 @用户")
		require.NoError(t, claudeRulesErr, claudeRules)
		assert.Empty(t, claudeRules)
		require.NoError(t, deniedErr, denied)
		assert.Equal(t, "deny", gjson.Get(denied, "permission").String())
		assert.Contains(t, gjson.Get(denied, "user_message").String(), "--response-kind final 重发")
		require.NoError(t, passedErr, passed)
		assert.Empty(t, passed)
		require.NoError(t, recordedErr, recorded)
		inbox, err := os.ReadDir(filepath.Join(c.home, "inbox"))
		require.NoError(t, err)
		lines := ""
		for _, entry := range inbox {
			data, err := os.ReadFile(filepath.Join(c.home, "inbox", entry.Name()))
			require.NoError(t, err)
			lines += string(data)
		}
		assert.Contains(t, lines, "om_cursor_1")
	})
	t.Run("when the user's reply is sent, kow posts it into the thread to Claude", func(t *testing.T) {
		var sent taskJSON
		c.mustRunJSON(&sent, "task", "send", "1", "--text", "用方案 B", "--kind", "user_reply", "--json")

		assert.Equal(t, "om_msg_2", sent.MessageID)
		assert.Equal(t, "user_reply", sent.Kind)
		assert.Contains(t, c.file("calls.log"), "post --bot cli_kowalski --chat-id oc_work --into om_msg_1 --request-id kow-")
		assert.Equal(t, "<at user_id=\"ou_claude_in_kowalski\">Claude</at> 【用户回复】\n用方案 B", c.file("post-2.txt"))
	})
	t.Run("when the task closes by its thread, kow closes the session with its full id, and the task takes no more messages", func(t *testing.T) {
		var closed taskJSON
		c.mustRunJSON(&closed, "task", "close", "om_msg_1", "--reason", "交付完成", "--json")

		assert.Equal(t, "closed", closed.Status)
		assert.True(t, closed.SessionClosed)
		assert.Contains(t, c.file("calls.log"), "delete "+cliSessionID+"\n")
		output, err := c.run(nil, "", "task", "send", "1", "--text", "还有一件事")
		assert.Error(t, err)
		assert.Contains(t, output, "task is closed")
	})
	t.Run("when the tasks are listed, the closed one shows only with --status all", func(t *testing.T) {
		var open, all []taskJSON
		c.mustRunJSON(&open, "task", "ls", "--json")
		c.mustRunJSON(&all, "task", "ls", "--status", "all", "--json")

		assert.Empty(t, open)
		require.Len(t, all, 1)
		assert.Equal(t, "closed", all[0].Status)
	})
}
