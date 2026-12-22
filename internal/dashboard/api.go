package dashboard

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

// The dashboard reads and changes Kowalski only through the facades; these are the facade methods it calls.

type DirectionAPI interface {
	List(ctx context.Context) ([]*facade.DirectionView, error)
	Get(ctx context.Context, name string) (*facade.DirectionView, error)
	Add(ctx context.Context, name, description string) (*facade.DirectionView, error)
	Rename(ctx context.Context, name, newName string) (*facade.DirectionView, error)
	Describe(ctx context.Context, name, description string) (*facade.DirectionView, error)
	Refer(ctx context.Context, name, ref string) (*facade.DirectionView, error)
	Remove(ctx context.Context, name string) error
	Assign(ctx context.Context, name string, sessionIDs []string) (*facade.AssignmentView, error)
	StartSession(ctx context.Context, name, botAppID, workingDir, title, task string) (*facade.StartedSessionView, error)
	Unassign(ctx context.Context, name string, sessionIDs []string) (*facade.DirectionView, error)
	Notes(ctx context.Context, name string) (*facade.NotesView, error)
	NotesHistory(ctx context.Context, name string, limit int) ([]*facade.NoteCommitView, error)
	NotesDiff(ctx context.Context, name, commitHash string) (string, error)
	UpdateNotes(ctx context.Context, name string) (*facade.NotesUpdateView, error)
	AddNoteComment(ctx context.Context, name, source string, quote facade.NoteQuoteInput, body string) (*facade.NoteCommentView, error)
	ListNoteComments(ctx context.Context, name string, withResolved bool) ([]*facade.NoteCommentView, error)
	EditNoteComment(ctx context.Context, id int64, body string) (*facade.NoteCommentView, error)
	DeleteNoteComment(ctx context.Context, id int64) error
	ResolveNoteComment(ctx context.Context, id int64, reply string) (*facade.NoteCommentView, error)
}

type DecisionAPI interface {
	Queue(ctx context.Context, input *facade.QueueInput) (*facade.QueueView, error)
	SetStatus(ctx context.Context, sessionID, messageID, status string) (*facade.DecisionItemStatusView, error)
	Reply(ctx context.Context, sessionID, messageID, text string) (*facade.ReplyView, error)
}

type SessionAPI interface {
	Board(ctx context.Context) (*facade.SessionBoardView, error)
	Messages(ctx context.Context, sessionID, aroundMessageID string, limit int) (*facade.SessionMessagesView, error)
	Bots(ctx context.Context) ([]*facade.BotView, error)
}

type HealthAPI interface {
	Health(ctx context.Context) *facade.HealthView
}

type EventAPI interface {
	Subscribe(ctx context.Context) <-chan *facade.EventView
}

// TaskAPI hands tasks to bots in threads of the work chat; a dashboard without it answers the task routes with 404.
type TaskAPI interface {
	List(ctx context.Context, direction, status string) ([]*facade.TaskView, error)
	Start(ctx context.Context, input *facade.TaskStartInput) (*facade.TaskStartView, error)
	Send(ctx context.Context, ref string, input *facade.TaskSendInput) (*facade.TaskSendView, error)
	Close(ctx context.Context, ref, reason string) (*facade.TaskCloseView, error)
	Reopen(ctx context.Context, ref string) (*facade.TaskReopenView, error)
	Refer(ctx context.Context, ref, externalRef string) (*facade.TaskView, error)
}

// UsageAPI reports the tokens and the cost of the sessions and of Kowalski itself; a dashboard without it answers the
// usage route with 404.
type UsageAPI interface {
	Usage(ctx context.Context, window string) (*facade.UsageView, error)
}

// WorklogAPI reports what the user and the agents spent and what Kowalski did in the user's place, and hands the
// worklog to the sync command; a dashboard without it answers the worklog routes with 404.
type WorklogAPI interface {
	Worklog(ctx context.Context, input *facade.WorklogInput) (*facade.WorklogView, error)
	Sync(ctx context.Context, input *facade.WorklogSyncInput) (*facade.WorklogSyncView, error)
}

// BackendAPI reports and switches Kowalski's LLM backend profiles; a dashboard without it answers the backend routes
// with 404.
type BackendAPI interface {
	Status(ctx context.Context) (*facade.BackendStatusView, error)
	Switch(ctx context.Context, input *facade.BackendSwitchInput) (*facade.BackendSwitchResultView, error)
}

type Facades struct {
	Directions DirectionAPI
	Decisions  DecisionAPI
	Sessions   SessionAPI
	Health     HealthAPI
	Events     EventAPI
	Tasks      TaskAPI
	Usage      UsageAPI
	Worklog    WorklogAPI
	Backend    BackendAPI
}
