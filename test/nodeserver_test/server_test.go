package nodeserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/nodeauth"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/nodeserver"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const sessionID = "55555555-5555-4555-8555-555555555555"

type fakeClaimer struct {
	claimed []*model.ManagedThread
	seen    []*model.Session
}

func (c *fakeClaimer) ClaimSessions(ctx context.Context, sessions []*model.Session) ([]*model.ManagedThread, error) {
	c.seen = sessions
	claimed := c.claimed
	c.claimed = nil
	return claimed, nil
}

type fakeWaker struct {
	mu    sync.Mutex
	wakes int
}

func (w *fakeWaker) Wake() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wakes++
}

type serverFixture struct {
	token    string
	store    nodeauth.Store
	server   *httptest.Server
	messages *repo_impl.MessageRepoImpl
	nodes    *repo_impl.RemoteNodeRepoImpl
	commands *repo_impl.NodeCommandRepoImpl
	usage    *repo_impl.TokenUsageRepoImpl
	claimer  *fakeClaimer
	waker    *fakeWaker
}

func newServerFixture(t *testing.T) *serverFixture {
	t.Helper()
	dir := t.TempDir()
	db, err := dal.Open(filepath.Join(dir, "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	f := &serverFixture{
		store:    nodeauth.Store{Dir: dir},
		messages: &repo_impl.MessageRepoImpl{DB: db, MessageDao: &dal.MessageDao{}},
		nodes:    &repo_impl.RemoteNodeRepoImpl{DB: db, RemoteNodeDao: &dal.RemoteNodeDao{}},
		commands: &repo_impl.NodeCommandRepoImpl{DB: db, RemoteNodeCommandDao: &dal.RemoteNodeCommandDao{}},
		usage:    &repo_impl.TokenUsageRepoImpl{DB: db, TokenUsageDao: &dal.TokenUsageDao{}},
		claimer:  &fakeClaimer{},
		waker:    &fakeWaker{},
	}
	f.token, err = f.store.Token()
	require.NoError(t, err)
	service := &service_impl.NodeServiceImpl{
		RemoteNodeRepo:  f.nodes,
		NodeCommandRepo: f.commands,
		TranscriptSaver: &service_impl.MessageSyncServiceImpl{MessageRepo: f.messages, Now: time.Now},
		ThreadClaimer:   f.claimer,
		TokenRecorder: &service_impl.UsageServiceImpl{
			TokenUsageRepo:    f.usage,
			DirectionRepo:     &repo_impl.DirectionRepoImpl{DB: db, DirectionDao: &dal.DirectionDao{}},
			ManagedThreadRepo: &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}},
			Config:            &model.Config{},
			Now:               time.Now,
		},
		Waker: f.waker,
		Now:   time.Now,
	}
	f.server = httptest.NewServer(nodeserver.New(&facade.NodeFacade{NodeService: service}, f.store).Handler())
	t.Cleanup(f.server.Close)
	return f
}

func (f *serverFixture) post(t *testing.T, path, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	request, err := http.NewRequest(http.MethodPost, f.server.URL+path, bytes.NewReader(data))
	require.NoError(t, err)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	var answer map[string]any
	_ = json.NewDecoder(response.Body).Decode(&answer)
	return response, answer
}

func (f *serverFixture) get(t *testing.T, path, token string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, f.server.URL+path, nil)
	require.NoError(t, err)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	response.Body.Close()
	return response
}

func report(lastActivityAt time.Time, input int64) map[string]any {
	return map[string]any{
		"nodeId": "devbox", "hostname": "devbox-01", "botmuxVersion": "3.59.19", "unreachableBotAppIds": []string{},
		"sessions": []map[string]any{{
			"id": sessionID, "cli": "codex-wrapper", "botAppId": "cli_codex", "botName": "Codex", "rootMessageId": "om_root",
			"liveness": "alive", "closed": false, "lastActivityAt": lastActivityAt, "task": map[string]any{"kind": "working"},
			"tokenUsage": map[string]any{"model": "gpt-5", "inputTokens": input, "outputTokens": 10, "cacheReadTokens": 0, "cacheCreateTokens": 0, "turns": 1},
		}},
		"messages": map[string]any{sessionID: map[string]any{
			"title": "补单测",
			"sessionMessages": []map[string]any{{
				"id": "om_decide", "sender": "session", "at": lastActivityAt, "text": "选 A 还是 B？", "externalMessageId": "om_decide",
				"responseKind": "final", "needs": "decide",
			}},
		}},
	}
}

// TestNodeAPI covers:
// - when a request has no token, a wrong token, or the token in a cookie, answers 401
// - when the token is right, answers the health check
// - when the token was rotated, refuses the old one at once
// - when a node reports, stores the message, the session and its tokens, binds the tasks, wakes kow run and answers with the pending commands
// - when the report is not the node API's, answers 400
// - when the node acknowledges a command, completes it; a second result answers 409 and another node's 400
func TestNodeAPI(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("when a request has no token, a wrong token, or the token in a cookie, answers 401", func(t *testing.T) {
		f := newServerFixture(t)

		assert.Equal(t, http.StatusUnauthorized, f.get(t, "/api/node/health", "").StatusCode)
		assert.Equal(t, http.StatusUnauthorized, f.get(t, "/api/node/health", f.token+"x").StatusCode)
		response, _ := f.post(t, "/api/node/sync", "wrong", report(now, 1))
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
		request, err := http.NewRequest(http.MethodGet, f.server.URL+"/api/node/health", nil)
		require.NoError(t, err)
		request.AddCookie(&http.Cookie{Name: "kowalski_token", Value: f.token})
		cookie, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		cookie.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, cookie.StatusCode)
		nodes, err := f.nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.Empty(t, nodes)
	})
	t.Run("when the token is right, answers the health check", func(t *testing.T) {
		f := newServerFixture(t)

		assert.Equal(t, http.StatusOK, f.get(t, "/api/node/health", f.token).StatusCode)
	})
	t.Run("when the token was rotated, refuses the old one at once", func(t *testing.T) {
		f := newServerFixture(t)
		rotated, err := f.store.Rotate()
		require.NoError(t, err)

		assert.Equal(t, http.StatusUnauthorized, f.get(t, "/api/node/health", f.token).StatusCode)
		assert.Equal(t, http.StatusOK, f.get(t, "/api/node/health", rotated).StatusCode)
	})
	t.Run("when a node reports, stores the message, the session and its tokens, binds the tasks, wakes kow run and answers with the pending commands", func(t *testing.T) {
		f := newServerFixture(t)
		f.claimer.claimed = []*model.ManagedThread{{ID: 3}}
		command, err := model.NewNodeCommand("devbox", model.NodeCommandCloseSession, sessionID, now)
		require.NoError(t, err)
		_, err = f.commands.Enqueue(ctx, command)
		require.NoError(t, err)

		response, answer := f.post(t, "/api/node/sync", f.token, report(now, 1000))

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, true, answer["ok"])
		assert.InDelta(t, 1, answer["syncedMessages"], 0)
		assert.InDelta(t, 1, answer["claimedTasks"], 0)
		commands := answer["commands"].([]any)
		require.Len(t, commands, 1)
		assert.Equal(t, "close_session", commands[0].(map[string]any)["kind"])
		assert.Equal(t, sessionID, commands[0].(map[string]any)["sessionId"])
		message, err := f.messages.GetSessionMessage(ctx, sessionID, "om_decide")
		require.NoError(t, err)
		assert.Equal(t, model.NeedsDecide, message.Needs)
		require.Len(t, f.claimer.seen, 1)
		assert.Equal(t, "devbox", f.claimer.seen[0].NodeID)
		snapshots, err := f.usage.ListSessionSnapshots(ctx, []string{sessionID})
		require.NoError(t, err)
		require.Len(t, snapshots[sessionID], 1)
		assert.Equal(t, int64(1000), snapshots[sessionID][0].Tokens.Input)
		assert.Equal(t, 1, f.waker.wakes)
	})
	t.Run("when the report is not the node API's, answers 400", func(t *testing.T) {
		f := newServerFixture(t)

		bad, _ := f.post(t, "/api/node/sync", f.token, map[string]any{"nodeId": "dev box"})
		foreign := report(now, 1)
		foreign["messages"] = map[string]any{"other-session": map[string]any{"title": "x"}}
		other, _ := f.post(t, "/api/node/sync", f.token, foreign)

		assert.Equal(t, http.StatusBadRequest, bad.StatusCode)
		assert.Equal(t, http.StatusBadRequest, other.StatusCode)
	})
	t.Run("when the node acknowledges a command, completes it; a second result answers 409 and another node's 400", func(t *testing.T) {
		f := newServerFixture(t)
		command, err := model.NewNodeCommand("devbox", model.NodeCommandResumeSession, sessionID, now)
		require.NoError(t, err)
		queued, err := f.commands.Enqueue(ctx, command)
		require.NoError(t, err)
		path := "/api/node/commands/" + strconv.FormatInt(queued.ID, 10) + "/ack"

		other, _ := f.post(t, path, f.token, map[string]any{"nodeId": "gpu", "ok": true, "acted": true})
		response, answer := f.post(t, path, f.token, map[string]any{"nodeId": "devbox", "ok": true, "acted": true})
		again, _ := f.post(t, path, f.token, map[string]any{"nodeId": "devbox", "ok": true})

		assert.Equal(t, http.StatusBadRequest, other.StatusCode)
		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, "done", answer["status"])
		assert.Equal(t, true, answer["acted"])
		assert.Equal(t, http.StatusConflict, again.StatusCode)
		stored, err := f.commands.Get(ctx, queued.ID)
		require.NoError(t, err)
		assert.Equal(t, model.NodeCommandDone, stored.Status)
		assert.True(t, stored.Acted)
	})
}
