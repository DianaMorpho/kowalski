package dashboard

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dashboard"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func readJSON(t *testing.T, response *http.Response) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	return body
}

func newRequest(t *testing.T, method, target string, body io.Reader) *http.Request {
	t.Helper()
	request, err := http.NewRequest(method, target, body)
	require.NoError(t, err)
	return request
}

// TestServerAuth covers:
// - when an API request carries no token, answers 401
// - when an API request carries a wrong Bearer token, answers 401
// - when an API request carries the token as a Bearer header, answers it
// - when an API request carries the login cookie, answers it
// - when the login link has the token, sets an HttpOnly SameSite=Strict cookie and redirects to the page without the token
// - when the login link has a wrong token, answers 401 and sets no cookie
// - when the request is addressed to another host name, answers 403
// - when the page is loaded without a token, serves it, since the page itself holds no data
func TestServerAuth(t *testing.T) {
	t.Run("when an API request carries no token, answers 401", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.do(t, newRequest(t, http.MethodGet, ts.URL+"/api/queue", nil))

		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	})
	t.Run("when an API request carries a wrong Bearer token, answers 401", func(t *testing.T) {
		ts := newTestServer(t)
		request := newRequest(t, http.MethodGet, ts.URL+"/api/queue", nil)
		request.Header.Set("Authorization", "Bearer "+strings.Repeat("x", 43))

		response := ts.do(t, request)

		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	})
	t.Run("when an API request carries the token as a Bearer header, answers it", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/health", "")

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, "no-store", response.Header.Get("Cache-Control"))
	})
	t.Run("when an API request carries the login cookie, answers it", func(t *testing.T) {
		ts := newTestServer(t)
		request := newRequest(t, http.MethodGet, ts.URL+"/api/sessions", nil)
		request.AddCookie(&http.Cookie{Name: "kowalski_dashboard", Value: ts.token})

		response := ts.do(t, request)

		assert.Equal(t, http.StatusOK, response.StatusCode)
	})
	t.Run("when the login link has the token, sets an HttpOnly SameSite=Strict cookie and redirects to the page without the token", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.do(t, newRequest(t, http.MethodGet, ts.URL+"/notes?direction=proj&token="+url.QueryEscape(ts.token), nil))

		assert.Equal(t, http.StatusFound, response.StatusCode)
		assert.Equal(t, "/notes?direction=proj", response.Header.Get("Location"))
		cookie := response.Cookies()[0]
		assert.Equal(t, "kowalski_dashboard", cookie.Name)
		assert.Equal(t, ts.token, cookie.Value)
		assert.True(t, cookie.HttpOnly)
		assert.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
		assert.Equal(t, "/", cookie.Path)
	})
	t.Run("when the login link has a wrong token, answers 401 and sets no cookie", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.do(t, newRequest(t, http.MethodGet, ts.URL+"/?token=old", nil))

		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
		assert.Empty(t, response.Cookies())
	})
	t.Run("when the request is addressed to another host name, answers 403", func(t *testing.T) {
		ts := newTestServer(t)
		request := newRequest(t, http.MethodGet, ts.URL+"/api/health", nil)
		request.Host = "attacker.example:" + strconv.Itoa(ts.Listener.Addr().(*net.TCPAddr).Port)
		request.Header.Set("Authorization", "Bearer "+ts.token)

		response := ts.do(t, request)

		assert.Equal(t, http.StatusForbidden, response.StatusCode)
	})
	t.Run("when the page is loaded without a token, serves it, since the page itself holds no data", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.do(t, newRequest(t, http.MethodGet, ts.URL+"/", nil))

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Contains(t, response.Header.Get("Content-Security-Policy"), "default-src 'self'")
	})
}

// TestServerOrigin covers:
// - when a request that changes something has no Origin or Referer, answers 403
// - when its Origin is another site, answers 403
// - when its Origin is localhost on another port, answers 403
// - when its Origin is this server, by 127.0.0.1 or localhost, answers it
// - when it has no Origin but a Referer from this server, answers it
func TestServerOrigin(t *testing.T) {
	post := func(ts *testServer, t *testing.T, header, value string) *http.Response {
		request := newRequest(t, http.MethodPost, ts.URL+"/api/directions", strings.NewReader(`{"name":"proj"}`))
		request.Header.Set("Authorization", "Bearer "+ts.token)
		if header != "" {
			request.Header.Set(header, value)
		}
		return ts.do(t, request)
	}

	t.Run("when a request that changes something has no Origin or Referer, answers 403", func(t *testing.T) {
		ts := newTestServer(t)

		response := post(ts, t, "", "")

		assert.Equal(t, http.StatusForbidden, response.StatusCode)
		assert.Empty(t, ts.directions.calls)
	})
	t.Run("when its Origin is another site, answers 403", func(t *testing.T) {
		ts := newTestServer(t)

		assert.Equal(t, http.StatusForbidden, post(ts, t, "Origin", "https://attacker.example").StatusCode)
		assert.Equal(t, http.StatusForbidden, post(ts, t, "Origin", "null").StatusCode)
	})
	t.Run("when its Origin is localhost on another port, answers 403", func(t *testing.T) {
		ts := newTestServer(t)

		response := post(ts, t, "Origin", "http://localhost:1")

		assert.Equal(t, http.StatusForbidden, response.StatusCode)
	})
	t.Run("when its Origin is this server, by 127.0.0.1 or localhost, answers it", func(t *testing.T) {
		ts := newTestServer(t)
		port := strconv.Itoa(ts.Listener.Addr().(*net.TCPAddr).Port)

		assert.Equal(t, http.StatusCreated, post(ts, t, "Origin", "http://127.0.0.1:"+port).StatusCode)
		assert.Equal(t, http.StatusCreated, post(ts, t, "Origin", "http://localhost:"+port).StatusCode)
	})
	t.Run("when it has no Origin but a Referer from this server, answers it", func(t *testing.T) {
		ts := newTestServer(t)

		response := post(ts, t, "Referer", ts.URL+"/notes")

		assert.Equal(t, http.StatusCreated, response.StatusCode)
	})
}

// TestServerReloadToken covers:
// - when the request carries the token stored in the home, takes it, so the old token answers 401 and the new one works
// - when the request carries another token, answers 401 and keeps the token
// - when the token changes, ends the event streams of the browsers that logged in with the old one
func TestServerReloadToken(t *testing.T) {
	t.Run("when the request carries the token stored in the home, takes it, so the old token answers 401 and the new one works", func(t *testing.T) {
		ts := newTestServer(t)
		old := ts.token
		rotated, err := ts.store.Rotate()
		require.NoError(t, err)
		ts.token = rotated

		response := ts.request(t, http.MethodPost, dashboard.ReloadTokenPath, "")

		assert.Equal(t, http.StatusNoContent, response.StatusCode)
		ts.token = old
		assert.Equal(t, http.StatusUnauthorized, ts.request(t, http.MethodGet, "/api/health", "").StatusCode)
		ts.token = rotated
		assert.Equal(t, http.StatusOK, ts.request(t, http.MethodGet, "/api/health", "").StatusCode)
	})
	t.Run("when the request carries another token, answers 401 and keeps the token", func(t *testing.T) {
		ts := newTestServer(t)
		_, err := ts.store.Rotate()
		require.NoError(t, err)

		response := ts.request(t, http.MethodPost, dashboard.ReloadTokenPath, "")

		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
		assert.Equal(t, http.StatusOK, ts.request(t, http.MethodGet, "/api/health", "").StatusCode)
	})
	t.Run("when the token changes, ends the event streams of the browsers that logged in with the old one", func(t *testing.T) {
		ts := newTestServer(t)
		stream := ts.request(t, http.MethodGet, "/api/events", "")
		reader := bufio.NewReader(stream.Body)
		readEventType(t, reader)
		_, err := ts.store.Rotate()
		require.NoError(t, err)

		require.NoError(t, ts.server.ReloadToken())

		done := make(chan error, 1)
		go func() {
			_, err := io.ReadAll(reader)
			done <- err
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("the event stream stayed open")
		}
	})
}

// TestNotifyTokenRotated covers:
// - when kow dashboard rotate tells the running dashboard, the dashboard takes the new token
// - when nothing listens on the port, returns ErrNotServing
func TestNotifyTokenRotated(t *testing.T) {
	ctx := context.Background()

	t.Run("when kow dashboard rotate tells the running dashboard, the dashboard takes the new token", func(t *testing.T) {
		ts := newTestServer(t)
		port := ts.Listener.Addr().(*net.TCPAddr).Port
		rotated, err := ts.store.Rotate()
		require.NoError(t, err)

		require.NoError(t, dashboard.NotifyTokenRotated(ctx, port, rotated))

		assert.NoError(t, dashboard.Ping(ctx, port, rotated))
		assert.Error(t, dashboard.Ping(ctx, port, ts.token))
	})
	t.Run("when nothing listens on the port, returns ErrNotServing", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		port := listener.Addr().(*net.TCPAddr).Port
		require.NoError(t, listener.Close())

		err = dashboard.Ping(ctx, port, "token")

		assert.ErrorIs(t, err, dashboard.ErrNotServing)
	})
}

// TestServerQueue covers:
// - when the queue is asked for with filters, passes them to the facade
// - when a filter is unknown, answers 400
// - when the status of an item is set by its path, passes the item and the status from the body
// - when the status of an item is set by the body alone, passes them
// - when the item does not exist, answers 404
// - when a reply is sent by the item's path, passes the item and the text and returns the turn botmux started
// - when a reply is sent by the body alone, passes them
// - when the reply is empty, answers 400
// - when the session takes replies only in its chat, answers 409 with the reason
// - when botmux fails to take the reply, answers 502
func TestServerQueue(t *testing.T) {
	t.Run("when the queue is asked for with filters, passes them to the facade", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/queue?status=all&needs=review&direction=proj&unassigned=true&q=merge", "")

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, "all", ts.decisions.input.Status)
		assert.Equal(t, "review", ts.decisions.input.Group)
		assert.Equal(t, "proj", ts.decisions.input.Direction)
		assert.True(t, ts.decisions.input.Unassigned)
		assert.Equal(t, "merge", ts.decisions.input.Text)
		assert.Len(t, readJSON(t, response)["items"], 1)
	})
	t.Run("when a filter is unknown, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/queue?status=bogus", "")

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
		assert.Contains(t, readJSON(t, response)["error"], "unknown queue filter")
	})
	t.Run("when the status of an item is set by its path, passes the item and the status from the body", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/s1/toolu_01%3A0/status", `{"status":"handled"}`)

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"s1", "toolu_01:0", "handled"}, ts.decisions.statusArgs)
	})
	t.Run("when the status of an item is set by the body alone, passes them", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/status", `{"sessionId":"s1","messageId":"m1","status":"pending"}`)

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"s1", "m1", "pending"}, ts.decisions.statusArgs)
	})
	t.Run("when the item does not exist, answers 404", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/s1/ghost/status", `{"status":"handled"}`)

		assert.Equal(t, http.StatusNotFound, response.StatusCode)
	})
	t.Run("when a reply is sent by the item's path, passes the item and the text and returns the turn botmux started", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/s1/toolu_01%3A0/reply", `{"text":"用 B"}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"s1", "toolu_01:0", "用 B"}, ts.decisions.replyArgs)
		body := readJSON(t, response)
		assert.Equal(t, "handled", body["status"])
		assert.Equal(t, "trg_1", body["triggerId"])
	})
	t.Run("when a reply is sent by the body alone, passes them", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/reply", `{"sessionId":"s1","messageId":"m1","text":"ok"}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"s1", "m1", "ok"}, ts.decisions.replyArgs)
	})
	t.Run("when the reply is empty, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/s1/m1/reply", `{"text":"  "}`)

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	})
	t.Run("when the session takes replies only in its chat, answers 409 with the reason", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/chat/m1/reply", `{"text":"ok"}`)

		assert.Equal(t, http.StatusConflict, response.StatusCode)
		assert.Contains(t, readJSON(t, response)["error"], "reply in the chat")
	})
	t.Run("when botmux fails to take the reply, answers 502", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/queue/down/m1/reply", `{"text":"ok"}`)

		assert.Equal(t, http.StatusBadGateway, response.StatusCode)
		assert.Contains(t, readJSON(t, response)["error"], "daemon_offline")
	})
}

// TestServerDirections covers:
// - when a direction is added without a name, answers 400
// - when a direction is patched with a name and a description, renames it then describes it under the new name
// - when a direction name has a slash, takes it from the escaped path
// - when sessions are assigned and unassigned, passes their ids
// - when a direction is removed, answers 204
// - when a session is started in a direction, passes the bot, directory, title and prompt and answers 201 with the new session
// - when the start is not valid, answers 400; when the direction does not exist, 404; when botmux fails, 502
func TestServerDirections(t *testing.T) {
	t.Run("when a direction is added without a name, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/directions", `{"description":"d"}`)

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	})
	t.Run("when a direction is patched with a name and a description, renames it then describes it under the new name", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPatch, "/api/directions/proj", `{"name":"proj2","description":"new"}`)

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"rename proj proj2", "describe proj2 new"}, ts.directions.calls)
	})
	t.Run("when a direction name has a slash, takes it from the escaped path", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPatch, "/api/directions/"+url.PathEscape("billing/api"), `{"description":"d"}`)

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"describe billing/api d"}, ts.directions.calls)
	})
	t.Run("when sessions are assigned and unassigned, passes their ids", func(t *testing.T) {
		ts := newTestServer(t)

		ts.request(t, http.MethodPost, "/api/directions/proj/assign", `{"sessionIds":["s1","s2"]}`)
		ts.request(t, http.MethodPost, "/api/directions/proj/unassign", `{"sessionIds":["s2"]}`)

		assert.Equal(t, []string{"assign proj s1,s2", "unassign proj s2"}, ts.directions.calls)
	})
	t.Run("when a direction is removed, answers 204", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodDelete, "/api/directions/proj", "")

		assert.Equal(t, http.StatusNoContent, response.StatusCode)
		assert.Equal(t, []string{"remove proj"}, ts.directions.calls)
	})
	t.Run("when a session is started in a direction, passes the bot, directory, title and prompt and answers 201 with the new session", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/directions/proj/sessions", `{"botAppId":"app-1","workingDir":"/work","title":"T","prompt":"查延迟"}`)

		require.Equal(t, http.StatusCreated, response.StatusCode)
		assert.Equal(t, []string{"start proj app-1 /work T 查延迟"}, ts.directions.calls)
		body := readJSON(t, response)
		assert.Equal(t, "s-new", body["sessionId"])
		assert.Equal(t, "proj", body["direction"])
	})
	t.Run("when the start is not valid, answers 400; when the direction does not exist, 404; when botmux fails, 502", func(t *testing.T) {
		ts := newTestServer(t)

		invalid := ts.request(t, http.MethodPost, "/api/directions/proj/sessions", `{"botAppId":"app-1","workingDir":"relative","prompt":"x"}`)
		missing := ts.request(t, http.MethodPost, "/api/directions/ghost/sessions", `{"botAppId":"app-1","workingDir":"/work","prompt":"x"}`)
		failed := ts.request(t, http.MethodPost, "/api/directions/proj/sessions", `{"botAppId":"down","workingDir":"/work","prompt":"x"}`)

		assert.Equal(t, http.StatusBadRequest, invalid.StatusCode)
		assert.Equal(t, http.StatusNotFound, missing.StatusCode)
		assert.Equal(t, http.StatusBadGateway, failed.StatusCode)
	})
}

// TestServerNotes covers:
// - when the notes are asked for, returns them with the Obsidian link and the git history
// - when the git history can not be read, returns the notes and why
// - when the diff of a commit is asked for, returns it
// - when the notes are synced, returns the update
// - when the notes of the direction are already being synced, answers 409
func TestServerNotes(t *testing.T) {
	t.Run("when the notes are asked for, returns them with the Obsidian link and the git history", func(t *testing.T) {
		ts := newTestServer(t)

		body := readJSON(t, ts.request(t, http.MethodGet, "/api/directions/proj/notes", ""))

		assert.Equal(t, "# Notes", body["markdown"])
		assert.Equal(t, "obsidian://open?vault=notes&file=directions%2Fproj", body["obsidianUrl"])
		assert.Equal(t, "abc123", body["history"].([]any)[0].(map[string]any)["hash"])
	})
	t.Run("when the git history can not be read, returns the notes and why", func(t *testing.T) {
		ts := newTestServer(t)
		ts.directions.historyErr = model.ErrNotFound

		body := readJSON(t, ts.request(t, http.MethodGet, "/api/directions/proj/notes", ""))

		assert.Equal(t, "# Notes", body["markdown"])
		assert.Empty(t, body["history"])
		assert.Equal(t, "not found", body["historyError"])
	})
	t.Run("when the diff of a commit is asked for, returns it", func(t *testing.T) {
		ts := newTestServer(t)

		body := readJSON(t, ts.request(t, http.MethodGet, "/api/directions/proj/notes/diff?commit=abc123", ""))

		assert.Equal(t, "diff of abc123", body["diff"])
	})
	t.Run("when the notes are synced, returns the update", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/directions/proj/notes/sync", "")

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, true, readJSON(t, response)["written"])
	})
	t.Run("when the notes of the direction are already being synced, answers 409", func(t *testing.T) {
		ts := newTestServer(t)
		ts.directions.syncStart, ts.directions.syncDone = make(chan struct{}), make(chan struct{})
		first := make(chan int, 1)
		go func() {
			request := newRequest(t, http.MethodPost, ts.URL+"/api/directions/proj/notes/sync", nil)
			request.Header.Set("Authorization", "Bearer "+ts.token)
			request.Header.Set("Origin", ts.URL)
			response, err := http.DefaultClient.Do(request)
			if err == nil {
				response.Body.Close()
				first <- response.StatusCode
			}
		}()
		<-ts.directions.syncStart

		second := ts.request(t, http.MethodPost, "/api/directions/proj/notes/sync", "")
		close(ts.directions.syncDone)

		assert.Equal(t, http.StatusConflict, second.StatusCode)
		assert.Equal(t, http.StatusOK, <-first)
	})
}

// TestServerComments covers:
// - when the comments are asked for, lists the open ones, or all with all=true
// - when a comment is added, adds it from the dashboard with its quote
// - when a comment has no body, answers 400
// - when a comment quotes words with the words around them, passes quotePrefix and quoteSuffix and returns them
// - when a comment is resolved, passes the reply
// - when the comment id is not a number, answers 400; when there is no such comment, 404
// - when an open comment is edited, passes the body and returns the comment
// - when an open comment is deleted, answers 204
// - when the comment to edit or delete is resolved, answers 409; when there is no such comment, 404; when the id is not a number, 400
// - when the edited body is blank, answers 400
// - when a comment is edited or deleted from another site, answers 403 and changes nothing
func TestServerComments(t *testing.T) {
	t.Run("when the comments are asked for, lists the open ones, or all with all=true", func(t *testing.T) {
		ts := newTestServer(t)

		ts.request(t, http.MethodGet, "/api/directions/proj/comments", "")
		ts.request(t, http.MethodGet, "/api/directions/proj/comments?all=true", "")

		assert.Equal(t, []string{"comments proj open", "comments proj all"}, ts.directions.calls)
	})
	t.Run("when a comment is added, adds it from the dashboard with its quote", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/directions/proj/comments", `{"quote":"值守","body":"只列 P0"}`)

		assert.Equal(t, http.StatusCreated, response.StatusCode)
		assert.Equal(t, []string{"comment proj dashboard 值守 只列 P0"}, ts.directions.calls)
		assert.Equal(t, float64(7), readJSON(t, response)["id"])
	})
	t.Run("when a comment has no body, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/directions/proj/comments", `{"body":" "}`)

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	})
	t.Run("when a comment quotes words with the words around them, passes quotePrefix and quoteSuffix and returns them", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/directions/proj/comments", `{"quote":"告警","quotePrefix":"第二条","quoteSuffix":"要删","body":"改"}`)

		assert.Equal(t, http.StatusCreated, response.StatusCode)
		assert.Equal(t, facade.NoteQuoteInput{Text: "告警", Prefix: "第二条", Suffix: "要删"}, ts.directions.quote)
		body := readJSON(t, response)
		assert.Equal(t, []any{"第二条", "要删"}, []any{body["quotePrefix"], body["quoteSuffix"]})
	})
	t.Run("when a comment is resolved, passes the reply", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/comments/7/resolve", `{"reply":"done"}`)

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, "resolved", readJSON(t, response)["status"])
	})
	t.Run("when the comment id is not a number, answers 400; when there is no such comment, 404", func(t *testing.T) {
		ts := newTestServer(t)

		assert.Equal(t, http.StatusBadRequest, ts.request(t, http.MethodPost, "/api/comments/x/resolve", `{}`).StatusCode)
		assert.Equal(t, http.StatusNotFound, ts.request(t, http.MethodPost, "/api/comments/8/resolve", `{}`).StatusCode)
	})
	t.Run("when an open comment is edited, passes the body and returns the comment", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPatch, "/api/comments/7", `{"body":"只列 P0"}`)

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"edit 7 只列 P0"}, ts.directions.calls)
		assert.Equal(t, "只列 P0", readJSON(t, response)["body"])
	})
	t.Run("when an open comment is deleted, answers 204", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodDelete, "/api/comments/7", "")

		assert.Equal(t, http.StatusNoContent, response.StatusCode)
		assert.Equal(t, []string{"delete 7"}, ts.directions.calls)
	})
	t.Run("when the comment to edit or delete is resolved, answers 409; when there is no such comment, 404; when the id is not a number, 400", func(t *testing.T) {
		ts := newTestServer(t)

		statuses := []int{
			ts.request(t, http.MethodPatch, "/api/comments/9", `{"body":"改"}`).StatusCode,
			ts.request(t, http.MethodDelete, "/api/comments/9", "").StatusCode,
			ts.request(t, http.MethodPatch, "/api/comments/8", `{"body":"改"}`).StatusCode,
			ts.request(t, http.MethodDelete, "/api/comments/8", "").StatusCode,
			ts.request(t, http.MethodPatch, "/api/comments/x", `{"body":"改"}`).StatusCode,
			ts.request(t, http.MethodDelete, "/api/comments/x", "").StatusCode,
		}

		assert.Equal(t, []int{409, 409, 404, 404, 400, 400}, statuses)
	})
	t.Run("when the edited body is blank, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPatch, "/api/comments/7", `{"body":"  "}`)

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	})
	t.Run("when a comment is edited or deleted from another site, answers 403 and changes nothing", func(t *testing.T) {
		ts := newTestServer(t)
		for _, method := range []string{http.MethodPatch, http.MethodDelete} {
			request := newRequest(t, method, ts.URL+"/api/comments/7", strings.NewReader(`{"body":"改"}`))
			request.Header.Set("Authorization", "Bearer "+ts.token)
			request.Header.Set("Origin", "https://evil.example.com")

			assert.Equal(t, http.StatusForbidden, ts.do(t, request).StatusCode, method)
		}
		assert.Empty(t, ts.directions.calls)
	})
}

// TestServerSessions covers:
// - when the sessions are asked for, returns the board
// - when the messages around one are asked for, passes the session, the message and the limit
// - when the bots are asked for, returns each with its app id, name, CLI and working directories
func TestServerSessions(t *testing.T) {
	t.Run("when the sessions are asked for, returns the board", func(t *testing.T) {
		ts := newTestServer(t)

		body := readJSON(t, ts.request(t, http.MethodGet, "/api/sessions", ""))

		assert.Equal(t, "working", body["sessions"].([]any)[0].(map[string]any)["state"])
	})
	t.Run("when the messages around one are asked for, passes the session, the message and the limit", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/sessions/s1/messages?around=toolu_01%3A0&limit=12", "")

		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []any{"s1", "toolu_01:0", 12}, ts.sessions.messagesArgs)
	})
	t.Run("when the bots are asked for, returns each with its app id, name, CLI and working directories", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/bots", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		var bots []map[string]any
		require.NoError(t, json.NewDecoder(response.Body).Decode(&bots))
		assert.Equal(t, []map[string]any{{"botAppId": "app-1", "botName": "Claude", "cli": "claude-code", "workingDirs": []any{"/work"}}}, bots)
	})
}

func readEventType(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	eventType := ""
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			eventType = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			return eventType, strings.TrimPrefix(line, "data: ")
		}
	}
}

// TestServerEvents covers:
// - when a browser opens the stream, sends hello first as a server-sent event
// - when an event is published, pushes it to the stream with its type and data
// - when the stream is asked for without the token, answers 401
func TestServerEvents(t *testing.T) {
	t.Run("when a browser opens the stream, sends hello first as a server-sent event", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/events", "")

		assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
		eventType, _ := readEventType(t, bufio.NewReader(response.Body))
		assert.Equal(t, "hello", eventType)
	})
	t.Run("when an event is published, pushes it to the stream with its type and data", func(t *testing.T) {
		ts := newTestServer(t)
		reader := bufio.NewReader(ts.request(t, http.MethodGet, "/api/events", "").Body)
		readEventType(t, reader)

		published := make(chan struct{})
		go func() {
			defer close(published)
			for range 50 {
				ts.bus.Publish(model.NewDirectionEvent(model.EventNotesUpdated, "proj"))
				time.Sleep(20 * time.Millisecond)
			}
		}()
		eventType, data := readEventType(t, reader)
		<-published

		assert.Equal(t, "notes.updated", eventType)
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(data), &event))
		assert.Equal(t, "proj", event["direction"])
	})
	t.Run("when the stream is asked for without the token, answers 401", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.do(t, newRequest(t, http.MethodGet, ts.URL+"/api/events", nil))

		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	})
}

// TestServerUI covers:
// - when a page route is loaded, serves the page, so the page's own routes survive a reload
// - when an unknown API is asked for, answers 404 as JSON
func TestServerUI(t *testing.T) {
	t.Run("when a page route is loaded, serves the page, so the page's own routes survive a reload", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.do(t, newRequest(t, http.MethodGet, ts.URL+"/notes/proj", nil))

		assert.Equal(t, http.StatusOK, response.StatusCode)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "<title>Kowalski")
	})
	t.Run("when an unknown API is asked for, answers 404 as JSON", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/nope", "")

		assert.Equal(t, http.StatusNotFound, response.StatusCode)
		assert.Equal(t, "no such API", readJSON(t, response)["error"])
	})
}

// TestListen covers:
// - when a port is set and taken, returns an error
// - when no port is set and the last port is free, listens on it on 127.0.0.1
// - when no port is set and the last port is taken, listens on another free port
func TestListen(t *testing.T) {
	taken := func(t *testing.T) (net.Listener, int) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { listener.Close() })
		return listener, listener.Addr().(*net.TCPAddr).Port
	}

	t.Run("when a port is set and taken, returns an error", func(t *testing.T) {
		_, port := taken(t)

		_, err := dashboard.Listen(port, 0)

		assert.Error(t, err)
	})
	t.Run("when no port is set and the last port is free, listens on it on 127.0.0.1", func(t *testing.T) {
		listener, port := taken(t)
		require.NoError(t, listener.Close())

		got, err := dashboard.Listen(0, port)

		require.NoError(t, err)
		defer got.Close()
		assert.Equal(t, "127.0.0.1:"+strconv.Itoa(port), got.Addr().String())
	})
	t.Run("when no port is set and the last port is taken, listens on another free port", func(t *testing.T) {
		_, port := taken(t)

		got, err := dashboard.Listen(0, port)

		require.NoError(t, err)
		defer got.Close()
		assert.NotEqual(t, port, got.Addr().(*net.TCPAddr).Port)
		assert.True(t, got.Addr().(*net.TCPAddr).IP.IsLoopback())
	})
}
