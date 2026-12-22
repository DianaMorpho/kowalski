package dashboard

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/facade"
)

type stubBackendAPI struct {
	status *facade.BackendStatusView
	result *facade.BackendSwitchResultView
	got    string
}

func (s *stubBackendAPI) Status(context.Context) (*facade.BackendStatusView, error) {
	return s.status, nil
}

func (s *stubBackendAPI) Switch(_ context.Context, input *facade.BackendSwitchInput) (*facade.BackendSwitchResultView, error) {
	s.got = input.Profile
	return s.result, nil
}

func TestBackendRoutes(t *testing.T) {
	store := dashboardauth.Store{Dir: t.TempDir()}
	token, err := store.Token()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	stub := &stubBackendAPI{
		status: &facade.BackendStatusView{
			Active: "alpha",
			Profiles: []*facade.BackendProfileView{
				{ID: "alpha", Label: "Alpha"},
				{ID: "beta", Label: "Beta"},
			},
		},
		result: &facade.BackendSwitchResultView{OK: true, Active: "beta", Restarting: true, Message: "switched"},
	}
	srv, err := New(Facades{Backend: stub}, store)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18920/api/backend", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/backend = %d: %s", rec.Code, rec.Body.String())
	}

	body, _ := json.Marshal(map[string]string{"profile": "beta"})
	postReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18920/api/backend", bytes.NewReader(body))
	postReq.Header.Set("Authorization", "Bearer "+token)
	postReq.Header.Set("Origin", "http://127.0.0.1:18920")
	postRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/backend = %d: %s", postRec.Code, postRec.Body.String())
	}
	if stub.got != "beta" {
		t.Fatalf("expected switched profile beta, got %q", stub.got)
	}
}
