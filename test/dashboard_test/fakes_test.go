package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/component/eventbus"
	"github.com/DianaMorpho/kowalski/internal/dashboard"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeDirections struct {
	calls      []string
	quote      facade.NoteQuoteInput
	comments   []*facade.NoteCommentView
	historyErr error
	syncStart  chan struct{}
	syncDone   chan struct{}
}

func (f *fakeDirections) record(call string) {
	f.calls = append(f.calls, call)
}

func (f *fakeDirections) List(ctx context.Context) ([]*facade.DirectionView, error) {
	return []*facade.DirectionView{{Name: "proj", SessionIDs: []string{}}}, nil
}

func (f *fakeDirections) Get(ctx context.Context, name string) (*facade.DirectionView, error) {
	if name == "ghost" {
		return nil, model.ErrNotFound
	}
	return &facade.DirectionView{Name: name}, nil
}

func (f *fakeDirections) Add(ctx context.Context, name, description string) (*facade.DirectionView, error) {
	f.record("add " + name + " " + description)
	if name == "" {
		return nil, model.ErrEmptyName
	}
	return &facade.DirectionView{Name: name, Description: description}, nil
}

func (f *fakeDirections) Rename(ctx context.Context, name, newName string) (*facade.DirectionView, error) {
	f.record("rename " + name + " " + newName)
	return &facade.DirectionView{Name: newName}, nil
}

func (f *fakeDirections) Describe(ctx context.Context, name, description string) (*facade.DirectionView, error) {
	f.record("describe " + name + " " + description)
	return &facade.DirectionView{Name: name, Description: description}, nil
}

func (f *fakeDirections) Refer(ctx context.Context, name, ref string) (*facade.DirectionView, error) {
	f.record("refer " + name + " " + ref)
	return &facade.DirectionView{Name: name, ExternalRef: ref}, nil
}

func (f *fakeDirections) Remove(ctx context.Context, name string) error {
	f.record("remove " + name)
	return nil
}

func (f *fakeDirections) Assign(ctx context.Context, name string, sessionIDs []string) (*facade.AssignmentView, error) {
	f.record("assign " + name + " " + strings.Join(sessionIDs, ","))
	return &facade.AssignmentView{DirectionView: &facade.DirectionView{Name: name, SessionIDs: sessionIDs}}, nil
}

func (f *fakeDirections) StartSession(ctx context.Context, name, botAppID, workingDir, title, task string) (*facade.StartedSessionView, error) {
	f.record("start " + name + " " + botAppID + " " + workingDir + " " + title + " " + task)
	switch {
	case name == "ghost":
		return nil, model.ErrNotFound
	case workingDir == "relative":
		return nil, model.ErrRelativeWorkingDir
	case botAppID == "down":
		return nil, fmt.Errorf("start: %w: daemon_offline", model.ErrBotmuxCallFailed)
	}
	return &facade.StartedSessionView{SessionID: "s-new", HeadlessID: "hl_new", TriggerID: "trg_1", Direction: name, Title: title}, nil
}

func (f *fakeDirections) Unassign(ctx context.Context, name string, sessionIDs []string) (*facade.DirectionView, error) {
	f.record("unassign " + name + " " + strings.Join(sessionIDs, ","))
	return &facade.DirectionView{Name: name}, nil
}

func (f *fakeDirections) Notes(ctx context.Context, name string) (*facade.NotesView, error) {
	return &facade.NotesView{Direction: name, Written: true, Markdown: "# Notes", ObsidianURL: "obsidian://open?vault=notes&file=directions%2Fproj", OpenComments: []*facade.NoteCommentView{}}, nil
}

func (f *fakeDirections) NotesHistory(ctx context.Context, name string, limit int) ([]*facade.NoteCommitView, error) {
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return []*facade.NoteCommitView{{Hash: "abc123", Subject: "Update"}}, nil
}

func (f *fakeDirections) NotesDiff(ctx context.Context, name, commitHash string) (string, error) {
	return "diff of " + commitHash, nil
}

func (f *fakeDirections) UpdateNotes(ctx context.Context, name string) (*facade.NotesUpdateView, error) {
	f.record("sync " + name)
	if f.syncStart != nil {
		close(f.syncStart)
		<-f.syncDone
	}
	return &facade.NotesUpdateView{Direction: name, Items: 2, Written: true}, nil
}

func (f *fakeDirections) AddNoteComment(ctx context.Context, name, source string, quote facade.NoteQuoteInput, body string) (*facade.NoteCommentView, error) {
	f.record("comment " + name + " " + source + " " + quote.Text + " " + body)
	f.quote = quote
	if strings.TrimSpace(body) == "" {
		return nil, model.ErrEmptyComment
	}
	return &facade.NoteCommentView{ID: 7, Source: source, Quote: quote.Text, QuotePrefix: quote.Prefix, QuoteSuffix: quote.Suffix, Body: body, Status: "open"}, nil
}

// EditNoteComment knows comment 7, which is open, and comment 9, which is resolved.
func (f *fakeDirections) EditNoteComment(ctx context.Context, id int64, body string) (*facade.NoteCommentView, error) {
	f.record("edit " + strconv.FormatInt(id, 10) + " " + body)
	switch {
	case strings.TrimSpace(body) == "":
		return nil, model.ErrEmptyComment
	case id == 9:
		return nil, model.ErrCommentResolved
	case id != 7:
		return nil, model.ErrNotFound
	}
	return &facade.NoteCommentView{ID: id, Body: strings.TrimSpace(body), Status: "open"}, nil
}

// DeleteNoteComment knows comment 7, which is open, and comment 9, which is resolved.
func (f *fakeDirections) DeleteNoteComment(ctx context.Context, id int64) error {
	f.record("delete " + strconv.FormatInt(id, 10))
	switch id {
	case 7:
		return nil
	case 9:
		return model.ErrCommentResolved
	}
	return model.ErrNotFound
}

func (f *fakeDirections) ListNoteComments(ctx context.Context, name string, withResolved bool) ([]*facade.NoteCommentView, error) {
	if withResolved {
		f.record("comments " + name + " all")
	} else {
		f.record("comments " + name + " open")
	}
	return f.comments, nil
}

func (f *fakeDirections) ResolveNoteComment(ctx context.Context, id int64, reply string) (*facade.NoteCommentView, error) {
	f.record("resolve " + reply)
	if id != 7 {
		return nil, model.ErrNotFound
	}
	return &facade.NoteCommentView{ID: id, Status: "resolved", Reply: reply}, nil
}

type fakeDecisions struct {
	input      *facade.QueueInput
	statusArgs []string
	replyArgs  []string
}

func (f *fakeDecisions) Queue(ctx context.Context, input *facade.QueueInput) (*facade.QueueView, error) {
	f.input = input
	if input.Status == "bogus" {
		return nil, model.ErrUnknownFilter
	}
	return &facade.QueueView{Items: []*facade.QueueItemView{{SessionID: "s1", MessageID: "m1", Group: "decide"}}, GroupCounts: map[string]int{"decide": 1}, DirectionCounts: map[string]int{}}, nil
}

func (f *fakeDecisions) SetStatus(ctx context.Context, sessionID, messageID, status string) (*facade.DecisionItemStatusView, error) {
	f.statusArgs = []string{sessionID, messageID, status}
	if messageID == "ghost" {
		return nil, model.ErrNotFound
	}
	return &facade.DecisionItemStatusView{SessionID: sessionID, MessageID: messageID, Status: status}, nil
}

func (f *fakeDecisions) Reply(ctx context.Context, sessionID, messageID, text string) (*facade.ReplyView, error) {
	f.replyArgs = []string{sessionID, messageID, text}
	switch {
	case strings.TrimSpace(text) == "":
		return nil, model.ErrEmptyReply
	case sessionID == "chat":
		return nil, fmt.Errorf("%w: reply in the chat", model.ErrReplyUnsupported)
	case sessionID == "down":
		return nil, fmt.Errorf("reply: %w: daemon_offline", model.ErrBotmuxCallFailed)
	}
	status := &facade.DecisionItemStatusView{SessionID: sessionID, MessageID: messageID, Status: "handled"}
	return &facade.ReplyView{DecisionItemStatusView: status, TriggerID: "trg_1"}, nil
}

type fakeSessions struct {
	messagesArgs []any
}

func (f *fakeSessions) Board(ctx context.Context) (*facade.SessionBoardView, error) {
	return &facade.SessionBoardView{Sessions: []*facade.SessionView{{ID: "s1", State: "working"}}, UnreachableBotAppIDs: []string{}}, nil
}

func (f *fakeSessions) Bots(ctx context.Context) ([]*facade.BotView, error) {
	return []*facade.BotView{{BotAppID: "app-1", BotName: "Claude", CLI: "claude-code", WorkingDirs: []string{"/work"}}}, nil
}

func (f *fakeSessions) Messages(ctx context.Context, sessionID, aroundMessageID string, limit int) (*facade.SessionMessagesView, error) {
	f.messagesArgs = []any{sessionID, aroundMessageID, limit}
	return &facade.SessionMessagesView{SessionID: sessionID, TargetID: aroundMessageID, Messages: []*facade.SessionMessageView{}}, nil
}

type fakeHealth struct{}

func (fakeHealth) Health(ctx context.Context) *facade.HealthView {
	return &facade.HealthView{Home: "/h", PID: 1, LLM: &facade.LLMSettingsView{CLI: "agy"}, Botmux: &facade.BotmuxStatusView{Reachable: true}}
}

type testServer struct {
	*httptest.Server
	server     *dashboard.Server
	store      dashboardauth.Store
	token      string
	directions *fakeDirections
	decisions  *fakeDecisions
	sessions   *fakeSessions
	tasks      *fakeTasks
	usage      *fakeUsageService
	worklog    *fakeWorklogService
	bus        *eventbus.Bus
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	ts := &testServer{
		store:      dashboardauth.Store{Dir: t.TempDir()},
		directions: &fakeDirections{},
		decisions:  &fakeDecisions{},
		sessions:   &fakeSessions{},
		tasks:      &fakeTasks{},
		usage:      &fakeUsageService{},
		worklog:    &fakeWorklogService{},
		bus:        eventbus.New(),
	}
	server, err := dashboard.New(dashboard.Facades{
		Directions: ts.directions,
		Decisions:  ts.decisions,
		Sessions:   ts.sessions,
		Health:     fakeHealth{},
		Events:     &facade.EventFacade{EventService: &service_impl.EventServiceImpl{Subscriber: ts.bus}},
		Tasks:      ts.tasks,
		Usage:      &facade.UsageFacade{UsageService: ts.usage},
		Worklog:    &facade.WorklogFacade{WorklogService: ts.worklog},
	}, ts.store)
	require.NoError(t, err)
	ts.server = server
	ts.token, err = ts.store.Token()
	require.NoError(t, err)
	ts.Server = httptest.NewServer(server.Handler())
	t.Cleanup(func() {
		_ = server.Shutdown()
		ts.Close()
	})
	return ts
}

// request sends a request with the token as a Bearer header and, for a request that changes something, the
// dashboard's own origin.
func (ts *testServer) request(t *testing.T, method, path, body string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+ts.token)
	if method != http.MethodGet {
		request.Header.Set("Origin", ts.URL)
	}
	return ts.do(t, request)
}

func (ts *testServer) do(t *testing.T, request *http.Request) *http.Response {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { response.Body.Close() })
	return response
}
