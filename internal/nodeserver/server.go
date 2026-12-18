// Package nodeserver serves the node API: the kow nodes on other machines report their botmux sessions to it and take
// the commands for them. It is apart from the dashboard, which answers only this machine, and takes only the node
// token.
package nodeserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/nodeauth"
	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	// maxReportBytes is the largest report a node may send; a node's first report carries the history of its open
	// sessions.
	maxReportBytes    = 64 << 20
	maxAckBytes       = 64 << 10
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
	bearerPrefix      = "Bearer "
)

var errUnauthorized = errors.New("the node API takes only the token kow node token prints")

// TokenReader reads the node token; the server reads it on each request, so a rotated token counts at once.
type TokenReader interface {
	ReadToken() (string, error)
}

type Server struct {
	nodes   *facade.NodeFacade
	tokens  TokenReader
	handler http.Handler

	mu         sync.Mutex
	httpServer *http.Server
}

func New(nodes *facade.NodeFacade, tokens TokenReader) *Server {
	s := &Server{nodes: nodes, tokens: tokens}
	s.handler = s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func Listen(address string) (net.Listener, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen for the kow nodes on %s: %w", address, err)
	}
	return listener, nil
}

// Serve serves until Shutdown.
func (s *Server) Serve(listener net.Listener) error {
	s.mu.Lock()
	s.httpServer = &http.Server{Handler: s.handler, ReadHeaderTimeout: readHeaderTimeout}
	server := s.httpServer
	s.mu.Unlock()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) Shutdown() error {
	s.mu.Lock()
	server := s.httpServer
	s.mu.Unlock()
	if server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return server.Shutdown(ctx)
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/node/health", s.handleHealth)
	mux.HandleFunc("POST /api/node/sync", s.handleSync)
	mux.HandleFunc("POST /api/node/commands/{id}/ack", s.handleAck)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, errorBody{Error: "no such API"})
	})
	return s.guard(mux)
}

// guard lets a request through only with the node token as a Bearer header.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		token, err := s.tokens.ReadToken()
		given, found := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
		if err != nil || !found || !nodeauth.SameToken(strings.TrimSpace(given), token) {
			writeJSON(w, http.StatusUnauthorized, errorBody{Error: errUnauthorized.Error()})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	var input facade.NodeSyncInput
	if !readBody(w, r, maxReportBytes, &input) {
		return
	}
	view, err := s.nodes.Sync(r.Context(), &input)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAck(w http.ResponseWriter, r *http.Request) {
	var input facade.NodeAckInput
	if !readBody(w, r, maxAckBytes, &input) {
		return
	}
	view, err := s.nodes.AckCommand(r.Context(), r.PathValue("id"), &input)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type errorBody struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(into); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "read request body: " + err.Error()})
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch facade.KindOf(err) {
	case facade.ErrorNotFound:
		status = http.StatusNotFound
	case facade.ErrorConflict:
		status = http.StatusConflict
	case facade.ErrorBadInput:
		status = http.StatusBadRequest
	case facade.ErrorUpstream:
		status = http.StatusBadGateway
	}
	writeJSON(w, status, errorBody{Error: err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
