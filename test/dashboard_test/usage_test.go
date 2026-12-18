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

// fakeUsageService reports one session's usage of today and of a week ago, so each window adds up differently.
type fakeUsageService struct {
	windows []model.UsageWindow
}

func (f *fakeUsageService) RecordSessionTokens(ctx context.Context, sessions []*model.Session) error {
	return nil
}

func (f *fakeUsageService) Report(ctx context.Context, window model.UsageWindow) (*model.UsageReport, error) {
	f.windows = append(f.windows, window)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	return model.BuildUsageReport(&model.UsageInput{
		Window: window,
		Now:    now,
		Prices: model.NewPriceTable(nil),
		SessionRows: []*model.SessionUsageRow{
			{Day: "2026-12-15", SessionID: "s1", Model: "claude-opus-5-5", BotAppID: "cli_claude", BotName: "Claude", Tokens: model.TokenCounts{Input: 1_000_000}},
			{Day: "2026-12-08", SessionID: "s1", Model: "claude-opus-5-5", BotAppID: "cli_claude", BotName: "Claude", Tokens: model.TokenCounts{Input: 2_000_000}},
		},
		CallRows: []*model.LLMCallUsageRow{
			{Day: "2026-12-15", Purpose: model.LLMPurposeTriage, CLI: "agy", Model: "gemini-4-neon", Calls: 1, Estimated: true, Tokens: model.TokenCounts{Input: 10}},
			{Day: "2026-12-15", Purpose: model.LLMPurposeGrade, CLI: "agy", Calls: 1, Tokens: model.TokenCounts{Input: 5}},
		},
		MonthlyBudgetUSD: 100,
	}), nil
}

// TestUsageAPI covers:
// - when the request carries no token, answers 401 without reporting
// - when the window is today, answers the day's usage with the summary, the roles, the purposes, the models and the days
// - when a call named no model, answers its usage by model under its CLI and names the CLI in the summary
// - when the window is 30d, adds up the usage of the older day too
// - when no window is given, reports the default 7d
// - when the window is unknown, answers 400
// - when the dashboard serves no usage, answers 404
func TestUsageAPI(t *testing.T) {
	t.Run("when the request carries no token, answers 401 without reporting", func(t *testing.T) {
		ts := newTestServer(t)

		response, err := http.Get(ts.URL + "/api/usage?window=today")
		require.NoError(t, err)
		defer response.Body.Close()

		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
		assert.Empty(t, ts.usage.windows)
	})
	t.Run("when the window is today, answers the day's usage with the summary, the roles, the purposes, the models and the days", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/usage?window=today", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		var view facade.UsageView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&view))
		assert.Equal(t, "today", view.Window)
		assert.Equal(t, int64(1_000_015), view.Summary.Tokens.Total)
		assert.InDelta(t, 4.0, view.Summary.CostUSD, 1e-9)
		assert.InDelta(t, 0.12, view.Summary.BudgetRatio, 1e-9, "the budget counts the month so far, the 12-08 usage too")
		assert.Equal(t, []string{"gemini-4-neon"}, view.Summary.UnpricedModels)
		assert.Equal(t, int64(10), view.Summary.EstimatedTokens)
		require.Len(t, view.ByRole, 3)
		assert.Equal(t, "daemon", view.ByRole[0].Role)
		require.Len(t, view.ByDaemonPurpose, 7)
		assert.Equal(t, "triage", view.ByDaemonPurpose[0].Purpose)
		assert.Equal(t, int64(1), view.ByDaemonPurpose[0].Calls)
		require.Len(t, view.ByModel, 3)
		assert.Equal(t, "claude-opus-5-5", view.ByModel[0].Model)
		require.NotNil(t, view.ByModel[0].Price)
		assert.Nil(t, view.ByModel[1].Price)
		require.Len(t, view.Daily, 1)
		assert.Equal(t, int64(1_000_000), view.Daily[0].Worker.Tokens)
		require.Len(t, view.TopSessions, 1)
		assert.Equal(t, "s1", view.TopSessions[0].SessionID)
	})
	t.Run("when a call named no model, answers its usage by model under its CLI and names the CLI in the summary", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/usage?window=today", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		var view struct {
			Summary struct {
				UnpricedModels   []string `json:"unpricedModels"`
				UnnamedModelCLIs []string `json:"unnamedModelClis"`
			} `json:"summary"`
			ByModel []struct {
				Model string `json:"model"`
				CLI   string `json:"cli"`
			} `json:"byModel"`
		}
		require.NoError(t, json.NewDecoder(response.Body).Decode(&view))
		assert.Equal(t, []string{"agy"}, view.Summary.UnnamedModelCLIs)
		assert.Equal(t, []string{"gemini-4-neon"}, view.Summary.UnpricedModels)
		assert.Contains(t, view.ByModel, struct {
			Model string `json:"model"`
			CLI   string `json:"cli"`
		}{CLI: "agy"})
	})
	t.Run("when the window is 30d, adds up the usage of the older day too", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/usage?window=30d", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		var view facade.UsageView
		require.NoError(t, json.NewDecoder(response.Body).Decode(&view))
		assert.Equal(t, int64(3_000_015), view.Summary.Tokens.Total)
		assert.Len(t, view.Daily, 30)
	})
	t.Run("when no window is given, reports the default 7d", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/usage", "")

		require.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, []model.UsageWindow{model.UsageWindow7Days}, ts.usage.windows)
	})
	t.Run("when the window is unknown, answers 400", func(t *testing.T) {
		ts := newTestServer(t)

		response := ts.request(t, http.MethodGet, "/api/usage?window=week", "")

		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
		assert.Empty(t, ts.usage.windows)
	})
	t.Run("when the dashboard serves no usage, answers 404", func(t *testing.T) {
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

		response := ts.request(t, http.MethodGet, "/api/usage?window=today", "")

		assert.Equal(t, http.StatusNotFound, response.StatusCode)
	})
}
