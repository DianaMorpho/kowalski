package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeTasks struct {
	calls []string
	input *facade.TaskStartInput
	err   error
	// closeErr fails closing after the task closed, as closing the session's decision items can.
	closeErr error
}

func (f *fakeTasks) List(ctx context.Context, direction, status string) ([]*facade.TaskView, error) {
	f.calls = append(f.calls, fmt.Sprintf("list %s %s", direction, status))
	return []*facade.TaskView{{TaskID: 1, Direction: "proj", Status: "active"}}, f.err
}

func (f *fakeTasks) Start(ctx context.Context, input *facade.TaskStartInput) (*facade.TaskStartView, error) {
	f.input = input
	if f.err != nil {
		return nil, f.err
	}
	return &facade.TaskStartView{TaskView: &facade.TaskView{TaskID: 1, Direction: input.Direction, ThreadRootID: "om_root"}}, nil
}

func (f *fakeTasks) Send(ctx context.Context, ref string, input *facade.TaskSendInput) (*facade.TaskSendView, error) {
	f.calls = append(f.calls, fmt.Sprintf("send %s %s %s reopen=%t", ref, input.Kind, input.Text, input.Reopen))
	if f.err != nil {
		return nil, f.err
	}
	return &facade.TaskSendView{TaskView: &facade.TaskView{TaskID: 1}, Kind: input.Kind, MessageID: "om_msg", Reopened: input.Reopen}, nil
}

func (f *fakeTasks) Reopen(ctx context.Context, ref string) (*facade.TaskReopenView, error) {
	f.calls = append(f.calls, "reopen "+ref)
	if f.err != nil {
		return nil, f.err
	}
	return &facade.TaskReopenView{TaskView: &facade.TaskView{TaskID: 1, Status: "active"}, From: "closed", Reopened: true, SessionResumed: true}, nil
}

func (f *fakeTasks) Refer(ctx context.Context, ref, externalRef string) (*facade.TaskView, error) {
	f.calls = append(f.calls, fmt.Sprintf("refer %s %s", ref, externalRef))
	if f.err != nil {
		return nil, f.err
	}
	return &facade.TaskView{TaskID: 1, ExternalRef: externalRef}, nil
}

func (f *fakeTasks) Close(ctx context.Context, ref, reason string) (*facade.TaskCloseView, error) {
	f.calls = append(f.calls, fmt.Sprintf("close %s %s", ref, reason))
	if f.err != nil {
		return nil, f.err
	}
	return &facade.TaskCloseView{TaskView: &facade.TaskView{TaskID: 1, Status: "closed"}, SessionClosed: true, ClosedItems: 2}, f.closeErr
}

// TestServerTasks covers:
// - when the tasks are listed, passes the direction and the status filter on and answers with the tasks
// - when a task starts, passes the body on and answers 201 with the task
// - when a message is sent to a task, passes the id, the kind and the text on, and a body without reopen does not reopen
// - when a message asks to reopen the task, passes reopen on and answers that the task was reopened
// - when a task is reopened, passes the id on and answers with the task, the status it had and whether its session resumed
// - when a task closes, answers with the task, and with the error of closing its items when that failed after
// - when the task is closed or kow lacks the setup, answers 409; when the input is bad, 400; when botmux fails, 502
// - when a request to the tasks has no token, answers 401; when a change comes from another origin, answers 403
func TestServerTasks(t *testing.T) {
	t.Run("when the tasks are listed, passes the direction and the status filter on and answers with the tasks", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/tasks?direction=proj&status=all", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		var views []*facade.TaskView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&views))
		assert.Equal(t, int64(1), views[0].TaskID)
		assert.Equal(t, []string{"list proj all"}, ts.tasks.calls)
	})
	t.Run("when a task starts, passes the body on and answers 201 with the task", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/tasks", `{"direction":"proj","title":"t","goal":"g","bot":"Claude","workingDir":"/work","extraContext":"x"}`)

		require.Equal(t, http.StatusCreated, response.StatusCode)
		assert.Equal(t, &facade.TaskStartInput{Direction: "proj", Title: "t", Goal: "g", Bot: "Claude", WorkingDir: "/work", ExtraContext: "x"}, ts.tasks.input)
	})
	t.Run("when a message is sent to a task, passes the id, the kind and the text on, and a body without reopen does not reopen", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/tasks/7/send", `{"text":"用方案 B","kind":"user_reply"}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"send 7 user_reply 用方案 B reopen=false"}, ts.tasks.calls)
		var answer map[string]any
		require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
		assert.NotContains(t, answer, "reopened")
	})
	t.Run("when a message asks to reopen the task, passes reopen on and answers that the task was reopened", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/tasks/7/send", `{"text":"接着做 US","kind":"user_reply","reopen":true}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"send 7 user_reply 接着做 US reopen=true"}, ts.tasks.calls)
		var answer facade.TaskSendView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
		assert.True(t, answer.Reopened)
	})
	t.Run("when a task is reopened, passes the id on and answers with the task, the status it had and whether its session resumed", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/tasks/7/reopen", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"reopen 7"}, ts.tasks.calls)
		var answer facade.TaskReopenView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
		assert.Equal(t, "active", answer.Status)
		assert.Equal(t, "closed", answer.From)
		assert.True(t, answer.Reopened)
		assert.True(t, answer.SessionResumed)
	})
	t.Run("when a task closes, answers with the task, and with the error of closing its items when that failed after", func(t *testing.T) {
		ts := newTestServer(t)
		ts.tasks.closeErr = errors.New("closing the decision items failed")

		response := ts.request(t, http.MethodPost, "/api/tasks/7/close", `{"reason":"done"}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		var answer struct {
			Status        string `json:"status"`
			SessionClosed bool   `json:"sessionClosed"`
			ClosedItems   int    `json:"closedItems"`
			Error         string `json:"error"`
		}
		require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
		assert.Equal(t, "closed", answer.Status)
		assert.True(t, answer.SessionClosed)
		assert.Equal(t, 2, answer.ClosedItems)
		assert.Equal(t, "closing the decision items failed", answer.Error)
		assert.Equal(t, []string{"close 7 done"}, ts.tasks.calls)
	})
	t.Run("when the task is closed or kow lacks the setup, answers 409; when the input is bad, 400; when botmux fails, 502", func(t *testing.T) {
		for err, status := range map[error]int{
			model.ErrTaskClosed:       http.StatusConflict,
			model.ErrTaskChanged:      http.StatusConflict,
			model.ErrNoWorkChat:       http.StatusConflict,
			model.ErrUnknownSendKind:  http.StatusBadRequest,
			model.ErrBotmuxCallFailed: http.StatusBadGateway,
		} {
			ts := newTestServer(t)
			ts.tasks.err = err

			response := ts.request(t, http.MethodPost, "/api/tasks/7/send", `{"text":"x"}`)

			assert.Equal(t, status, response.StatusCode, err.Error())
		}
	})
	t.Run("when a request to the tasks has no token, answers 401; when a change comes from another origin, answers 403", func(t *testing.T) {
		ts := newTestServer(t)

		anonymous, err := http.NewRequest(http.MethodGet, ts.URL+"/api/tasks", nil)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, ts.do(t, anonymous).StatusCode)
		foreign, err := http.NewRequest(http.MethodPost, ts.URL+"/api/tasks/7/close", nil)
		require.NoError(t, err)
		foreign.Header.Set("Authorization", "Bearer "+ts.token)
		foreign.Header.Set("Origin", "https://evil.example.com")
		assert.Equal(t, http.StatusForbidden, ts.do(t, foreign).StatusCode)
		assert.Empty(t, ts.tasks.calls)
	})
}
