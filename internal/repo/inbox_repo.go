package repo

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type InboxRepo interface {
	AddReceived(ctx context.Context, message *model.ReceivedMessage) error

	AddSent(ctx context.Context, sessionID string, messages []*model.SessionMessage) error

	// ReadSince returns the message that opened the session and the messages it received after the cursor's inbox offset,
	// and moves that offset past every line read.
	ReadSince(ctx context.Context, session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, error)

	// ListRecordedSends returns every send the session's hooks recorded.
	ListRecordedSends(ctx context.Context, session *model.Session) ([]*model.SessionMessage, error)

	// LastHumanMessageAt returns when the session last received a message from a human, zero when it received none.
	LastHumanMessageAt(ctx context.Context, sessionID string) (time.Time, error)
}
