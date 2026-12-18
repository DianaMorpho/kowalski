package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
	"github.com/DianaMorpho/kowalski/internal/nodeserver"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	nodeSessionID = "66666666-7777-4888-9999-000000000000"

	// fakeNodeBotmuxScript is the botmux of the node's machine: observe prints the files the test writes, delete closes the
	// session, and every call is recorded.
	fakeNodeBotmuxScript = `#!/bin/sh
state="$FAKE_BOTMUX_STATE"
printf '%s\n' "$*" >> "$state/calls.log"
case "$1" in
--version)
	echo "3.59.19" ;;
observe)
	if [ "$2" = "--session" ]; then cat "$state/session-$3.json"; else cat "$state/observe.json"; fi ;;
delete)
	echo "已关闭 1 个会话" ;;
*)
	echo "unexpected botmux $*" >&2; exit 2 ;;
esac
`
	// nodeObserveJSON lists one open Codex session as botmux on a dev box does: without its tokens, with the preview of
	// the user's last input.
	nodeObserveJSON = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_codex","probe":{"status":"ok"},"sessions":[{
  "identity":{"sessionId":"%[1]s","larkAppId":"cli_codex","chatId":"oc_dm","chatType":"p2p","botName":"Codex","feishuChatLink":"https://chat.example.com/dm"},
  "cli":{"id":"codex-wrapper"},"liveness":"alive","closed":false,"lastActivityAt":%[2]d,"workingDirectory":"/work/repo","task":{"kind":"idle"},
  "raw":{"title":"补单测","spawnedAt":%[3]d,"tokenUsage":null,"previewUserFullText":"%[4]s","previewUserAt":%[5]d,"lastInputFromBot":false}}]}]}`
	// nodeSessionTokensJSON is what botmux observe --session prints for the session on the dev box.
	nodeSessionTokensJSON = `{"schemaVersion":1,"probe":{"status":"ok"},"identity":{"sessionId":"%[1]s"},"closed":false,
 "raw":{"tokenUsage":{"in":%[2]d,"out":%[3]d,"inputTokens":%[2]d,"outputTokens":%[3]d,"cacheReadTokens":0,"cacheCreateTokens":0,"model":"gpt-5","turns":%[4]d}}}`
)

// nodeStack runs a hub as kow run does, in this process with its node API and dashboard on test servers, and a kow
// node binary on a machine of its own: its own botmux, home and Kowalski home.
type nodeStack struct {
	t          *testing.T
	app        *app.App
	hubHome    string
	hubURL     string
	dashboard  *httptest.Server
	dashToken  string
	kow        string
	nodeEnv    []string
	nodeState  string
	tokenFile  string
	stateDir   string
	turnSends  string
	nodeInbox  string
	spawnedAt  time.Time
	nodeRounds int
}

func newNodeStack(t *testing.T) *nodeStack {
	t.Helper()
	dir := t.TempDir()
	kow := filepath.Join(dir, "kow")
	build := exec.Command("go", "build", "-o", kow, "../../cmd/kow")
	output, err := build.CombinedOutput()
	require.NoError(t, err, string(output))

	hubBin, hubState, hubUser, hubHome := filepath.Join(dir, "hub-bin"), filepath.Join(dir, "hub-state"), filepath.Join(dir, "hub-user"), filepath.Join(dir, "hub-home")
	nodeBin, nodeState, nodeUser, nodeHome := filepath.Join(dir, "node-bin"), filepath.Join(dir, "node-state"), filepath.Join(dir, "node-user"), filepath.Join(dir, "node-home")
	turnSends := filepath.Join(nodeUser, ".botmux", "data", "turn-sends")
	for _, path := range []string{hubBin, hubState, hubUser, nodeBin, nodeState, turnSends, filepath.Join(nodeHome, "inbox")} {
		require.NoError(t, os.MkdirAll(path, 0o700))
	}
	require.NoError(t, os.WriteFile(filepath.Join(hubBin, "botmux"), []byte(fakeBotmuxScript), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(nodeBin, "botmux"), []byte(fakeNodeBotmuxScript), 0o700))
	t.Setenv("PATH", hubBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", hubUser)
	t.Setenv("FAKE_BOTMUX_STATE", hubState)
	for _, variable := range []string{"BOTMUX_SESSION_ID", "BOTMUX_ROOT_MESSAGE_ID", "BOTMUX_LARK_APP_ID"} {
		t.Setenv(variable, "")
	}

	initHome(t, hubHome)
	a, err := app.Open(hubHome, &model.Config{LLMCLI: model.LLMCLIClaude, NotesInterval: time.Hour})
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	tokens := app.NodeTokenStore(hubHome)
	token, err := tokens.Token()
	require.NoError(t, err)
	hub := httptest.NewServer(nodeserver.New(a.NodeFacade, tokens).Handler())
	t.Cleanup(hub.Close)
	tokenFile := filepath.Join(nodeUser, "hub.token")
	require.NoError(t, os.WriteFile(tokenFile, []byte(token+"\n"), 0o600))

	dashStore := dashboardauth.Store{Dir: hubHome}
	dash, err := dashboard.New(dashboard.Facades{
		Directions: a.DirectionFacade, Decisions: a.DecisionItemFacade, Sessions: a.SessionFacade, Health: a.HealthFacade,
		Events: a.EventFacade, Tasks: a.TaskFacade, Usage: a.UsageFacade,
	}, dashStore)
	require.NoError(t, err)
	dashToken, err := dashStore.Token()
	require.NoError(t, err)
	dashServer := httptest.NewServer(dash.Handler())
	t.Cleanup(func() {
		_ = dash.Shutdown()
		dashServer.Close()
	})

	var env []string
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if !strings.HasPrefix(name, "BOTMUX_") && !strings.HasPrefix(name, "KOWALSKI_") && name != "PATH" && name != "HOME" && name != "FAKE_BOTMUX_STATE" {
			env = append(env, variable)
		}
	}
	env = append(env, "PATH="+nodeBin+string(os.PathListSeparator)+os.Getenv("PATH"), "HOME="+nodeUser, "KOWALSKI_HOME="+nodeHome, "FAKE_BOTMUX_STATE="+nodeState)
	return &nodeStack{
		t: t, app: a, hubHome: hubHome, hubURL: hub.URL, dashboard: dashServer, dashToken: dashToken, kow: kow, nodeEnv: env,
		nodeState: nodeState, tokenFile: tokenFile, stateDir: filepath.Join(nodeUser, ".kowalski-node"), turnSends: turnSends,
		nodeInbox: filepath.Join(nodeHome, "inbox"), spawnedAt: time.Now().Add(-time.Hour),
	}
}

// observe has the node's botmux list the session at its last activity with the user's last input, and count its tokens
// when asked for it alone.
func (s *nodeStack) observe(lastActivityAt time.Time, userText string, userAt time.Time, input, output, turns int64) {
	s.t.Helper()
	list := fmt.Sprintf(nodeObserveJSON, nodeSessionID, lastActivityAt.UnixMilli(), s.spawnedAt.UnixMilli(), userText, userAt.UnixMilli())
	require.NoError(s.t, os.WriteFile(filepath.Join(s.nodeState, "observe.json"), []byte(list), 0o600))
	tokens := fmt.Sprintf(nodeSessionTokensJSON, nodeSessionID, input, output, turns)
	require.NoError(s.t, os.WriteFile(filepath.Join(s.nodeState, "session-"+nodeSessionID+".json"), []byte(tokens), 0o600))
}

// sends has the session send a final message as botmux records it on the dev box, with the USER_ACTION the hook of a
// Kowalski home there recorded.
func (s *nodeStack) sends(id, preview, text, needs string, at time.Time) {
	s.t.Helper()
	appendLine(s.t, filepath.Join(s.turnSends, nodeSessionID+".jsonl"), map[string]any{
		"sentAtMs": at.UnixMilli(), "sessionId": nodeSessionID, "messageId": id, "responseKind": "final", "previewText": preview,
	})
	appendLine(s.t, filepath.Join(s.nodeInbox, nodeSessionID+".jsonl"), map[string]any{
		"kind": "sent", "messageId": "hook-" + id, "sessionId": nodeSessionID, "sentAt": at.Add(time.Second), "text": text,
		"externalMessageId": id, "responseKind": "final", "needs": needs,
	})
}

func appendLine(t *testing.T, path string, line map[string]any) {
	t.Helper()
	data, err := json.Marshal(line)
	require.NoError(t, err)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	defer file.Close()
	_, err = file.Write(append(data, '\n'))
	require.NoError(t, err)
}

// nodeOnce runs kow node once on the node's machine and returns what the round did.
func (s *nodeStack) nodeOnce() *facade.NodeRoundView {
	s.t.Helper()
	cmd := exec.Command(s.kow, "node", "once", "--hub", s.hubURL, "--node", "devbox", "--token-file", s.tokenFile, "--state-dir", s.stateDir, "--json")
	cmd.Env = s.nodeEnv
	var stderr strings.Builder
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	require.NoError(s.t, err, string(output)+stderr.String())
	var view facade.NodeRoundView
	require.NoError(s.t, json.Unmarshal(output, &view), string(output))
	require.Empty(s.t, view.Errors)
	s.nodeRounds++
	return &view
}

func (s *nodeStack) hubRound() {
	s.t.Helper()
	view, err := s.app.RoundFacade.RunRound(context.Background(), model.RoundOptions{})
	require.NoError(s.t, err)
	require.Empty(s.t, view.StepErrors)
}

func (s *nodeStack) queue() []*facade.QueueItemView {
	s.t.Helper()
	queue, err := s.app.DecisionItemFacade.Queue(context.Background(), &facade.QueueInput{})
	require.NoError(s.t, err)
	return queue.Items
}

func (s *nodeStack) usage(window string) *facade.UsageView {
	s.t.Helper()
	view, err := s.app.UsageFacade.Usage(context.Background(), window)
	require.NoError(s.t, err)
	return view
}

func (s *nodeStack) getJSON(path string, into any) {
	s.t.Helper()
	request, err := http.NewRequest(http.MethodGet, s.dashboard.URL+path, nil)
	require.NoError(s.t, err)
	request.Header.Set("Authorization", "Bearer "+s.dashToken)
	response, err := http.DefaultClient.Do(request)
	require.NoError(s.t, err)
	defer response.Body.Close()
	require.Equal(s.t, http.StatusOK, response.StatusCode)
	require.NoError(s.t, json.NewDecoder(response.Body).Decode(into))
}

// TestNodeEndToEnd reports a dev box's Codex session to a hub through kow node once, each step on what the step before
// left:
// - when the node reports a session that asks the user to decide, the hub stores its messages, puts the message on the queue, counts its tokens and lists it with its node on the dashboard
// - when the user replied on the dev box and the session used more, the next report closes the item as handled from botmux's preview alone and today counts the growth
// - when the hub closes the node's session, the node runs botmux delete on its next report and the hub gets the result
func TestNodeEndToEnd(t *testing.T) {
	s := newNodeStack(t)
	ctx := context.Background()
	asked := time.Now().Add(-20 * time.Minute)

	t.Run("when the node reports a session that asks the user to decide, the hub stores its messages, puts the message on the queue, counts its tokens and lists it with its node on the dashboard", func(t *testing.T) {
		s.observe(asked, "帮我给 sync 补单测", asked.Add(-10*time.Minute), 1000, 100, 1)
		s.sends("om_decide", "单测用 gomock 还是 mockey？", "单测用 gomock 还是 mockey？两种写法对比如下……", "decide", asked)

		round := s.nodeOnce()
		s.hubRound()

		assert.Equal(t, 1, round.Sessions)
		assert.Equal(t, 1, round.TokenReads)
		assert.Equal(t, 2, round.SyncedMessages)
		items := s.queue()
		require.Len(t, items, 1)
		assert.Equal(t, nodeSessionID, items[0].SessionID)
		assert.Equal(t, "om_decide", items[0].MessageID)
		assert.Equal(t, "decide", items[0].Needs)
		var board facade.SessionBoardView
		s.getJSON("/api/sessions", &board)
		require.Len(t, board.Sessions, 1)
		assert.Equal(t, "devbox", board.Sessions[0].NodeID)
		assert.Equal(t, "Codex", board.Sessions[0].BotName)
		var health facade.HealthView
		s.getJSON("/api/health", &health)
		require.Len(t, health.Nodes, 1)
		assert.Equal(t, "devbox", health.Nodes[0].NodeID)
		assert.True(t, health.Nodes[0].Online)
		assert.Equal(t, 1, health.Nodes[0].SessionCount)
		assert.Equal(t, []string{"Codex"}, health.Nodes[0].BotNames)
		assert.Zero(t, s.usage("today").Summary.Tokens.Total, "what the session used before the hub counted is a baseline")
		assert.Equal(t, int64(1100), s.usage("all").Summary.Tokens.Total)
	})
	t.Run("when the user replied on the dev box and the session used more, the next report closes the item as handled from botmux's preview alone and today counts the growth", func(t *testing.T) {
		replied := asked.Add(5 * time.Minute)
		s.observe(replied, "用 mockey", replied, 1500, 150, 2)

		round := s.nodeOnce()
		s.hubRound()

		assert.Equal(t, 1, round.SyncedMessages)
		assert.Empty(t, s.queue())
		messages, err := s.app.SessionFacade.Messages(ctx, nodeSessionID, "", 10)
		require.NoError(t, err)
		texts := []string{}
		for _, message := range messages.Messages {
			texts = append(texts, message.Sender+":"+message.Text)
		}
		assert.Equal(t, []string{"human:帮我给 sync 补单测", "session:单测用 gomock 还是 mockey？两种写法对比如下……", "human:用 mockey"}, texts)
		today := s.usage("today")
		assert.Equal(t, int64(550), today.Summary.Tokens.Total)
	})
	t.Run("when the hub closes the node's session, the node runs botmux delete on its next report and the hub gets the result", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(s.hubHome, "kowalski.db"))
		require.NoError(t, err)
		recycler := &service_impl.CompositeSessionRecycler{
			Local:           unusedRecycler{t: t},
			RemoteNodeRepo:  &repo_impl.RemoteNodeRepoImpl{DB: db, RemoteNodeDao: &dal.RemoteNodeDao{}},
			NodeCommandRepo: &repo_impl.NodeCommandRepoImpl{DB: db, RemoteNodeCommandDao: &dal.RemoteNodeCommandDao{}},
			Wait:            service_impl.DefaultNodeCommandWait,
			Poll:            20 * time.Millisecond,
			Now:             time.Now,
		}
		nodeRan := make(chan *facade.NodeRoundView, 1)
		go func() {
			time.Sleep(300 * time.Millisecond)
			nodeRan <- s.nodeOnce()
		}()

		closed, err := recycler.CloseSession(ctx, nodeSessionID)

		require.NoError(t, err)
		assert.True(t, closed)
		round := <-nodeRan
		require.Len(t, round.Commands, 1)
		assert.Equal(t, "close_session", round.Commands[0].Kind)
		assert.Equal(t, "done", round.Commands[0].Status)
		calls, err := os.ReadFile(filepath.Join(s.nodeState, "calls.log"))
		require.NoError(t, err)
		assert.Contains(t, strings.Split(string(calls), "\n"), "delete "+nodeSessionID)
		var pending int64
		require.NoError(t, db.Model(&dal.RemoteNodeCommand{}).Where("status = ?", "pending").Count(&pending).Error)
		assert.Zero(t, pending)
	})
}

// unusedRecycler fails the test when the hub closes or resumes a node's session on its own machine.
type unusedRecycler struct {
	t *testing.T
}

func (r unusedRecycler) CloseSession(ctx context.Context, sessionID string) (bool, error) {
	r.t.Errorf("closed session %s on the hub's machine", sessionID)
	return false, nil
}

func (r unusedRecycler) ResumeSession(ctx context.Context, sessionID string) (bool, error) {
	r.t.Errorf("resumed session %s on the hub's machine", sessionID)
	return false, nil
}
