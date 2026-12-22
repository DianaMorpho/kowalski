package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	maxBodyBytes      = 1 << 20
	notesHistoryLimit = 20
	heartbeatInterval = 25 * time.Second
	streamRetryMillis = 3000
	commentSource     = "dashboard"
	ReloadTokenPath   = "/api/auth/reload"
)

var (
	errEmptyStoredToken = errors.New("the stored dashboard token is empty")
	errNotLoopback      = errors.New("the dashboard answers only requests to 127.0.0.1 or localhost")
	errCrossOrigin      = errors.New("requests that change something must come from a dashboard page")
	errUnauthorized     = errors.New("log in with the link kow dashboard prints")
	errNotesSyncing     = errors.New("the notes of this direction are being written")
	errNoTaskChange     = errors.New("say what to change: only externalRef changes on a task")
)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/queue", s.handleQueue)
	mux.HandleFunc("POST /api/queue/status", s.handleQueueStatus)
	mux.HandleFunc("POST /api/queue/{sessionId}/{messageId}/status", s.handleQueueStatus)
	mux.HandleFunc("POST /api/queue/reply", s.handleQueueReply)
	mux.HandleFunc("POST /api/queue/{sessionId}/{messageId}/reply", s.handleQueueReply)
	mux.HandleFunc("GET /api/directions", s.handleListDirections)
	mux.HandleFunc("POST /api/directions", s.handleAddDirection)
	mux.HandleFunc("PATCH /api/directions/{name}", s.handleChangeDirection)
	mux.HandleFunc("DELETE /api/directions/{name}", s.handleRemoveDirection)
	mux.HandleFunc("POST /api/directions/{name}/assign", s.handleAssign)
	mux.HandleFunc("POST /api/directions/{name}/unassign", s.handleUnassign)
	mux.HandleFunc("POST /api/directions/{name}/sessions", s.handleStartSession)
	mux.HandleFunc("GET /api/directions/{name}/notes", s.handleNotes)
	mux.HandleFunc("GET /api/directions/{name}/notes/diff", s.handleNotesDiff)
	mux.HandleFunc("POST /api/directions/{name}/notes/sync", s.handleNotesSync)
	mux.HandleFunc("GET /api/directions/{name}/comments", s.handleListComments)
	mux.HandleFunc("POST /api/directions/{name}/comments", s.handleAddComment)
	mux.HandleFunc("PATCH /api/comments/{id}", s.handleEditComment)
	mux.HandleFunc("DELETE /api/comments/{id}", s.handleDeleteComment)
	mux.HandleFunc("POST /api/comments/{id}/resolve", s.handleResolveComment)
	mux.HandleFunc("GET /api/sessions", s.handleSessions)
	mux.HandleFunc("GET /api/bots", s.handleBots)
	mux.HandleFunc("GET /api/sessions/{sessionId}/messages", s.handleSessionMessages)
	if s.api.Tasks != nil {
		mux.HandleFunc("GET /api/tasks", s.handleListTasks)
		mux.HandleFunc("POST /api/tasks", s.handleStartTask)
		mux.HandleFunc("POST /api/tasks/{id}/send", s.handleSendTask)
		mux.HandleFunc("POST /api/tasks/{id}/close", s.handleCloseTask)
		mux.HandleFunc("POST /api/tasks/{id}/reopen", s.handleReopenTask)
		mux.HandleFunc("PATCH /api/tasks/{id}", s.handleReferTask)
	}
	if s.api.Usage != nil {
		mux.HandleFunc("GET /api/usage", s.handleUsage)
	}
	if s.api.Worklog != nil {
		mux.HandleFunc("GET /api/worklog", s.handleWorklog)
		mux.HandleFunc("POST /api/worklog/sync", s.handleWorklogSync)
	}
	if s.api.Backend != nil {
		mux.HandleFunc("GET /api/backend", s.handleBackendStatus)
		mux.HandleFunc("POST /api/backend", s.handleBackendSwitch)
	}
	mux.HandleFunc("POST "+ReloadTokenPath, s.handleReloadToken)
	mux.HandleFunc("/", s.handleOther)
	return s.guard(mux)
}

// guard answers only requests addressed to this machine; it lets the API through only with the token, as a Bearer
// header or the login cookie, and lets a request that changes something through only from a dashboard page.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Frame-Options", "DENY")
		if !loopbackHost(r) {
			writeJSON(w, http.StatusForbidden, errorBody{Error: errNotLoopback.Error()})
			return
		}
		if !safeMethod(r.Method) && !sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, errorBody{Error: errCrossOrigin.Error()})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != ReloadTokenPath {
			header.Set("Cache-Control", "no-store")
			if !s.token.matches(bearerToken(r)) && !s.token.matches(cookieToken(r)) {
				writeJSON(w, http.StatusUnauthorized, errorBody{Error: errUnauthorized.Error()})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// handleOther serves the page for any GET outside the API, and says the API has no such route otherwise.
func (s *Server) handleOther(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/"):
		writeJSON(w, http.StatusNotFound, errorBody{Error: "no such API"})
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		s.handleUI(w, r)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, errorBody{Error: "method not allowed"})
	}
}

type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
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

func readBody(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := decoder.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "read request body: " + err.Error()})
		return false
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.api.Health.Health(r.Context()))
}

func (s *Server) handleQueue(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	unassigned, _ := strconv.ParseBool(query.Get("unassigned"))
	view, err := s.api.Decisions.Queue(r.Context(), &facade.QueueInput{
		Status:     query.Get("status"),
		Group:      query.Get("needs"),
		Direction:  query.Get("direction"),
		Unassigned: unassigned,
		Text:       query.Get("q"),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type statusBody struct {
	SessionID string `json:"sessionId"`
	MessageID string `json:"messageId"`
	Status    string `json:"status"`
}

func (s *Server) handleQueueStatus(w http.ResponseWriter, r *http.Request) {
	var body statusBody
	if !readBody(w, r, &body) {
		return
	}
	if sessionID := r.PathValue("sessionId"); sessionID != "" {
		body.SessionID, body.MessageID = sessionID, r.PathValue("messageId")
	}
	view, err := s.api.Decisions.SetStatus(r.Context(), body.SessionID, body.MessageID, body.Status)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type replyBody struct {
	SessionID string `json:"sessionId"`
	MessageID string `json:"messageId"`
	Text      string `json:"text"`
}

// handleQueueReply gives the user's reply to the item's session; the item leaves the queue only once botmux took it.
func (s *Server) handleQueueReply(w http.ResponseWriter, r *http.Request) {
	var body replyBody
	if !readBody(w, r, &body) {
		return
	}
	if sessionID := r.PathValue("sessionId"); sessionID != "" {
		body.SessionID, body.MessageID = sessionID, r.PathValue("messageId")
	}
	view, err := s.api.Decisions.Reply(r.Context(), body.SessionID, body.MessageID, body.Text)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleListDirections(w http.ResponseWriter, r *http.Request) {
	views, err := s.api.Directions.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

type directionBody struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	ExternalRef *string `json:"externalRef"`
}

func (s *Server) handleAddDirection(w http.ResponseWriter, r *http.Request) {
	var body directionBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Directions.Add(r.Context(), deref(body.Name), deref(body.Description))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

// handleChangeDirection renames the direction and changes its description, each only when the body has it.
func (s *Server) handleChangeDirection(w http.ResponseWriter, r *http.Request) {
	var body directionBody
	if !readBody(w, r, &body) {
		return
	}
	name := r.PathValue("name")
	view, err := s.api.Directions.Get(r.Context(), name)
	if body.Name != nil && *body.Name != name && err == nil {
		view, err = s.api.Directions.Rename(r.Context(), name, *body.Name)
	}
	if body.Description != nil && err == nil {
		view, err = s.api.Directions.Describe(r.Context(), view.Name, *body.Description)
	}
	if body.ExternalRef != nil && err == nil {
		view, err = s.api.Directions.Refer(r.Context(), view.Name, *body.ExternalRef)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleRemoveDirection(w http.ResponseWriter, r *http.Request) {
	if err := s.api.Directions.Remove(r.Context(), r.PathValue("name")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type sessionsBody struct {
	SessionIDs []string `json:"sessionIds"`
}

func (s *Server) handleAssign(w http.ResponseWriter, r *http.Request) {
	var body sessionsBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Directions.Assign(r.Context(), r.PathValue("name"), body.SessionIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleUnassign(w http.ResponseWriter, r *http.Request) {
	var body sessionsBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Directions.Unassign(r.Context(), r.PathValue("name"), body.SessionIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type startSessionBody struct {
	BotAppID   string `json:"botAppId"`
	WorkingDir string `json:"workingDir"`
	Title      string `json:"title"`
	// Prompt is the task the session works on.
	Prompt string `json:"prompt"`
}

func (s *Server) handleStartSession(w http.ResponseWriter, r *http.Request) {
	var body startSessionBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Directions.StartSession(r.Context(), r.PathValue("name"), body.BotAppID, body.WorkingDir, body.Title, body.Prompt)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

type notesBody struct {
	*facade.NotesView
	History []*facade.NoteCommitView `json:"history"`
	// HistoryError says why the notes come without their git history.
	HistoryError string `json:"historyError,omitempty"`
}

func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	notes, err := s.api.Directions.Notes(r.Context(), name)
	if err != nil {
		writeError(w, err)
		return
	}
	body := &notesBody{NotesView: notes, History: []*facade.NoteCommitView{}}
	history, err := s.api.Directions.NotesHistory(r.Context(), name, notesHistoryLimit)
	if err != nil {
		body.HistoryError = err.Error()
	} else {
		body.History = history
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleNotesDiff(w http.ResponseWriter, r *http.Request) {
	commit := r.URL.Query().Get("commit")
	diff, err := s.api.Directions.NotesDiff(r.Context(), r.PathValue("name"), commit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"commit": commit, "diff": diff})
}

// handleNotesSync writes the direction's notes now and answers when they are written. The writing goes on when the
// browser leaves, and stops only when the server shuts down.
func (s *Server) handleNotesSync(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.startSync(name) {
		writeJSON(w, http.StatusConflict, errorBody{Error: errNotesSyncing.Error()})
		return
	}
	defer s.endSync(name)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	view, err := s.api.Directions.UpdateNotes(ctx, name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleListComments(w http.ResponseWriter, r *http.Request) {
	withResolved, _ := strconv.ParseBool(r.URL.Query().Get("all"))
	views, err := s.api.Directions.ListNoteComments(r.Context(), r.PathValue("name"), withResolved)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

type commentBody struct {
	Quote string `json:"quote"`
	// QuotePrefix and QuoteSuffix are the words right before and after the quote on the page.
	QuotePrefix string `json:"quotePrefix"`
	QuoteSuffix string `json:"quoteSuffix"`
	Body        string `json:"body"`
}

func (s *Server) handleAddComment(w http.ResponseWriter, r *http.Request) {
	var body commentBody
	if !readBody(w, r, &body) {
		return
	}
	quote := facade.NoteQuoteInput{Text: body.Quote, Prefix: body.QuotePrefix, Suffix: body.QuoteSuffix}
	view, err := s.api.Directions.AddNoteComment(r.Context(), r.PathValue("name"), commentSource, quote, body.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

type editCommentBody struct {
	Body string `json:"body"`
}

func (s *Server) handleEditComment(w http.ResponseWriter, r *http.Request) {
	id, ok := commentID(w, r)
	if !ok {
		return
	}
	var body editCommentBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Directions.EditNoteComment(r.Context(), id, body.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	id, ok := commentID(w, r)
	if !ok {
		return
	}
	if err := s.api.Directions.DeleteNoteComment(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type resolveBody struct {
	Reply string `json:"reply"`
}

func (s *Server) handleResolveComment(w http.ResponseWriter, r *http.Request) {
	id, ok := commentID(w, r)
	if !ok {
		return
	}
	var body resolveBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Directions.ResolveNoteComment(r.Context(), id, body.Reply)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// commentID reads the comment id of the path, and answers 400 when it is not a number.
func commentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: fmt.Sprintf("comment id %q is not a number", r.PathValue("id"))})
		return 0, false
	}
	return id, true
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	view, err := s.api.Sessions.Board(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleBots(w http.ResponseWriter, r *http.Request) {
	views, err := s.api.Sessions.Bots(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	view, err := s.api.Usage.Usage(r.Context(), r.URL.Query().Get("window"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleWorklog(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	view, err := s.api.Worklog.Worklog(r.Context(), &facade.WorklogInput{Window: query.Get("window"), From: query.Get("from"), To: query.Get("to")})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleWorklogSync hands the worklog to the sync command, which only says what it would change unless apply is set.
func (s *Server) handleWorklogSync(w http.ResponseWriter, r *http.Request) {
	var input facade.WorklogSyncInput
	if !readBody(w, r, &input) {
		return
	}
	view, err := s.api.Worklog.Sync(r.Context(), &input)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleBackendStatus(w http.ResponseWriter, r *http.Request) {
	view, err := s.api.Backend.Status(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleBackendSwitch(w http.ResponseWriter, r *http.Request) {
	var input facade.BackendSwitchInput
	if !readBody(w, r, &input) {
		return
	}
	view, err := s.api.Backend.Switch(r.Context(), &input)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	views, err := s.api.Tasks.List(r.Context(), query.Get("direction"), query.Get("status"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleStartTask(w http.ResponseWriter, r *http.Request) {
	var body facade.TaskStartInput
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Tasks.Start(r.Context(), &body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) handleSendTask(w http.ResponseWriter, r *http.Request) {
	var body facade.TaskSendInput
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Tasks.Send(r.Context(), r.PathValue("id"), &body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleReopenTask(w http.ResponseWriter, r *http.Request) {
	view, err := s.api.Tasks.Reopen(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type referTaskBody struct {
	ExternalRef *string `json:"externalRef"`
}

// handleReferTask ties the task to an item outside Kowalski; an empty externalRef clears it.
func (s *Server) handleReferTask(w http.ResponseWriter, r *http.Request) {
	var body referTaskBody
	if !readBody(w, r, &body) {
		return
	}
	if body.ExternalRef == nil {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: errNoTaskChange.Error()})
		return
	}
	view, err := s.api.Tasks.Refer(r.Context(), r.PathValue("id"), *body.ExternalRef)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type closeTaskBody struct {
	Reason string `json:"reason"`
}

// handleCloseTask answers with the task once it is closed, also when closing the session's decision items failed after,
// which the answer's error says.
func (s *Server) handleCloseTask(w http.ResponseWriter, r *http.Request) {
	var body closeTaskBody
	if !readBody(w, r, &body) {
		return
	}
	view, err := s.api.Tasks.Close(r.Context(), r.PathValue("id"), body.Reason)
	if view == nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, closeTaskAnswer{TaskCloseView: view, Error: errorText(err)})
}

type closeTaskAnswer struct {
	*facade.TaskCloseView
	Error string `json:"error,omitempty"`
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Server) handleSessionMessages(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	view, err := s.api.Sessions.Messages(r.Context(), r.PathValue("sessionId"), query.Get("around"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleReloadToken is how kow dashboard rotate tells kow run about the new token: the request proves it can read the
// token file by carrying the token stored there, which the dashboard then takes.
func (s *Server) handleReloadToken(w http.ResponseWriter, r *http.Request) {
	stored, err := s.store.ReadToken()
	if err != nil || !dashboardauth.SameToken(bearerToken(r), stored) {
		writeJSON(w, http.StatusUnauthorized, errorBody{Error: errUnauthorized.Error()})
		return
	}
	if err := s.ReloadToken(); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleEvents streams the events as server-sent events until the browser leaves, the token changes or the server
// shuts down, with a comment line now and then so idle connections stay open.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	controller := http.NewResponseController(w)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	id := s.addStream(cancel)
	defer s.removeStream(id)
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "retry: %d\n\n", streamRetryMillis)
	writeEvent(w, "hello", map[string]time.Time{"at": time.Now()})
	if controller.Flush() != nil {
		return
	}
	events := s.api.Events.Subscribe(ctx)
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case event, open := <-events:
			if !open {
				return
			}
			writeEvent(w, event.Type, event)
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
		}
		if controller.Flush() != nil {
			return
		}
	}
}

func writeEvent(w io.Writer, eventType string, value any) {
	data, _ := json.Marshal(value)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, data)
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
