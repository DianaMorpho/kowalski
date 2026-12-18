package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
)

const (
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
)

// Server is the local web dashboard: the embedded pages, and the API they call, which takes only requests that carry
// the login token and, when they change something, come from a dashboard page.
type Server struct {
	api     Facades
	store   dashboardauth.Store
	token   tokenHolder
	handler http.Handler
	// ctx is done when the server shuts down, so the event streams end before it waits for the open requests.
	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	streams    map[int]context.CancelFunc
	nextStream int
	syncing    map[string]bool
	httpServer *http.Server
}

// New reads the login token of the Kowalski home, storing a new one when there is none.
func New(api Facades, store dashboardauth.Store) (*Server, error) {
	token, err := store.Token()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		api:     api,
		store:   store,
		ctx:     ctx,
		cancel:  cancel,
		streams: map[int]context.CancelFunc{},
		syncing: map[string]bool{},
	}
	s.token.set(token)
	s.handler = s.routes()
	return s, nil
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

// Listen listens on 127.0.0.1: on port when it is set, else on the port the dashboard last used when it is free, else
// on any free port.
func Listen(port, lastPort int) (net.Listener, error) {
	if port > 0 {
		return listenLoopback(port)
	}
	if lastPort > 0 {
		if listener, err := listenLoopback(lastPort); err == nil {
			return listener, nil
		}
	}
	return listenLoopback(0)
}

func listenLoopback(port int) (net.Listener, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("listen for the dashboard: %w", err)
	}
	return listener, nil
}

// Serve stores the port of the listener for kow dashboard and serves until Shutdown.
func (s *Server) Serve(listener net.Listener) error {
	port := listener.Addr().(*net.TCPAddr).Port
	if err := s.store.SavePort(port); err != nil {
		listener.Close()
		return err
	}
	s.mu.Lock()
	s.httpServer = &http.Server{Handler: s.handler, ReadHeaderTimeout: readHeaderTimeout, BaseContext: func(net.Listener) context.Context { return s.ctx }}
	server := s.httpServer
	s.mu.Unlock()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown ends the event streams, then waits a few seconds for the other requests to finish.
func (s *Server) Shutdown() error {
	s.cancel()
	s.endStreams()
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

// ReloadToken takes the token stored in the Kowalski home and ends the event streams of the browsers that logged in
// with the old one.
func (s *Server) ReloadToken() error {
	token, err := s.store.ReadToken()
	if err != nil {
		return err
	}
	if token == "" {
		return errEmptyStoredToken
	}
	s.token.set(token)
	s.endStreams()
	return nil
}

func (s *Server) addStream(cancel context.CancelFunc) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextStream++
	s.streams[s.nextStream] = cancel
	return s.nextStream
}

func (s *Server) removeStream(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.streams, id)
}

func (s *Server) endStreams() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, cancel := range s.streams {
		cancel()
		delete(s.streams, id)
	}
}

// startSync marks the direction's notes as being written, and returns false when they already are.
func (s *Server) startSync(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.syncing[name] {
		return false
	}
	s.syncing[name] = true
	return true
}

func (s *Server) endSync(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.syncing, name)
}
