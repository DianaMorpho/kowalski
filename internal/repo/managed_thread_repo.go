package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// ManagedThreadRepo keeps the tasks Kowalski handed to bots, each in its own thread of the work chat.
type ManagedThreadRepo interface {
	// Create stores the new task and sets its ID; it returns model.ErrExists when a task already has the thread.
	Create(ctx context.Context, thread *model.ManagedThread) error

	// SaveClaim stores the session and the thread's id and link of a task that had no session, and returns false,
	// storing nothing, when the stored task has one; it returns model.ErrNotFound when no task has the ID.
	SaveClaim(ctx context.Context, thread *model.ManagedThread) (bool, error)

	// SaveExternalRef stores the task's external ref, also on a closed task, and leaves the rest as stored; it returns
	// model.ErrNotFound when no task has the ID.
	SaveExternalRef(ctx context.Context, thread *model.ManagedThread) error

	// SaveState stores the status, the rounds and the closing, and leaves the session as stored; it returns
	// model.ErrTaskClosed, storing nothing, when the stored task is closed, and model.ErrNotFound when no task has the ID.
	SaveState(ctx context.Context, thread *model.ManagedThread) error

	// SaveReopened stores the state of a task Reopen took back to work, also from closed, when the stored task still has
	// the status from; it returns model.ErrTaskChanged, storing nothing, when it has another, and model.ErrNotFound when
	// no task has the ID.
	SaveReopened(ctx context.Context, thread *model.ManagedThread, from model.ManagedThreadStatus) error

	// Get returns the task, or model.ErrNotFound.
	Get(ctx context.Context, id int64) (*model.ManagedThread, error)

	// GetByThreadRootID returns the task of the thread, or model.ErrNotFound.
	GetByThreadRootID(ctx context.Context, threadRootID string) (*model.ManagedThread, error)

	// GetBySessionID returns the newest task bound to the session, or model.ErrNotFound.
	GetBySessionID(ctx context.Context, sessionID string) (*model.ManagedThread, error)

	// List returns the tasks the query selects, newest first.
	List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error)
}

// BotProfileRepo reads the bots Kowalski can hand tasks to from bot_profiles.json.
type BotProfileRepo interface {
	// List returns no profiles when the file does not exist.
	List(ctx context.Context) ([]*model.BotProfile, error)
}
