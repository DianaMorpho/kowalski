package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/dashboard"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type commentStack struct {
	*httptest.Server
	app   *app.App
	token string
}

// newCommentStack serves the dashboard of a new Kowalski home with a direction proj, as kow run does.
func newCommentStack(t *testing.T) *commentStack {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	initHome(t, home)
	a, err := app.Open(home, model.DefaultConfig())
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	_, err = a.DirectionFacade.Add(context.Background(), "proj", "")
	require.NoError(t, err)
	store := dashboardauth.Store{Dir: home}
	server, err := dashboard.New(dashboard.Facades{
		Directions: a.DirectionFacade,
		Decisions:  a.DecisionItemFacade,
		Sessions:   a.SessionFacade,
		Health:     a.HealthFacade,
		Events:     a.EventFacade,
	}, store)
	require.NoError(t, err)
	token, err := store.Token()
	require.NoError(t, err)
	stack := &commentStack{Server: httptest.NewServer(server.Handler()), app: a, token: token}
	t.Cleanup(func() {
		_ = server.Shutdown()
		stack.Close()
	})
	return stack
}

func (s *commentStack) send(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	var data map[string]any
	status := s.sendInto(t, method, path, body, &data)
	return status, data
}

func (s *commentStack) sendInto(t *testing.T, method, path, body string, into any) int {
	t.Helper()
	request, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Origin", s.URL)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		require.NoError(t, json.NewDecoder(response.Body).Decode(into))
	}
	return response.StatusCode
}

func (s *commentStack) addComment(t *testing.T, body string) int64 {
	t.Helper()
	status, data := s.send(t, http.MethodPost, "/api/directions/proj/comments", fmt.Sprintf(`{"quote":"告警","quotePrefix":"第二条","quoteSuffix":"要删","body":%q}`, body))
	require.Equal(t, http.StatusCreated, status)
	return int64(data["id"].(float64))
}

// openEvents opens the event stream and reads its hello.
func (s *commentStack) openEvents(t *testing.T) *bufio.Reader {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, s.URL+"/api/events", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+s.token)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	reader := bufio.NewReader(response.Body)
	require.Equal(t, "hello", nextEventType(t, reader))
	return reader
}

func nextEventType(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		if eventType, found := strings.CutPrefix(strings.TrimSpace(line), "event: "); found {
			return eventType
		}
	}
}

// keepSending runs send every 20 ms until the stream shows an event or a second passes, since the stream subscribes
// only after it sent hello.
func keepSending(t *testing.T, reader *bufio.Reader, send func(i int)) string {
	t.Helper()
	got := make(chan string, 1)
	go func() { got <- nextEventType(t, reader) }()
	for i := range 50 {
		send(i)
		select {
		case eventType := <-got:
			return eventType
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("the stream showed no event")
	return ""
}

func receive(t *testing.T, events <-chan *facade.EventView) []string {
	t.Helper()
	var types []string
	for {
		select {
		case event := <-events:
			types = append(types, event.Type)
		case <-time.After(100 * time.Millisecond):
			return types
		}
	}
}

// TestDashboardComments covers:
// - when a comment quotes words with the words around them, keeps them and lists them in the notes and the comments
// - when an open comment is edited, stores the body, answers the comment and tells listeners the notes changed
// - when an open comment is deleted, answers 204, lists it no more and tells listeners the notes changed
// - when the comment is resolved, editing or deleting answers 409, keeps it and tells listeners nothing
// - when there is no such comment, editing or deleting answers 404; when the edited body is blank, 400
// - when a comment is edited or deleted, the event stream shows notes.updated
func TestDashboardComments(t *testing.T) {
	t.Run("when a comment quotes words with the words around them, keeps them and lists them in the notes and the comments", func(t *testing.T) {
		s := newCommentStack(t)
		s.addComment(t, "改")

		_, notes := s.send(t, http.MethodGet, "/api/directions/proj/notes", "")
		var comments []map[string]any
		s.sendInto(t, http.MethodGet, "/api/directions/proj/comments", "", &comments)

		openComment := notes["openComments"].([]any)[0].(map[string]any)
		assert.Equal(t, []any{"告警", "第二条", "要删"}, []any{openComment["quote"], openComment["quotePrefix"], openComment["quoteSuffix"]})
		require.Len(t, comments, 1)
		assert.Equal(t, []any{"告警", "第二条", "要删"}, []any{comments[0]["quote"], comments[0]["quotePrefix"], comments[0]["quoteSuffix"]})
	})
	t.Run("when an open comment is edited, stores the body, answers the comment and tells listeners the notes changed", func(t *testing.T) {
		s := newCommentStack(t)
		id := s.addComment(t, "改")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		events := s.app.EventFacade.Subscribe(ctx)

		status, data := s.send(t, http.MethodPatch, fmt.Sprintf("/api/comments/%d", id), `{"body":" 只列 P0 "}`)

		assert.Equal(t, http.StatusOK, status)
		assert.Equal(t, []any{"只列 P0", "open", "第二条"}, []any{data["body"], data["status"], data["quotePrefix"]})
		assert.Equal(t, []string{"notes.updated"}, receive(t, events))
		views, err := s.app.DirectionFacade.ListNoteComments(context.Background(), "proj", false)
		require.NoError(t, err)
		assert.Equal(t, "只列 P0", views[0].Body)
	})
	t.Run("when an open comment is deleted, answers 204, lists it no more and tells listeners the notes changed", func(t *testing.T) {
		s := newCommentStack(t)
		id := s.addComment(t, "写错了")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		events := s.app.EventFacade.Subscribe(ctx)

		status, _ := s.send(t, http.MethodDelete, fmt.Sprintf("/api/comments/%d", id), "")

		assert.Equal(t, http.StatusNoContent, status)
		assert.Equal(t, []string{"notes.updated"}, receive(t, events))
		views, err := s.app.DirectionFacade.ListNoteComments(context.Background(), "proj", true)
		require.NoError(t, err)
		assert.Empty(t, views)
	})
	t.Run("when the comment is resolved, editing or deleting answers 409, keeps it and tells listeners nothing", func(t *testing.T) {
		s := newCommentStack(t)
		id := s.addComment(t, "改")
		status, _ := s.send(t, http.MethodPost, fmt.Sprintf("/api/comments/%d/resolve", id), `{"reply":"改好了"}`)
		require.Equal(t, http.StatusOK, status)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		events := s.app.EventFacade.Subscribe(ctx)

		editStatus, _ := s.send(t, http.MethodPatch, fmt.Sprintf("/api/comments/%d", id), `{"body":"别的"}`)
		deleteStatus, _ := s.send(t, http.MethodDelete, fmt.Sprintf("/api/comments/%d", id), "")

		assert.Equal(t, []int{http.StatusConflict, http.StatusConflict}, []int{editStatus, deleteStatus})
		assert.Empty(t, receive(t, events))
		views, err := s.app.DirectionFacade.ListNoteComments(context.Background(), "proj", true)
		require.NoError(t, err)
		require.Len(t, views, 1)
		assert.Equal(t, []string{"改", "resolved", "改好了"}, []string{views[0].Body, views[0].Status, views[0].Reply})
	})
	t.Run("when there is no such comment, editing or deleting answers 404; when the edited body is blank, 400", func(t *testing.T) {
		s := newCommentStack(t)
		id := s.addComment(t, "改")

		missingEdit, _ := s.send(t, http.MethodPatch, "/api/comments/999", `{"body":"改"}`)
		missingDelete, _ := s.send(t, http.MethodDelete, "/api/comments/999", "")
		blank, _ := s.send(t, http.MethodPatch, fmt.Sprintf("/api/comments/%d", id), `{"body":"  "}`)

		assert.Equal(t, []int{http.StatusNotFound, http.StatusNotFound, http.StatusBadRequest}, []int{missingEdit, missingDelete, blank})
	})
	t.Run("when a comment is edited or deleted, the event stream shows notes.updated", func(t *testing.T) {
		s := newCommentStack(t)
		edited := s.addComment(t, "改")
		deleted := make([]int64, 50)
		for i := range deleted {
			deleted[i] = s.addComment(t, fmt.Sprintf("写错了 %d", i))
		}

		editStream := s.openEvents(t)
		editEvent := keepSending(t, editStream, func(i int) {
			status, _ := s.send(t, http.MethodPatch, fmt.Sprintf("/api/comments/%d", edited), fmt.Sprintf(`{"body":"改 %d"}`, i))
			require.Equal(t, http.StatusOK, status)
		})
		deleteStream := s.openEvents(t)
		deleteEvent := keepSending(t, deleteStream, func(i int) {
			status, _ := s.send(t, http.MethodDelete, fmt.Sprintf("/api/comments/%d", deleted[i]), "")
			require.Equal(t, http.StatusNoContent, status)
		})

		assert.Equal(t, []string{"notes.updated", "notes.updated"}, []string{editEvent, deleteEvent})
	})
}
