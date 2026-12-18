package repo

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type MessageRepo interface {
	// SaveSync stores the new messages, the external message ids of stored session messages and the cursor in one transaction,
	// and counts the messages that were not stored before.
	SaveSync(ctx context.Context, cursor *model.TranscriptCursor, transcript *model.Transcript) (*model.SessionSync, error)

	GetCursor(ctx context.Context, sessionID string) (*model.TranscriptCursor, error)

	// LatestHumanMessageTimes maps a session id to the send time of the newest human message in the session.
	LatestHumanMessageTimes(ctx context.Context) (map[string]time.Time, error)

	// LastHumanMessageBefore returns the newest human message of the session sent before the time, or model.ErrNotFound.
	LastHumanMessageBefore(ctx context.Context, sessionID string, before time.Time) (*model.HumanMessage, error)

	// LastReceivedMessageBefore returns the newest human or bot message of the session sent before the time, or model.ErrNotFound.
	LastReceivedMessageBefore(ctx context.Context, sessionID string, before time.Time) (*model.Message, error)

	// LastFinalSessionMessage returns the newest message the session sent as the final answer of a turn, or one that
	// does not say what it is, or model.ErrNotFound; progress messages do not count.
	LastFinalSessionMessage(ctx context.Context, sessionID string) (*model.SessionMessage, error)

	// ListLastFinalSessionMessages returns up to limit of the newest messages the session sent as the final answer of a
	// turn, or that do not say what they are, oldest first.
	ListLastFinalSessionMessages(ctx context.Context, sessionID string, limit int) ([]*model.SessionMessage, error)

	// LastUserActionSessionMessage returns the newest message the session sent that asks the user to decide, review,
	// operate or track, whatever its response kind, or model.ErrNotFound.
	LastUserActionSessionMessage(ctx context.Context, sessionID string) (*model.SessionMessage, error)

	// GetSessionMessage returns the message the session sent with the id, or model.ErrNotFound.
	GetSessionMessage(ctx context.Context, sessionID, messageID string) (*model.SessionMessage, error)

	// ListMessagesUpTo returns up to limit messages of the message's session sent up to and including it, oldest first.
	ListMessagesUpTo(ctx context.Context, message *model.SessionMessage, limit int) ([]*model.Message, error)

	// ListNewestMessages returns up to limit of the newest human, bot and session messages of the session, oldest first.
	ListNewestMessages(ctx context.Context, sessionID string, limit int) ([]*model.Message, error)

	// ListKnownSessions returns every session Kowalski has read messages of, most recently read first.
	ListKnownSessions(ctx context.Context) ([]*model.KnownSession, error)

	// ListMessageWindow returns the messages of every sender the window picks, oldest first, or model.ErrNotFound when
	// the window is around a message the session does not have.
	ListMessageWindow(ctx context.Context, window *model.MessageWindow) ([]*model.Message, error)

	// ListNotesMessages returns up to query.Limit of the oldest human and session messages of the sessions after query.After,
	// in position order.
	ListNotesMessages(ctx context.Context, query *model.NotesMessageQuery) ([]*model.Message, error)
}
