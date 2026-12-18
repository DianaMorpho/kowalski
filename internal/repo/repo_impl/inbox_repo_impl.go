package repo_impl

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type InboxRepoImpl struct {
	InboxDao *dal.InboxDao
}

func (impl *InboxRepoImpl) AddReceived(ctx context.Context, message *model.ReceivedMessage) error {
	key := message.SessionID
	if message.OpensSession {
		key = message.ID
	}
	return impl.InboxDao.Append(key, ReceivedMessageDO(message))
}

func (impl *InboxRepoImpl) AddSent(ctx context.Context, sessionID string, messages []*model.SessionMessage) error {
	if len(messages) == 0 {
		return nil
	}
	return impl.InboxDao.Append(sessionID, xslices.Map(messages, func(message *model.SessionMessage) *dal.InboxMessage {
		return SentMessageDO(sessionID, message)
	})...)
}

func (impl *InboxRepoImpl) ReadSince(ctx context.Context, session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, error) {
	var list []*dal.InboxMessage
	if session.RootMessageID != "" {
		opening, _, err := impl.InboxDao.ReadFrom(session.RootMessageID, 0)
		if err != nil {
			return nil, err
		}
		list = append(list, opening...)
	}
	later, offset, err := impl.InboxDao.ReadFrom(session.ID, cursor.InboxOffset)
	if err != nil {
		return nil, err
	}
	cursor.AdvanceInbox(offset)
	return ReceivedTranscript(append(list, later...), session.ID), nil
}

func (impl *InboxRepoImpl) ListRecordedSends(ctx context.Context, session *model.Session) ([]*model.SessionMessage, error) {
	list, _, err := impl.InboxDao.ReadFrom(session.ID, 0)
	if err != nil {
		return nil, err
	}
	sent := xslices.Filter(list, (*dal.InboxMessage).IsSent)
	return xslices.Map(sent, func(data *dal.InboxMessage) *model.SessionMessage { return RecordedSend(data, session.ID) }), nil
}

func (impl *InboxRepoImpl) LastHumanMessageAt(ctx context.Context, sessionID string) (time.Time, error) {
	list, _, err := impl.InboxDao.ReadFrom(sessionID, 0)
	if err != nil {
		return time.Time{}, err
	}
	var last time.Time
	for _, data := range list {
		if !data.IsSent() && data.Sender != model.SenderBot && data.SentAt.After(last) {
			last = data.SentAt.UTC()
		}
	}
	return last, nil
}
