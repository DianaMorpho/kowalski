package repo_impl

import (
	"context"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

var (
	// conversationSenders leaves out system messages.
	conversationSenders = []string{model.SenderHuman, model.SenderBot, model.SenderSession}
	allSenders          = []string{model.SenderHuman, model.SenderBot, model.SenderSession, dal.SystemSender}
)

type MessageRepoImpl struct {
	DB         *gorm.DB
	MessageDao *dal.MessageDao
}

func (impl *MessageRepoImpl) SaveSync(ctx context.Context, cursor *model.TranscriptCursor, transcript *model.Transcript) (*model.SessionSync, error) {
	sync := &model.SessionSync{SessionID: cursor.SessionID}
	err := impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		newHuman, err := impl.MessageDao.CreateMessages(ctx, tx, xslices.Map(transcript.HumanMessages, HumanMessageDO))
		if err != nil {
			return fmt.Errorf("store human messages: %w", err)
		}
		newBot, err := impl.MessageDao.CreateMessages(ctx, tx, xslices.Map(transcript.BotMessages, BotMessageDO))
		if err != nil {
			return fmt.Errorf("store bot messages: %w", err)
		}
		newSession, err := impl.MessageDao.CreateMessages(ctx, tx, xslices.Map(transcript.SessionMessages, SessionMessageDO))
		if err != nil {
			return fmt.Errorf("store session messages: %w", err)
		}
		newSystem, err := impl.MessageDao.CreateMessages(ctx, tx, xslices.Map(transcript.SystemMessages, SystemMessageDO))
		if err != nil {
			return fmt.Errorf("store system messages: %w", err)
		}
		for messageID, externalMessageID := range transcript.ExternalMessageIDMap {
			data := &dal.Message{SessionID: cursor.SessionID, MessageID: messageID, ExternalMessageID: externalMessageID}
			if err := impl.MessageDao.UpdateExternalMessageID(ctx, tx, data); err != nil {
				return fmt.Errorf("store external message id of message %q: %w", messageID, err)
			}
		}
		if err := impl.MessageDao.SaveCursor(ctx, tx, TranscriptCursorDO(cursor)); err != nil {
			return fmt.Errorf("store cursor: %w", err)
		}
		sync.NewHuman, sync.NewBot, sync.NewSession, sync.NewSystem = int(newHuman), int(newBot), int(newSession), int(newSystem)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("save sync of session %q: %w", cursor.SessionID, err)
	}
	return sync, nil
}

func (impl *MessageRepoImpl) GetCursor(ctx context.Context, sessionID string) (*model.TranscriptCursor, error) {
	data, err := impl.MessageDao.GetCursor(ctx, impl.DB, sessionID)
	if err != nil {
		return nil, fmt.Errorf("get cursor of session %q: %w", sessionID, err)
	}
	if data == nil {
		return nil, fmt.Errorf("cursor of session %q: %w", sessionID, model.ErrNotFound)
	}
	return TranscriptCursor(data), nil
}

func (impl *MessageRepoImpl) LatestHumanMessageTimes(ctx context.Context) (map[string]time.Time, error) {
	list, err := impl.MessageDao.ListLatestMessages(ctx, impl.DB, model.SenderHuman)
	if err != nil {
		return nil, fmt.Errorf("list latest human messages: %w", err)
	}
	return xslices.ToMap(list, func(data *dal.Message) (string, time.Time) { return data.SessionID, data.SentAt }), nil
}

func (impl *MessageRepoImpl) LastHumanMessageBefore(ctx context.Context, sessionID string, before time.Time) (*model.HumanMessage, error) {
	data, err := impl.MessageDao.GetLastMessageBefore(ctx, impl.DB, sessionID, []string{model.SenderHuman}, before.UTC())
	if err != nil {
		return nil, fmt.Errorf("get last human message of session %q: %w", sessionID, err)
	}
	if data == nil {
		return nil, fmt.Errorf("human message of session %q before %s: %w", sessionID, before.Format(time.RFC3339), model.ErrNotFound)
	}
	return HumanMessage(data), nil
}

func (impl *MessageRepoImpl) LastReceivedMessageBefore(ctx context.Context, sessionID string, before time.Time) (*model.Message, error) {
	data, err := impl.MessageDao.GetLastMessageBefore(ctx, impl.DB, sessionID, []string{model.SenderHuman, model.SenderBot}, before.UTC())
	if err != nil {
		return nil, fmt.Errorf("get last received message of session %q: %w", sessionID, err)
	}
	if data == nil {
		return nil, fmt.Errorf("received message of session %q before %s: %w", sessionID, before.Format(time.RFC3339), model.ErrNotFound)
	}
	return Message(data), nil
}

func (impl *MessageRepoImpl) GetSessionMessage(ctx context.Context, sessionID, messageID string) (*model.SessionMessage, error) {
	data, err := impl.MessageDao.GetMessage(ctx, impl.DB, sessionID, messageID)
	if err != nil {
		return nil, fmt.Errorf("get message %q of session %q: %w", messageID, sessionID, err)
	}
	if data == nil || data.Sender != model.SenderSession {
		return nil, fmt.Errorf("session message %q of session %q: %w", messageID, sessionID, model.ErrNotFound)
	}
	return SessionMessage(data), nil
}

func (impl *MessageRepoImpl) LastFinalSessionMessage(ctx context.Context, sessionID string) (*model.SessionMessage, error) {
	finals, err := impl.ListLastFinalSessionMessages(ctx, sessionID, 1)
	if err != nil {
		return nil, err
	}
	if len(finals) == 0 {
		return nil, fmt.Errorf("final message of session %q: %w", sessionID, model.ErrNotFound)
	}
	return finals[0], nil
}

func (impl *MessageRepoImpl) ListLastFinalSessionMessages(ctx context.Context, sessionID string, limit int) ([]*model.SessionMessage, error) {
	list, err := impl.MessageDao.ListLastMessagesOfKinds(ctx, impl.DB, sessionID, model.SenderSession, model.FinalResponseKinds(), limit)
	if err != nil {
		return nil, fmt.Errorf("list the last final messages of session %q: %w", sessionID, err)
	}
	slices.Reverse(list)
	return xslices.Map(list, SessionMessage), nil
}

func (impl *MessageRepoImpl) LastUserActionSessionMessage(ctx context.Context, sessionID string) (*model.SessionMessage, error) {
	data, err := impl.MessageDao.GetLastMessageWithNeeds(ctx, impl.DB, sessionID, model.SenderSession, model.DecisionItemNeeds())
	if err != nil {
		return nil, fmt.Errorf("get the last message of session %q that asks the user to act: %w", sessionID, err)
	}
	if data == nil {
		return nil, fmt.Errorf("message of session %q that asks the user to act: %w", sessionID, model.ErrNotFound)
	}
	return SessionMessage(data), nil
}

func (impl *MessageRepoImpl) ListMessagesUpTo(ctx context.Context, message *model.SessionMessage, limit int) ([]*model.Message, error) {
	last := &dal.Message{SessionID: message.SessionID, MessageID: message.ID, SentAt: message.At.UTC()}
	list, err := impl.MessageDao.ListMessagesUpTo(ctx, impl.DB, last, limit)
	if err != nil {
		return nil, fmt.Errorf("list messages of session %q up to %q: %w", message.SessionID, message.ID, err)
	}
	slices.Reverse(list)
	return xslices.Map(list, Message), nil
}

func (impl *MessageRepoImpl) ListNewestMessages(ctx context.Context, sessionID string, limit int) ([]*model.Message, error) {
	list, err := impl.MessageDao.ListNewestMessagesBySenders(ctx, impl.DB, sessionID, conversationSenders, limit)
	if err != nil {
		return nil, fmt.Errorf("list newest messages of session %s: %w", sessionID, err)
	}
	messages := xslices.Map(list, Message)
	slices.Reverse(messages)
	return messages, nil
}

func (impl *MessageRepoImpl) ListKnownSessions(ctx context.Context) ([]*model.KnownSession, error) {
	list, err := impl.MessageDao.ListCursors(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("list known sessions: %w", err)
	}
	return xslices.Map(list, KnownSession), nil
}

func (impl *MessageRepoImpl) ListMessageWindow(ctx context.Context, window *model.MessageWindow) ([]*model.Message, error) {
	if window.AroundMessageID == "" {
		list, err := impl.MessageDao.ListNewestMessagesBySenders(ctx, impl.DB, window.SessionID, allSenders, window.Before)
		if err != nil {
			return nil, fmt.Errorf("list newest messages of session %q: %w", window.SessionID, err)
		}
		slices.Reverse(list)
		return xslices.Map(list, Message), nil
	}
	target, err := impl.MessageDao.GetMessage(ctx, impl.DB, window.SessionID, window.AroundMessageID)
	if err != nil {
		return nil, fmt.Errorf("get message %q of session %q: %w", window.AroundMessageID, window.SessionID, err)
	}
	if target == nil {
		return nil, fmt.Errorf("message %q of session %q: %w", window.AroundMessageID, window.SessionID, model.ErrNotFound)
	}
	before, err := impl.MessageDao.ListMessagesUpTo(ctx, impl.DB, target, window.Before+1)
	if err != nil {
		return nil, fmt.Errorf("list messages of session %q up to %q: %w", window.SessionID, window.AroundMessageID, err)
	}
	after, err := impl.MessageDao.ListMessagesAfter(ctx, impl.DB, target, window.After)
	if err != nil {
		return nil, fmt.Errorf("list messages of session %q after %q: %w", window.SessionID, window.AroundMessageID, err)
	}
	slices.Reverse(before)
	return xslices.Map(append(before, after...), Message), nil
}

func (impl *MessageRepoImpl) ListNotesMessages(ctx context.Context, query *model.NotesMessageQuery) ([]*model.Message, error) {
	if len(query.SessionIDs) == 0 {
		return []*model.Message{}, nil
	}
	list, err := impl.MessageDao.ListOldestMessagesBySenders(ctx, impl.DB, &dal.SenderMessageQuery{
		SessionIDs:     query.SessionIDs,
		Senders:        conversationSenders,
		AfterSentAt:    query.After.At.UTC(),
		AfterSessionID: query.After.SessionID,
		AfterMessageID: query.After.MessageID,
		Limit:          query.Limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list notes messages: %w", err)
	}
	return xslices.Map(list, Message), nil
}
