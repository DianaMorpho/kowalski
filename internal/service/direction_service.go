package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type DirectionService interface {
	Add(ctx context.Context, name, description string) (*model.Direction, error)

	Rename(ctx context.Context, name, newName string) (*model.Direction, error)

	Describe(ctx context.Context, name, description string) (*model.Direction, error)

	// Refer ties the direction to an item outside Kowalski, or to none with an empty ref.
	Refer(ctx context.Context, name string, ref model.ExternalRef) (*model.Direction, error)

	Remove(ctx context.Context, name string) error

	Assign(ctx context.Context, name string, sessionIDs ...string) (*model.Assignment, error)

	// StartSession starts a headless session whose first turn tells it the direction, its description and its notes
	// file, then the task, and assigns the session to the direction once botmux created it.
	StartSession(ctx context.Context, name string, start *model.SessionStart) (*model.StartedSession, error)

	Unassign(ctx context.Context, name string, sessionIDs ...string) (*model.Direction, error)

	Get(ctx context.Context, name string) (*model.Direction, error)

	List(ctx context.Context) ([]*model.Direction, error)

	// UpdateNotes merges the messages newer than the notes into the direction's notes file, applying the open comments
	// and the user's own edits; with no new messages it writes only to answer open comments or `> [!kowalski]`
	// callouts, and otherwise writes nothing. The first write creates the file.
	UpdateNotes(ctx context.Context, name string) (*model.NotesUpdate, error)

	// UpdateAllNotes updates the notes of every direction and INDEX.md; a direction that fails keeps its error on its
	// update and does not stop the others. It returns an error only when the directions cannot be listed, INDEX.md
	// cannot be written, or ctx is done.
	UpdateAllNotes(ctx context.Context) ([]*model.NotesUpdate, error)

	// CompactNotes rewrites existing notes back into the target character budget without new messages, applying the
	// open comments. Returns model.ErrNotFound when the direction or its notes do not exist.
	CompactNotes(ctx context.Context, name string) (*model.NotesUpdate, error)

	// Notes returns the direction's notes file, nil when Kowalski has not written it yet, and its open comments.
	Notes(ctx context.Context, name string) (*model.NotesSnapshot, error)

	// ImportNotes makes the Markdown the direction's notes, as a commit of Kowalski, keeping how far the notes cover.
	ImportNotes(ctx context.Context, name, markdown string) (*model.NotesSnapshot, error)

	// NotesHistory returns the newest commits that changed the direction's notes file, newest first.
	NotesHistory(ctx context.Context, name string, limit int) ([]*model.NoteCommit, error)

	// NotesDiff returns what one commit changed in the direction's notes file.
	NotesDiff(ctx context.Context, name, commitHash string) (string, error)

	// AddNoteComment stores a comment that the next notes write applies.
	AddNoteComment(ctx context.Context, name string, source model.NoteCommentSource, quote model.NoteQuote, body string) (*model.NoteComment, error)

	// EditNoteComment changes what an open comment asks; it returns model.ErrCommentResolved for a resolved comment,
	// or model.ErrNotFound.
	EditNoteComment(ctx context.Context, id int64, body string) (*model.NoteComment, error)

	// DeleteNoteComment deletes an open comment; it returns model.ErrCommentResolved for a resolved comment, or
	// model.ErrNotFound.
	DeleteNoteComment(ctx context.Context, id int64) error

	// ListNoteComments returns the open comments on the direction's notes, or every comment when withResolved is set.
	ListNoteComments(ctx context.Context, name string, withResolved bool) ([]*model.NoteComment, error)

	// ResolveNoteComment resolves a comment with an optional reply, or returns model.ErrNotFound.
	ResolveNoteComment(ctx context.Context, id int64, reply string) (*model.NoteComment, error)
}
