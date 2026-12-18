package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/dashboard"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// fakeWorklogService reports one session's effort of 2026-12-16, and syncs only when syncConfigured is set.
type fakeWorklogService struct {
	queries        []*model.WorklogQuery
	syncConfigured bool
	modes          []model.WorklogSyncMode
	worklogs       []json.RawMessage
}

func (f *fakeWorklogService) Report(ctx context.Context, query *model.WorklogQuery) (*model.WorklogReport, error) {
	f.queries = append(f.queries, query)
	r, err := model.NewWorklogRange(query.Window, query.From, query.To, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, err
	}
	return model.BuildWorklog(&model.WorklogInput{
		Range:  r,
		Prices: model.NewPriceTable(nil),
		Impact: &model.MissionImpact{},
		Efforts: []*model.SessionDayEffort{
			{Day: "2026-12-16", SessionID: "s1", EffortTotals: model.EffortTotals{User: 5 * time.Minute, Agent: 20 * time.Minute, Interactions: 1}, Source: model.EffortEstimated},
		},
		SyncConfigured: f.syncConfigured,
	}), nil
}

func (f *fakeWorklogService) SyncConfigured() bool {
	return f.syncConfigured
}

func (f *fakeWorklogService) Sync(ctx context.Context, mode model.WorklogSyncMode, worklog json.RawMessage) (*model.WorklogSyncResult, error) {
	f.modes, f.worklogs = append(f.modes, mode), append(f.worklogs, worklog)
	return &model.WorklogSyncResult{OK: true, Mode: mode, Summary: "1 issue", Items: []*model.WorklogSyncItem{{Direction: "billing", ExternalRef: "PROJ-1", Action: "update", Status: "planned"}}}, nil
}

// TestWorklogAPI covers:
// - when the worklog is asked for, passes the window and the days on and answers the worklog
// - when the days are bad, answers 400
// - when the sync is asked for, passes the window, the days and apply on, hands the sync the worklog as the dashboard shows it, and answers what it did
// - when no sync command is set, answers 409 without syncing
// - when the dashboard serves no worklog, answers 404
func TestWorklogAPI(t *testing.T) {
	t.Run("when the worklog is asked for, passes the window and the days on and answers the worklog", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/worklog?window=7d&from=2026-12-15&to=2026-12-16", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []*model.WorklogQuery{{Window: "7d", From: "2026-12-15", To: "2026-12-16"}}, ts.worklog.queries)
		var view facade.WorklogView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&view))
		assert.Equal(t, "custom", view.Window)
		assert.Equal(t, "2026-12-15", view.From)
		assert.Equal(t, int64(25*time.Minute/time.Millisecond), view.Totals.TotalDurationMs)
		require.Len(t, view.Daily, 2)
		require.Len(t, view.ByDirection, 1)
		assert.Equal(t, model.UnassignedDirectionName, view.ByDirection[0].DirectionName)
		assert.NotNil(t, view.Impact)
	})
	t.Run("when the days are bad, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		badDay := ts.request(t, http.MethodGet, "/api/worklog?from=2026-13-01", "")
		badWindow := ts.request(t, http.MethodGet, "/api/worklog?window=week", "")

		assert.Equal(t, http.StatusBadRequest, badDay.StatusCode)
		assert.Equal(t, http.StatusBadRequest, badWindow.StatusCode)
	})
	t.Run("when the sync is asked for, passes the window, the days and apply on, hands the sync the worklog as the dashboard shows it, and answers what it did", func(t *testing.T) {
		ts := newTestServer(t)
		ts.worklog.syncConfigured = true

		response := ts.request(t, http.MethodPost, "/api/worklog/sync", `{"window":"today","from":"","to":"","apply":true}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []*model.WorklogQuery{{Window: "today"}}, ts.worklog.queries)
		assert.Equal(t, []model.WorklogSyncMode{model.WorklogSyncApply}, ts.worklog.modes)
		var sent facade.WorklogView
		require.NoError(t, json.Unmarshal(ts.worklog.worklogs[0], &sent))
		assert.Equal(t, "today", sent.Window)
		assert.True(t, sent.SyncConfigured)
		var view facade.WorklogSyncView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&view))
		assert.Equal(t, &facade.WorklogSyncView{OK: true, Mode: "apply", Summary: "1 issue", Items: []*facade.WorklogSyncItemView{
			{Direction: "billing", ExternalRef: "PROJ-1", Action: "update", Status: "planned"},
		}}, &view)
	})
	t.Run("when no sync command is set, answers 409 without syncing", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPost, "/api/worklog/sync", `{"window":"today"}`)

		assert.Equal(t, http.StatusConflict, response.StatusCode)
		var body map[string]string
		require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
		assert.Contains(t, body["error"], "worklog_sync_cmd")
		assert.Empty(t, ts.worklog.modes)
	})
	t.Run("when the dashboard serves no worklog, answers 404", func(t *testing.T) {
		store := dashboardauth.Store{Dir: t.TempDir()}
		server, err := dashboard.New(dashboard.Facades{Health: fakeHealth{}}, store)
		require.NoError(t, err)
		ts := &testServer{server: server, store: store}
		ts.token, err = store.Token()
		require.NoError(t, err)
		ts.Server = httptest.NewServer(server.Handler())
		t.Cleanup(func() {
			_ = server.Shutdown()
			ts.Close()
		})

		get := ts.request(t, http.MethodGet, "/api/worklog", "")
		sync := ts.request(t, http.MethodPost, "/api/worklog/sync", `{}`)

		assert.Equal(t, http.StatusNotFound, get.StatusCode)
		assert.Equal(t, http.StatusNotFound, sync.StatusCode)
	})
}

// TestExternalRefAPI covers:
// - when a direction is patched with an external ref, ties it, and an empty ref clears it
// - when a task is patched with an external ref, passes the task and the ref on and answers the task
// - when a task patch names no external ref, answers 400 without a change
// - when the ref is bad, answers 400
func TestExternalRefAPI(t *testing.T) {
	t.Run("when a direction is patched with an external ref, ties it, and an empty ref clears it", func(t *testing.T) {
		ts := newTestServer(t)

		tied := ts.request(t, http.MethodPatch, "/api/directions/billing", `{"externalRef":"PROJ-1"}`)
		cleared := ts.request(t, http.MethodPatch, "/api/directions/billing", `{"externalRef":""}`)

		require.Equal(t, http.StatusOK, tied.StatusCode)
		require.Equal(t, http.StatusOK, cleared.StatusCode)
		var view facade.DirectionView
		require.NoError(t, json.NewDecoder(tied.Body).Decode(&view))
		assert.Equal(t, "PROJ-1", view.ExternalRef)
		assert.Contains(t, ts.directions.calls, "refer billing PROJ-1")
		assert.Contains(t, ts.directions.calls, "refer billing ")
	})
	t.Run("when a task is patched with an external ref, passes the task and the ref on and answers the task", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPatch, "/api/tasks/7", `{"externalRef":"https://tracker.example.com/PROJ-2"}`)

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []string{"refer 7 https://tracker.example.com/PROJ-2"}, ts.tasks.calls)
		var view facade.TaskView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&view))
		assert.Equal(t, "https://tracker.example.com/PROJ-2", view.ExternalRef)
	})
	t.Run("when a task patch names no external ref, answers 400 without a change", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodPatch, "/api/tasks/7", `{"title":"x"}`)

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
		assert.Empty(t, ts.tasks.calls)
	})
	t.Run("when the ref is bad, answers 400", func(t *testing.T) {
		ts := newTestServer(t)
		ts.tasks.err = model.ErrBadExternalRef

		response := ts.request(t, http.MethodPatch, "/api/tasks/7", `{"externalRef":"ftp://x"}`)

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	})
}
