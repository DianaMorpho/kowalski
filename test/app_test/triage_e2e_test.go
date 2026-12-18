package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/dashboard"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	// fakeTriageLLMScript answers each LLM call with the next answer file the test wrote, and ignores the call when
	// the test wrote none for it; it first runs what the test wrote to happen while the LLM decides.
	fakeTriageLLMScript = `#!/bin/sh
cat > /dev/null
dir="$FAKE_LLM_DIR"
n=$(( $(cat "$dir/count" 2>/dev/null || echo 0) + 1 ))
echo "$n" > "$dir/count"
answer='{"decision":"ignore","reply_to_worker":"","basis":"","user_action":"none","headline":"","summary":"","urgent":false}'
if [ -f "$dir/answer-$n.json" ]; then answer=$(cat "$dir/answer-$n.json"); fi
if [ -f "$dir/during-$n.sh" ]; then sh "$dir/during-$n.sh"; fi
echo "{\"is_error\":false,\"result\":\"\",\"structured_output\":$answer}"
`
	// fakeOsascriptScript records the desktop notifications kow run shows instead of showing them.
	fakeOsascriptScript = `#!/bin/sh
echo "osascript $*" >> "$FAKE_BOTMUX_STATE/calls.log"
`
	codexWorkerSessionJSON = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_codex","probe":{"status":"ok"},"sessions":[{
  "identity":{"sessionId":"` + cliSessionID + `","larkAppId":"cli_codex","chatId":"oc_work","chatType":"group","threadId":"omt_1",
    "rootMessageId":"om_msg_1","botName":"Codex","feishuThreadLink":"https://chat.example.com/thread/1"},
  "cli":{"id":"codex"},"liveness":"alive","closed":false,"lastActivityAt":1797000000000,"workingDirectory":"/work"}]}]}`
)

// triageStack runs Kowalski as kow run does, with a fresh home, a fake botmux and a fake LLM on the PATH, and the
// dashboard on a test server.
type triageStack struct {
	t         *testing.T
	app       *app.App
	server    *httptest.Server
	token     string
	home      string
	state     string
	llmDir    string
	turnSends string
	// base is when the bot of the task starts writing; every message lies well before the recycle delay.
	base     time.Time
	sends    int
	llmCalls int
}

// newTriageStack starts the stack with the config the steps share, after configure changed it.
func newTriageStack(t *testing.T, configure ...func(*model.Config)) *triageStack {
	t.Helper()
	dir := t.TempDir()
	bin, state, llmDir, userHome := filepath.Join(dir, "bin"), filepath.Join(dir, "state"), filepath.Join(dir, "llm"), filepath.Join(dir, "user")
	home := filepath.Join(dir, "home")
	turnSends := filepath.Join(userHome, ".botmux", "data", "turn-sends")
	for _, path := range []string{bin, state, llmDir, turnSends} {
		require.NoError(t, os.MkdirAll(path, 0o700))
	}
	for name, script := range map[string]string{"botmux": fakeBotmuxScript, "claude": fakeTriageLLMScript} {
		require.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700))
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", userHome)
	t.Setenv("FAKE_BOTMUX_STATE", state)
	t.Setenv("FAKE_LLM_DIR", llmDir)
	for _, variable := range []string{"BOTMUX_SESSION_ID", "BOTMUX_ROOT_MESSAGE_ID", "BOTMUX_LARK_APP_ID"} {
		t.Setenv(variable, "")
	}
	initHome(t, home)
	config := &model.Config{
		LLMCLI:              model.LLMCLIClaude,
		NotesInterval:       time.Hour,
		KowalskiBotAppID:    "cli_kowalski",
		WorkChatID:          "oc_work",
		KowalskiUserOpenID:  "ou_user_in_kowalski",
		TriageMaxAutoRounds: 2,
		BotProfiles: []*model.BotProfile{
			{BotAppID: "cli_codex", Name: "Codex", OpenID: "ou_codex_in_kowalski", Harness: "codex", Provider: "openai"},
		},
	}
	for _, change := range configure {
		change(config)
	}
	a, err := app.Open(home, config)
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	store := dashboardauth.Store{Dir: home}
	server, err := dashboard.New(dashboard.Facades{
		Directions: a.DirectionFacade,
		Decisions:  a.DecisionItemFacade,
		Sessions:   a.SessionFacade,
		Health:     a.HealthFacade,
		Events:     a.EventFacade,
		Tasks:      a.TaskFacade,
	}, store)
	require.NoError(t, err)
	token, err := store.Token()
	require.NoError(t, err)
	s := &triageStack{
		t: t, app: a, server: httptest.NewServer(server.Handler()), token: token, home: home, state: state, llmDir: llmDir,
		turnSends: turnSends, base: time.Now().Add(-2 * time.Hour),
	}
	t.Cleanup(func() {
		_ = server.Shutdown()
		s.server.Close()
	})
	return s
}

// botSays adds a final message of the bot as botmux records the sends of a Codex session.
func (s *triageStack) botSays(id, text string) {
	s.t.Helper()
	s.sends++
	line, err := json.Marshal(map[string]any{
		"messageId": id, "sentAtMs": s.base.Add(time.Duration(s.sends) * time.Minute).UnixMilli(), "responseKind": "final", "previewText": text,
	})
	require.NoError(s.t, err)
	file, err := os.OpenFile(filepath.Join(s.turnSends, cliSessionID+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	require.NoError(s.t, err)
	defer file.Close()
	_, err = file.Write(append(line, '\n'))
	require.NoError(s.t, err)
}

// llmAnswers makes the next LLM call answer the decision, as one that can wait.
func (s *triageStack) llmAnswers(decision, reply, basis, action, headline, summary string) {
	s.t.Helper()
	s.llmWrites(map[string]any{
		"decision": decision, "reply_to_worker": reply, "basis": basis, "user_action": action, "headline": headline, "summary": summary, "urgent": false,
	})
}

// llmEscalatesUrgently makes the next LLM call ask the user for something that can not wait.
func (s *triageStack) llmEscalatesUrgently(action, headline, summary string) {
	s.t.Helper()
	s.llmWrites(map[string]any{
		"decision": model.TriageEscalate, "reply_to_worker": "", "basis": "", "user_action": action, "headline": headline, "summary": summary, "urgent": true,
	})
}

func (s *triageStack) llmWrites(answer map[string]any) {
	s.t.Helper()
	s.llmCalls++
	data, err := json.Marshal(answer)
	require.NoError(s.t, err)
	require.NoError(s.t, os.WriteFile(filepath.Join(s.llmDir, fmt.Sprintf("answer-%d.json", s.llmCalls)), data, 0o600))
}

// userWritesDuringLLM makes the user write in the thread while the next LLM call decides, half a minute after the bot's
// last message, as botmux's hook records the reply of a Codex session in the inbox.
func (s *triageStack) userWritesDuringLLM(id, text string) {
	s.t.Helper()
	sentAt := s.base.Add(time.Duration(s.sends)*time.Minute + 30*time.Second)
	line, err := json.Marshal(map[string]any{"messageId": id, "sessionId": cliSessionID, "sender": model.SenderHuman, "sentAt": sentAt, "text": text})
	require.NoError(s.t, err)
	source := filepath.Join(s.llmDir, fmt.Sprintf("during-%d.jsonl", s.llmCalls))
	require.NoError(s.t, os.WriteFile(source, append(line, '\n'), 0o600))
	inbox := filepath.Join(s.home, "inbox", cliSessionID+".jsonl")
	script := fmt.Sprintf("mkdir -p '%s' && cat '%s' >> '%s'\n", filepath.Dir(inbox), source, inbox)
	require.NoError(s.t, os.WriteFile(filepath.Join(s.llmDir, fmt.Sprintf("during-%d.sh", s.llmCalls)), []byte(script), 0o600))
}

// round runs one round of kow run that takes up the tasks and grades nothing with the LLM.
func (s *triageStack) round() string {
	s.t.Helper()
	view, err := s.app.RoundFacade.RunRound(context.Background(), model.RoundOptions{TriageLimit: 10})
	require.NoError(s.t, err)
	require.Empty(s.t, view.StepErrors)
	return view.Summary
}

func (s *triageStack) task() *facade.TaskView {
	s.t.Helper()
	views, err := s.app.TaskFacade.List(context.Background(), "", "all")
	require.NoError(s.t, err)
	require.Len(s.t, views, 1)
	return views[0]
}

func (s *triageStack) file(name string) string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.state, name))
	require.NoError(s.t, err)
	return string(data)
}

// TestTriageEndToEnd walks one task from its start to its recycling through kow run's rounds and the dashboard, with a
// fake botmux and a fake LLM, each step on what the step before left:
// - when the task starts and a round sees the bot's session, Kowalski binds the session to the task
// - when the bot asks what the notes answer, Kowalski answers it in the thread without telling the user, and counts the LLM call under triage
// - when the bot hands over unfinished material, Kowalski sends it back
// - when the bot asks a third time, Kowalski asks the user instead of answering and puts the message on the queue, without a private message since it can wait
// - when the user replies from the dashboard, Kowalski posts the reply in the thread, the rounds Kowalski answered alone end and the item leaves the queue
// - when the bot delivers, Kowalski marks the task completed
// - when the recycle delay passed with no message, Kowalski closes the bot's session and the task
func TestTriageEndToEnd(t *testing.T) {
	s := newTriageStack(t)
	ctx := context.Background()
	_, err := s.app.DirectionFacade.Add(ctx, "proj", "美区延迟")
	require.NoError(t, err)

	t.Run("when the task starts and a round sees the bot's session, Kowalski binds the session to the task", func(t *testing.T) {
		started, err := s.app.TaskFacade.Start(ctx, &facade.TaskStartInput{Direction: "proj", Title: "补单测", Goal: "给 sync 补单测"})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(s.state, "session.json"), []byte(codexWorkerSessionJSON), 0o600))

		s.round()

		assert.Equal(t, "om_msg_1", started.ThreadRootID)
		assert.Equal(t, cliSessionID, s.task().SessionID)
	})
	t.Run("when the bot asks what the notes answer, Kowalski answers it in the thread without telling the user, and counts the LLM call under triage", func(t *testing.T) {
		s.botSays("om_w1", "单测用 gomock 还是 mockey？")
		s.llmAnswers("auto_answer", "用 mockey", "方向规则：单测统一用 mockey", "none", "", "")

		summary := s.round()

		assert.Contains(t, summary, "triaged=1 escalated=0")
		assert.Equal(t, "<at user_id=\"ou_codex_in_kowalski\">Codex</at> 【Kowalski 代答】\n用 mockey\n\n依据：方向规则：单测统一用 mockey", s.file("post-2.txt"))
		task := s.task()
		assert.Equal(t, 1, task.AutoRoundCount)
		assert.Equal(t, "active", task.Status)
		usage, err := s.app.UsageFacade.Usage(ctx, "today")
		require.NoError(t, err)
		assert.Equal(t, "triage", usage.ByDaemonPurpose[0].Purpose)
		assert.Equal(t, int64(1), usage.ByDaemonPurpose[0].Calls, "the LLM call counts under triage")
		assert.Positive(t, usage.ByDaemonPurpose[0].EstimatedTokens, "the fake LLM reports no usage, so it is estimated")
	})
	t.Run("when the bot hands over unfinished material, Kowalski sends it back", func(t *testing.T) {
		s.botSays("om_w2", "方案写好了，请拍板")
		s.llmAnswers("push_back", "缺方案对比和影响面，补上再提", "", "none", "", "")

		s.round()

		assert.Contains(t, s.file("post-3.txt"), "【打回修改】\n缺方案对比和影响面，补上再提")
		assert.Equal(t, 2, s.task().AutoRoundCount)
	})
	t.Run("when the bot asks a third time, Kowalski asks the user instead of answering and puts the message on the queue, without a private message since it can wait", func(t *testing.T) {
		s.botSays("om_w3", "对比补好了：A 改表 B 加缓存，推荐 A，拍板吗？")
		s.llmAnswers("auto_answer", "选 A", "猜的", "none", "", "")

		summary := s.round()

		assert.Contains(t, summary, "triaged=1 escalated=1")
		task := s.task()
		assert.Equal(t, "waiting_user", task.Status)
		assert.NotContains(t, s.file("calls.log"), "--user-open-id")
		assert.NoFileExists(t, filepath.Join(s.state, "post-4.txt"), "what can wait reaches the user on the dashboard only")
		queue, err := s.app.DecisionItemFacade.Queue(ctx, &facade.QueueInput{})
		require.NoError(t, err)
		require.Len(t, queue.Items, 1)
		assert.Equal(t, "om_w3", queue.Items[0].MessageID)
		assert.Equal(t, "managed_thread", queue.Items[0].ReplyMode)
		assert.Equal(t, task.TaskID, queue.Items[0].TaskID)
		assert.False(t, queue.Items[0].Urgent)
		assert.Contains(t, queue.Items[0].Summary.Ask, "Kowalski 已连续自动沟通 2 轮仍未收敛，转请人工介入")
	})
	t.Run("when the user replies from the dashboard, Kowalski posts the reply in the thread, the rounds Kowalski answered alone end and the item leaves the queue", func(t *testing.T) {
		var reply facade.ReplyView
		status := (&commentStack{Server: s.server, app: s.app, token: s.token}).sendInto(t, "POST", "/api/queue/"+cliSessionID+"/om_w3/reply", `{"text":"用方案 A，先灰度"}`, &reply)

		assert.Equal(t, 200, status)
		assert.Equal(t, "handled", reply.Status)
		assert.Equal(t, "om_msg_4", reply.ThreadMessageID)
		assert.Equal(t, "<at user_id=\"ou_codex_in_kowalski\">Codex</at> 【用户回复】\n用方案 A，先灰度", s.file("post-4.txt"))
		assert.Contains(t, s.file("calls.log"), "post --bot cli_kowalski --chat-id oc_work --into om_msg_1 --request-id kow-")
		task := s.task()
		assert.Equal(t, "active", task.Status)
		assert.Zero(t, task.AutoRoundCount)
		queue, err := s.app.DecisionItemFacade.Queue(ctx, &facade.QueueInput{})
		require.NoError(t, err)
		assert.Empty(t, queue.Items)
	})
	t.Run("when the bot delivers, Kowalski marks the task completed", func(t *testing.T) {
		s.botSays("om_w4", "已按方案 A 补完单测并合入，go test ./... 全绿，MR 链接见上")
		s.llmAnswers("complete", "", "", "none", "", "")

		s.round()

		task := s.task()
		assert.Equal(t, "completed", task.Status)
		assert.False(t, task.CompletedAt.IsZero())
	})
	t.Run("when the recycle delay passed with no message, Kowalski closes the bot's session and the task", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(s.home, "kowalski.db"))
		require.NoError(t, err)
		require.NoError(t, db.Model(&dal.ManagedThread{}).Where("id = ?", s.task().TaskID).Update("completed_at", time.Now().Add(-31*time.Minute)).Error)

		summary := s.round()

		assert.Contains(t, summary, "recycled=1 resumed=0")
		task := s.task()
		assert.Equal(t, "closed", task.Status)
		assert.Equal(t, model.AutoRecycleReason, task.CloseReason)
		assert.Contains(t, strings.Split(s.file("calls.log"), "\n"), "delete "+cliSessionID)
	})
}

// TestTriageEndToEndUserWritesWhileLLMDecides covers:
// - when the user writes in the thread while the LLM decides about the bot's question, the round posts no push back, tells the user nothing, and the next message of the bot is taken up as usual
func TestTriageEndToEndUserWritesWhileLLMDecides(t *testing.T) {
	s := newTriageStack(t)
	ctx := context.Background()
	_, err := s.app.DirectionFacade.Add(ctx, "proj", "美区延迟")
	require.NoError(t, err)
	_, err = s.app.TaskFacade.Start(ctx, &facade.TaskStartInput{Direction: "proj", Title: "迁移", Goal: "迁移 sensitive_attr"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(s.state, "session.json"), []byte(codexWorkerSessionJSON), 0o600))
	s.round()

	t.Run("when the user writes in the thread while the LLM decides about the bot's question, the round posts no push back, tells the user nothing, and the next message of the bot is taken up as usual", func(t *testing.T) {
		s.botSays("m1", "方案 1 还是方案 2？")
		s.llmAnswers("push_back", "缺方案对比，补上再提", "", "none", "", "")
		s.userWritesDuringLLM("om_h1", "一次就把 value 带上")

		summary := s.round()

		assert.Contains(t, summary, "triaged=0")
		assert.NoFileExists(t, filepath.Join(s.state, "post-2.txt"), "neither a push back nor a private message is posted")
		task := s.task()
		assert.Equal(t, "active", task.Status)
		assert.Zero(t, task.AutoRoundCount)

		s.botSays("m2", "按你说的一次带上 value，已改完，go test 全绿")
		s.llmAnswers("complete", "", "", "none", "", "")

		assert.Contains(t, s.round(), "triaged=1")
		assert.Equal(t, "completed", s.task().Status)
	})
}

// TestTriageEndToEndUrgentEscalation covers:
// - when the bot is blocked on a permission, Kowalski puts the message on the queue and tells the user in private as the Kowalski bot at once, and the next round sends it no second time as an urgent notice
func TestTriageEndToEndUrgentEscalation(t *testing.T) {
	s := newTriageStack(t, func(config *model.Config) {
		notify := true
		config.UrgentBotmuxNotify, config.UrgentBotAppID, config.UserOpenID = &notify, "cli_urgent", "ou_user"
	})
	s.base = time.Now().Add(-10 * time.Minute)
	desktop := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(desktop, "osascript"), []byte(fakeOsascriptScript), 0o700))
	t.Setenv("PATH", desktop+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx := context.Background()
	_, err := s.app.DirectionFacade.Add(ctx, "proj", "美区延迟")
	require.NoError(t, err)
	_, err = s.app.TaskFacade.Start(ctx, &facade.TaskStartInput{Direction: "proj", Title: "读设计文档", Goal: "读完设计文档列出风险"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(s.state, "session.json"), []byte(codexWorkerSessionJSON), 0o600))
	s.round()

	t.Run("when the bot is blocked on a permission, Kowalski puts the message on the queue and tells the user in private as the Kowalski bot at once, and the next round sends it no second time as an urgent notice", func(t *testing.T) {
		s.botSays("om_w1", "没有读这篇文档的权限，需要你在话题里回一句，我的回合才能以你的身份读")
		s.llmEscalatesUrgently("operate", "在话题里回一句放行读文档", "干活 AI 没有读文档的权限；请在话题里回一句，它的回合就能以你的身份读")

		summary := s.round()

		assert.Contains(t, summary, "triaged=1 escalated=1")
		assert.Equal(t, "waiting_user", s.task().Status)
		assert.Contains(t, s.file("calls.log"), "post --bot cli_kowalski --user-open-id ou_user_in_kowalski --request-id kow-escalate-")
		notice := s.file("post-2.txt")
		for _, part := range []string{"【需要你操作】在话题里回一句放行读文档", "托管任务「读设计文档」", "请在话题里回一句", "https://chat.example.com/thread/1"} {
			assert.Contains(t, notice, part)
		}
		queue, err := s.app.DecisionItemFacade.Queue(ctx, &facade.QueueInput{})
		require.NoError(t, err)
		require.Len(t, queue.Items, 1)
		assert.True(t, queue.Items[0].Urgent)

		s.round()

		calls := s.file("calls.log")
		assert.NoFileExists(t, filepath.Join(s.state, "post-3.txt"), "the private message counts as the urgent notice")
		assert.NotContains(t, calls, "--bot cli_urgent")
		assert.NotContains(t, calls, "osascript")
	})
}

// fakeMessageLinkScript answers like a message link command: it counts its calls, keeps what it read on stdin and finds
// a link only for om_w1, spelled with a repeated parameter.
const fakeMessageLinkScript = `#!/bin/sh
dir="$FAKE_LINK_DIR"
n=$(( $(cat "$dir/count" 2>/dev/null || echo 0) + 1 ))
echo "$n" > "$dir/count"
cat > "$dir/stdin-$n.json"
echo '{"links":{"om_w1":"https://chat.example.com/open?msg_id=om_w1&msgid=om_w1&position=200"}}'
`

// TestTriageEndToEndMessageLinks covers:
// - when a message link command is configured, the round after an item reaches the queue asks it once for the item's message, keeps the slimmed link for the dashboard to open the message, and later rounds do not ask again
func TestTriageEndToEndMessageLinks(t *testing.T) {
	linkDir := t.TempDir()
	script := filepath.Join(linkDir, "chat-links")
	require.NoError(t, os.WriteFile(script, []byte(fakeMessageLinkScript), 0o700))
	t.Setenv("FAKE_LINK_DIR", linkDir)
	s := newTriageStack(t, func(config *model.Config) {
		config.MessageLinkCmd = script + " --as user"
	})
	ctx := context.Background()
	_, err := s.app.DirectionFacade.Add(ctx, "proj", "美区延迟")
	require.NoError(t, err)
	_, err = s.app.TaskFacade.Start(ctx, &facade.TaskStartInput{Direction: "proj", Title: "删旧表", Goal: "确认旧表能不能删"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(s.state, "session.json"), []byte(codexWorkerSessionJSON), 0o600))
	s.round()

	t.Run("when a message link command is configured, the round after an item reaches the queue asks it once for the item's message, keeps the slimmed link for the dashboard to open the message, and later rounds do not ask again", func(t *testing.T) {
		s.botSays("om_w1", "旧表没有读流量了，A 删 B 留，建议 A，要不要删？")
		s.llmAnswers("escalate_to_user", "", "", "decide", "删不删旧表", "旧表没有读流量；A 删 B 留；建议 A")

		escalated := s.round()
		linked := s.round()
		again := s.round()

		assert.Contains(t, escalated, "linked=0")
		assert.Contains(t, linked, "linked=1")
		assert.Contains(t, again, "linked=0")
		count, err := os.ReadFile(filepath.Join(linkDir, "count"))
		require.NoError(t, err)
		assert.Equal(t, "1\n", string(count), "a linked item is not asked about again")
		stdin, err := os.ReadFile(filepath.Join(linkDir, "stdin-1.json"))
		require.NoError(t, err)
		assert.JSONEq(t, `{"message_ids":["om_w1"]}`, string(stdin))
		var queue facade.QueueView
		status := (&commentStack{Server: s.server, app: s.app, token: s.token}).sendInto(t, "GET", "/api/queue", "", &queue)
		require.Equal(t, 200, status)
		require.Len(t, queue.Items, 1)
		assert.Equal(t, "https://chat.example.com/open?msg_id=om_w1&position=200", queue.Items[0].MessageLink)
		assert.Equal(t, "https://chat.example.com/thread/1", queue.Items[0].Session.Link)
	})
}
