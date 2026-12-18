package hubclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/hubclient"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestClient covers:
// - when the hub URL is not http or https, refuses it
// - when syncing, posts the report with the token and the node API's field names, and returns the synced count and the commands
// - when the hub refuses the token, says so
// - when the hub fails, returns its status and answer
// - when acknowledging a command the hub already has the result of, returns model.ErrNodeCommandFinished
func TestClient(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("when the hub URL is not http or https, refuses it", func(t *testing.T) {
		for _, url := range []string{"ftp://hub:21", "hub:18921", ""} {
			_, err := hubclient.New(url, "token")
			assert.ErrorIs(t, err, hubclient.ErrBadHubURL, url)
		}
	})
	t.Run("when syncing, posts the report with the token and the node API's field names, and returns the synced count and the commands", func(t *testing.T) {
		var got map[string]any
		var authorization string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/node/sync", r.URL.Path)
			authorization = r.Header.Get("Authorization")
			require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
			_, _ = w.Write([]byte(`{"ok":true,"syncedMessages":2,"commands":[{"id":7,"kind":"close_session","sessionId":"s1"}]}`))
		}))
		defer server.Close()
		client, err := hubclient.New(server.URL+"/", "secret")
		require.NoError(t, err)

		answer, err := client.Sync(ctx, &model.NodeReport{
			NodeID: "devbox", Hostname: "devbox-01", BotmuxVersion: "3.59.19",
			Sessions: []*model.Session{{ID: "s1", CLI: "codex-wrapper", LastActivityAt: at, SpawnedAt: at,
				TokenUsage: &model.SessionTokenUsage{Model: "gpt-5", Totals: model.TokenCounts{Input: 5, CacheRead: 7}, Turns: 1}}},
			Transcripts: map[string]*model.Transcript{"s1": {Title: "补单测", HumanMessages: []*model.HumanMessage{{Message: model.Message{ID: "h1", Text: "hi"}}}}},
		})

		require.NoError(t, err)
		assert.Equal(t, "Bearer secret", authorization)
		assert.Equal(t, "devbox", got["nodeId"])
		assert.Equal(t, "3.59.19", got["botmuxVersion"])
		session := got["sessions"].([]any)[0].(map[string]any)
		assert.Equal(t, "s1", session["id"])
		assert.Equal(t, "2026-12-15T10:00:00Z", session["spawnedAt"])
		tokens := session["tokenUsage"].(map[string]any)
		assert.InDelta(t, 5, tokens["inputTokens"], 0)
		assert.InDelta(t, 7, tokens["cacheReadTokens"], 0)
		messages := got["messages"].(map[string]any)["s1"].(map[string]any)
		assert.Equal(t, "补单测", messages["title"])
		assert.Len(t, messages["humanMessages"], 1)
		assert.Equal(t, 2, answer.SyncedMessages)
		require.Len(t, answer.Commands, 1)
		assert.Equal(t, &model.NodeCommand{ID: 7, NodeID: "devbox", Kind: model.NodeCommandCloseSession, SessionID: "s1", Status: model.NodeCommandPending}, answer.Commands[0])
	})
	t.Run("when the hub refuses the token, says so", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
		defer server.Close()
		client, err := hubclient.New(server.URL, "wrong")
		require.NoError(t, err)

		assert.ErrorIs(t, client.Health(ctx), hubclient.ErrUnauthorized)
	})
	t.Run("when the hub fails, returns its status and answer", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"database is locked"}`))
		}))
		defer server.Close()
		client, err := hubclient.New(server.URL, "secret")
		require.NoError(t, err)

		_, err = client.Sync(ctx, &model.NodeReport{NodeID: "devbox"})

		assert.ErrorContains(t, err, "500")
		assert.ErrorContains(t, err, "database is locked")
	})
	t.Run("when acknowledging a command the hub already has the result of, returns model.ErrNodeCommandFinished", func(t *testing.T) {
		var got map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/node/commands/7/ack", r.URL.Path)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
			w.WriteHeader(http.StatusConflict)
		}))
		defer server.Close()
		client, err := hubclient.New(server.URL, "secret")
		require.NoError(t, err)

		err = client.Ack(ctx, 7, &model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: true})

		assert.ErrorIs(t, err, model.ErrNodeCommandFinished)
		assert.Equal(t, map[string]any{"nodeId": "devbox", "ok": true, "acted": true, "error": ""}, got)
	})
}
