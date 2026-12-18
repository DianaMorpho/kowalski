package service_impl

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type SessionLister interface {
	List(ctx context.Context) ([]*model.Session, []string, error)
}

type TranscriptReader interface {
	Read(session *model.Session) (*model.Transcript, error)
	ReadSince(session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, error)
}

type TurnSendReader interface {
	Read(session *model.Session) (*model.Transcript, error)
	ReadSince(session *model.Session, cursor *model.TranscriptCursor) (*model.TurnSendBatch, error)
}

type SendCommandReader interface {
	ListSendNeeds(command string) []string
	// ListSends returns the messages the botmux send calls of the command would send, with whom they mention.
	ListSends(command string) []*model.SessionMessage
	ListSentMessages(call *model.ShellCall) []*model.SessionMessage
}

type HookSessionReader interface {
	Read() model.HookSession
}

type GradeRuleLoader interface {
	Load() ([]*model.GradeRule, error)
}

type OpenIDReader interface {
	// Read returns the open ids the bot apps give the user of userOpenID, and the open ids of the bots. Without
	// userOpenID, the user is whoever the bot apps allow to use them, as a single-user botmux is set up.
	Read(userOpenID string) (*model.KnownOpenIDs, error)
}

// NotesStore keeps each direction's notes as a Markdown file in a local vault with git history.
type NotesStore interface {
	// Init makes the notes folder a vault with its folders, INDEX.md and a git repository, keeping what is there.
	Init(ctx context.Context) error
	Initialized() bool
	// Root is the folder of the vault.
	Root() string
	Path(slug string) string
	Exists(slug string) bool
	// Read returns model.ErrNotFound when the direction has no notes file.
	Read(ctx context.Context, slug string) (*model.NoteFile, error)
	// Write returns model.ErrNoteChanged when the file is no longer as it was read at file.Revision; it commits the
	// user's own changes to the file before it writes and commits the file as Kowalski.
	Write(ctx context.Context, slug string, file *model.NoteFile, message string) error
	// Archive moves the notes file out of the directions, keeping its history.
	Archive(ctx context.Context, slug string) error
	WriteIndex(ctx context.Context, text string) error
	// ManualDiff returns the user's changes to the file since Kowalski last wrote it, empty when there are none.
	ManualDiff(ctx context.Context, slug string) (string, error)
	ListHistory(ctx context.Context, slug string, limit int) ([]*model.NoteCommit, error)
	ShowDiff(ctx context.Context, slug, commitHash string) (string, error)
}

// EventPublisher tells the dashboard that something it shows changed.
type EventPublisher interface {
	Publish(event *model.Event)
}

type EventSubscriber interface {
	Subscribe() (<-chan *model.Event, func())
}

// SessionController drives the headless sessions botmux runs.
type SessionController interface {
	// Reply gives the headless session the text as its next turn and returns once botmux queued the turn, without
	// waiting for it.
	Reply(ctx context.Context, headlessID, text string) (*model.ReplyReceipt, error)
	// Start creates a headless session with the prompt as its first turn and returns once botmux created the session,
	// leaving the turn running.
	Start(ctx context.Context, start *model.SessionStart, prompt string) (*model.StartedSession, error)
}

// HeadlessResultReader reads what a headless session answered, for sessions whose CLI keeps no transcript kow reads.
type HeadlessResultReader interface {
	// Result returns the final answer of the session's latest turn, or that the turn still runs.
	Result(ctx context.Context, headlessID string) (*model.HeadlessResult, error)
}

// MessageLinkResolver finds the links that open messages in their chat app.
type MessageLinkResolver interface {
	// ResolveLinks returns the link of each message it found by the id the chat app gives the message; a message it
	// found no link for is missing.
	ResolveLinks(ctx context.Context, messageIDs []string) (map[string]string, error)
}

// UrgentNotifier tells the user about an urgent decision through one channel.
type UrgentNotifier interface {
	Notify(ctx context.Context, notice *model.UrgentNotice) error
}

type EnvConfigReader interface {
	Read() (*model.Config, error)
}

type BinaryFinder interface {
	Find(name string) (string, bool)
}

// HookFile is the file of one CLI that holds its hooks; it changes only the hooks of this Kowalski home.
type HookFile interface {
	Target() model.HookTarget
	Read(specs []*model.HookSpec) (*model.HookFileState, error)
	// Write makes the hooks of this Kowalski home in the file the specs, and does nothing when they are already.
	Write(specs []*model.HookSpec) error
	// Remove removes the hooks of this Kowalski home and returns how many it removed.
	Remove() (int, error)
}

// Daemon is the service that keeps kow run running for this Kowalski home.
type Daemon interface {
	Status(ctx context.Context) (*model.DaemonStatus, error)
	// Install writes the service and starts it, restarting it when it changed; it does nothing when it is current.
	Install(ctx context.Context) error
	// Restart stops kow run and starts it again, so it reads config.json anew.
	Restart(ctx context.Context) error
	// Remove stops and deletes the service and returns false when there was none.
	Remove(ctx context.Context) (bool, error)
}

type Database interface {
	Exists() bool
	// Create creates the database with its tables, or brings the tables of an existing one up to date.
	Create() error
}

type RunLogReader interface {
	// Read returns nil when kow run has not written its log yet.
	Read() (*model.RunLog, error)
}

type HomePurger interface {
	Purge() error
}

// HomeDatabase is the kowalski.db of a Kowalski home.
type HomeDatabase interface {
	Exists() bool
	// CopyTo writes a copy of the database to path, which must not exist, and brings the copy's tables up to date; it
	// changes nothing in the database.
	CopyTo(path string) error
	// Replace moves the database at path in place of this one.
	Replace(path string) error
}

// Inbox is where the hooks of a Kowalski home leave the messages for kow run.
type Inbox interface {
	// CopyTo copies the inbox files to dir and returns how many it copied.
	CopyTo(dir string) (int, error)
}

// ThreadMessenger posts as the Kowalski bot in the work chat and mentions the worker bot, which wakes its session in
// the thread.
type ThreadMessenger interface {
	// StartThread opens a thread with the first message of a task and returns the thread with its root message.
	StartThread(ctx context.Context, post *model.ThreadPost) (*model.ThreadStart, error)
	// SendToThread posts in the task's thread and returns the id of the message.
	SendToThread(ctx context.Context, post *model.ThreadPost) (string, error)
}

// SessionRecycler closes the sessions botmux runs and resumes the ones it closed.
type SessionRecycler interface {
	// CloseSession closes the session and returns false when botmux no longer runs it, which counts as closed.
	CloseSession(ctx context.Context, sessionID string) (bool, error)
	// ResumeSession resumes the closed session, which takes up its context again on the next message in its thread, and
	// returns false when botmux has no closed session with the id: it runs the session, or no longer has it.
	ResumeSession(ctx context.Context, sessionID string) (bool, error)
}

// UserMessenger sends the user private messages as a bot botmux runs.
type UserMessenger interface {
	SendToUser(ctx context.Context, botAppID, userOpenID string, notice *model.UrgentNotice) error
}

// AppUserOpenIDReader reads the open id one bot app gives the user.
type AppUserOpenIDReader interface {
	// ReadAppUserOpenID returns the open id the app gives the user of userOpenID, another app's open id of the user;
	// empty when botmux recorded none.
	ReadAppUserOpenID(appID, userOpenID string) (string, error)
}

// BotOpenIDReader reads the open ids one bot app gives the bots it has seen.
type BotOpenIDReader interface {
	// ReadBotOpenIDs returns the open ids by bot name.
	ReadBotOpenIDs(appID string) (map[string]string, error)
}
