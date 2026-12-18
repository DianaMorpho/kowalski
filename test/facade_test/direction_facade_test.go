package facade

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeDirectionService struct {
	name       string
	newName    string
	sessionIDs []string
	result     *model.Direction
	assignment *model.Assignment
	list       []*model.Direction
	updates    []*model.NotesUpdate
	snapshot   *model.NotesSnapshot
	comment    *model.NoteComment
	quote      model.NoteQuote
	commentID  int64
	body       string
	markdown   string
	source     model.NoteCommentSource
	limit      int
	start      *model.SessionStart
	err        error
}

func (s *fakeDirectionService) StartSession(ctx context.Context, name string, start *model.SessionStart) (*model.StartedSession, error) {
	s.name, s.start = name, start
	if s.err != nil {
		return nil, s.err
	}
	return &model.StartedSession{SessionID: "s-new", HeadlessID: "hl_new", TriggerID: "trg_1"}, nil
}

func (s *fakeDirectionService) UpdateNotes(ctx context.Context, name string) (*model.NotesUpdate, error) {
	s.name = name
	if s.err != nil {
		return nil, s.err
	}
	return s.updates[0], nil
}

func (s *fakeDirectionService) UpdateAllNotes(ctx context.Context) ([]*model.NotesUpdate, error) {
	return s.updates, s.err
}

func (s *fakeDirectionService) CompactNotes(ctx context.Context, name string) (*model.NotesUpdate, error) {
	s.name = name
	if s.err != nil {
		return nil, s.err
	}
	return s.updates[0], nil
}

func (s *fakeDirectionService) Notes(ctx context.Context, name string) (*model.NotesSnapshot, error) {
	s.name = name
	return s.snapshot, s.err
}

func (s *fakeDirectionService) ImportNotes(ctx context.Context, name, markdown string) (*model.NotesSnapshot, error) {
	s.name, s.markdown = name, markdown
	return s.snapshot, s.err
}

func (s *fakeDirectionService) NotesHistory(ctx context.Context, name string, limit int) ([]*model.NoteCommit, error) {
	s.name, s.limit = name, limit
	return []*model.NoteCommit{{Hash: "abc", ByKowalski: true}}, s.err
}

func (s *fakeDirectionService) NotesDiff(ctx context.Context, name, commitHash string) (string, error) {
	s.name = name
	return "diff " + commitHash, s.err
}

func (s *fakeDirectionService) AddNoteComment(ctx context.Context, name string, source model.NoteCommentSource, quote model.NoteQuote, body string) (*model.NoteComment, error) {
	s.name, s.source, s.quote = name, source, quote
	return s.comment, s.err
}

func (s *fakeDirectionService) EditNoteComment(ctx context.Context, id int64, body string) (*model.NoteComment, error) {
	s.commentID, s.body = id, body
	return s.comment, s.err
}

func (s *fakeDirectionService) DeleteNoteComment(ctx context.Context, id int64) error {
	s.commentID = id
	return s.err
}

func (s *fakeDirectionService) ListNoteComments(ctx context.Context, name string, withResolved bool) ([]*model.NoteComment, error) {
	s.name = name
	return []*model.NoteComment{s.comment}, s.err
}

func (s *fakeDirectionService) ResolveNoteComment(ctx context.Context, id int64, reply string) (*model.NoteComment, error) {
	return s.comment, s.err
}

func (s *fakeDirectionService) Add(ctx context.Context, name, description string) (*model.Direction, error) {
	s.name = name
	return s.result, s.err
}

func (s *fakeDirectionService) Rename(ctx context.Context, name, newName string) (*model.Direction, error) {
	s.name, s.newName = name, newName
	return s.result, s.err
}

func (s *fakeDirectionService) Describe(ctx context.Context, name, description string) (*model.Direction, error) {
	s.name = name
	return s.result, s.err
}

func (s *fakeDirectionService) Refer(ctx context.Context, name string, ref model.ExternalRef) (*model.Direction, error) {
	s.name = name
	return s.result, s.err
}

func (s *fakeDirectionService) Remove(ctx context.Context, name string) error {
	s.name = name
	return s.err
}

func (s *fakeDirectionService) Assign(ctx context.Context, name string, sessionIDs ...string) (*model.Assignment, error) {
	s.name, s.sessionIDs = name, sessionIDs
	return s.assignment, s.err
}

func (s *fakeDirectionService) Unassign(ctx context.Context, name string, sessionIDs ...string) (*model.Direction, error) {
	s.name, s.sessionIDs = name, sessionIDs
	return s.result, s.err
}

func (s *fakeDirectionService) Get(ctx context.Context, name string) (*model.Direction, error) {
	s.name = name
	return s.result, s.err
}

func (s *fakeDirectionService) List(ctx context.Context) ([]*model.Direction, error) {
	return s.list, s.err
}

func newTestFacade() (*facade.DirectionFacade, *fakeDirectionService) {
	direction := &model.Direction{Name: "billing", SessionIDs: []string{}}
	service := &fakeDirectionService{result: direction, assignment: &model.Assignment{Direction: direction}}
	return &facade.DirectionFacade{DirectionService: service}, service
}

// TestDirectionFacadeAdd covers:
// - when the name has surrounding spaces, passes the trimmed name to the service
func TestDirectionFacadeAdd(t *testing.T) {
	t.Run("when the name has surrounding spaces, passes the trimmed name to the service", func(t *testing.T) {
		f, service := newTestFacade()

		_, err := f.Add(context.Background(), "  billing ", "")

		require.NoError(t, err)
		assert.Equal(t, "billing", service.name)
	})
}

// TestDirectionFacadeRename covers:
// - when the names have surrounding spaces, passes both trimmed to the service
func TestDirectionFacadeRename(t *testing.T) {
	t.Run("when the names have surrounding spaces, passes both trimmed to the service", func(t *testing.T) {
		f, service := newTestFacade()

		_, err := f.Rename(context.Background(), " billing", "payments ")

		require.NoError(t, err)
		assert.Equal(t, "billing", service.name)
		assert.Equal(t, "payments", service.newName)
	})
}

// TestDirectionFacadeAssign covers:
// - when the ids have spaces, blanks and repeats, passes trimmed unique non-blank ids to the service
// - when the service moved sessions, returns the direction fields with the moved sessions
func TestDirectionFacadeAssign(t *testing.T) {
	t.Run("when the ids have spaces, blanks and repeats, passes trimmed unique non-blank ids to the service", func(t *testing.T) {
		f, service := newTestFacade()

		_, err := f.Assign(context.Background(), " billing ", []string{" sess-2", "", "  ", "sess-1 ", "sess-2"})

		require.NoError(t, err)
		assert.Equal(t, "billing", service.name)
		assert.Equal(t, []string{"sess-2", "sess-1"}, service.sessionIDs)
	})
	t.Run("when the service moved sessions, returns the direction fields with the moved sessions", func(t *testing.T) {
		f, service := newTestFacade()
		at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		service.assignment = &model.Assignment{
			Direction:     &model.Direction{Name: "billing", SessionIDs: []string{"sess-1"}, CreatedAt: at, UpdatedAt: at},
			MovedSessions: []*model.SessionMove{{SessionID: "sess-1", FromDirection: "infra"}},
		}

		got, err := f.Assign(context.Background(), "billing", []string{"sess-1"})

		require.NoError(t, err)
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, `{"name":"billing","description":"","sessionIds":["sess-1"],"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z","movedSessions":[{"sessionId":"sess-1","fromDirection":"infra"}]}`, string(data))
	})
}

// TestDirectionFacadeUnassign covers:
// - when the ids have spaces and blanks, passes trimmed non-blank ids to the service
func TestDirectionFacadeUnassign(t *testing.T) {
	t.Run("when the ids have spaces and blanks, passes trimmed non-blank ids to the service", func(t *testing.T) {
		f, service := newTestFacade()

		_, err := f.Unassign(context.Background(), "billing", []string{" sess-1 ", ""})

		require.NoError(t, err)
		assert.Equal(t, []string{"sess-1"}, service.sessionIDs)
	})
}

// TestDirectionFacadeRemove covers:
// - when the name has surrounding spaces, passes the trimmed name to the service
func TestDirectionFacadeRemove(t *testing.T) {
	t.Run("when the name has surrounding spaces, passes the trimmed name to the service", func(t *testing.T) {
		f, service := newTestFacade()

		require.NoError(t, f.Remove(context.Background(), " billing "))

		assert.Equal(t, "billing", service.name)
	})
}

// TestDirectionFacadeGet covers:
// - when the direction exists, converts it to a view
// - when the service fails, returns its error
func TestDirectionFacadeGet(t *testing.T) {
	t.Run("when the direction exists, converts it to a view", func(t *testing.T) {
		f, service := newTestFacade()
		at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		service.result = &model.Direction{
			ID: 7, Name: " billing", Description: "money", SessionIDs: []string{"sess-1"}, NotesFile: "billing", CreatedAt: at, UpdatedAt: at,
		}

		got, err := f.Get(context.Background(), "billing")

		require.NoError(t, err)
		assert.Equal(t, &facade.DirectionView{
			Name: " billing", Description: "money", SessionIDs: []string{"sess-1"}, NotesFile: "billing", CreatedAt: at, UpdatedAt: at,
		}, got)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f, service := newTestFacade()
		service.err = model.ErrNotFound

		_, err := f.Get(context.Background(), "billing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionFacadeList covers:
// - when directions exist, converts each to a view
// - when there is none, returns an empty list
func TestDirectionFacadeList(t *testing.T) {
	t.Run("when directions exist, converts each to a view", func(t *testing.T) {
		f, service := newTestFacade()
		service.list = []*model.Direction{{Name: "audit"}, {Name: "billing"}}

		got, err := f.List(context.Background())

		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "audit", got[0].Name)
		assert.Equal(t, "billing", got[1].Name)
	})
	t.Run("when there is none, returns an empty list", func(t *testing.T) {
		f, _ := newTestFacade()

		got, err := f.List(context.Background())

		require.NoError(t, err)
		assert.Equal(t, []*facade.DirectionView{}, got)
	})
}

// TestDirectionFacadeStartSession covers:
// - when the input has spaces, starts the session in the trimmed direction with the cleaned start and returns the new session with camelCase keys
// - when the input is not a valid start, returns the model's error without asking the service
// - when the service fails, returns its error
func TestDirectionFacadeStartSession(t *testing.T) {
	ctx := context.Background()

	t.Run("when the input has spaces, starts the session in the trimmed direction with the cleaned start and returns the new session with camelCase keys", func(t *testing.T) {
		service := &fakeDirectionService{}
		f := &facade.DirectionFacade{DirectionService: service}

		view, err := f.StartSession(ctx, " proj ", " app-1 ", " /work ", "", " 查延迟 ")

		require.NoError(t, err)
		assert.Equal(t, "proj", service.name)
		assert.Equal(t, &model.SessionStart{BotAppID: "app-1", WorkingDir: "/work", Title: "查延迟", Task: "查延迟"}, service.start)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"sessionId":"s-new","headlessId":"hl_new","triggerId":"trg_1","direction":"proj","title":"查延迟"}`, string(data))
	})
	t.Run("when the input is not a valid start, returns the model's error without asking the service", func(t *testing.T) {
		service := &fakeDirectionService{}
		f := &facade.DirectionFacade{DirectionService: service}

		_, err := f.StartSession(ctx, "proj", "app-1", "relative", "", "task")

		assert.ErrorIs(t, err, model.ErrRelativeWorkingDir)
		assert.Nil(t, service.start)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: &fakeDirectionService{err: model.ErrBotmuxCallFailed}}

		_, err := f.StartSession(ctx, "proj", "app-1", "/work", "", "task")

		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
	})
}
