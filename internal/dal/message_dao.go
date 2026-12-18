package dal

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const messageBatchSize = 100

type MessageDao struct{}

func (d *MessageDao) CreateMessages(ctx context.Context, db *gorm.DB, list []*Message) (int64, error) {
	if len(list) == 0 {
		return 0, nil
	}
	tx := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		CreateInBatches(list, messageBatchSize)
	return tx.RowsAffected, tx.Error
}

func (d *MessageDao) UpdateExternalMessageID(ctx context.Context, db *gorm.DB, data *Message) error {
	return db.WithContext(ctx).
		Model(&Message{}).
		Where("session_id = ? AND message_id = ?", data.SessionID, data.MessageID).
		Update("external_message_id", data.ExternalMessageID).Error
}

func (d *MessageDao) SaveCursor(ctx context.Context, db *gorm.DB, data *TranscriptCursor) error {
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(data).Error
}

func (d *MessageDao) GetCursor(ctx context.Context, db *gorm.DB, sessionID string) (*TranscriptCursor, error) {
	var list []*TranscriptCursor
	if err := db.WithContext(ctx).Where("session_id = ?", sessionID).Limit(1).Find(&list).Error; err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list[0], nil
}

func (d *MessageDao) ListCursors(ctx context.Context, db *gorm.DB) ([]*TranscriptCursor, error) {
	var list []*TranscriptCursor
	err := db.WithContext(ctx).Order("gmt_modified DESC").Find(&list).Error
	return list, err
}

// ListLatestMessages returns, for every session, its newest message of the sender.
func (d *MessageDao) ListLatestMessages(ctx context.Context, db *gorm.DB, sender string) ([]*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("sender = ?", sender).
		Where("NOT EXISTS (SELECT 1 FROM messages newer WHERE newer.session_id = messages.session_id AND newer.sender = messages.sender AND (newer.sent_at > messages.sent_at OR (newer.sent_at = messages.sent_at AND newer.rowid > messages.rowid)))").
		Find(&list).Error
	return list, err
}

func (d *MessageDao) GetLastMessageBefore(ctx context.Context, db *gorm.DB, sessionID string, senders []string, before time.Time) (*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND sender IN ? AND sent_at < ?", sessionID, senders, before).
		Order("sent_at DESC, rowid DESC").
		Limit(1).
		Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ListLastMessagesOfKinds returns up to limit of the newest messages the session sent with one of the response kinds,
// newest first.
func (d *MessageDao) ListLastMessagesOfKinds(ctx context.Context, db *gorm.DB, sessionID, sender string, responseKinds []string, limit int) ([]*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND sender = ? AND response_kind IN ?", sessionID, sender, responseKinds).
		Order("sent_at DESC, rowid DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

// GetLastMessageWithNeeds returns the newest message the session sent that declared one of the needs, whatever its
// response kind.
func (d *MessageDao) GetLastMessageWithNeeds(ctx context.Context, db *gorm.DB, sessionID, sender string, needs []string) (*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND sender = ? AND needs IN ?", sessionID, sender, needs).
		Order("sent_at DESC, rowid DESC").
		Limit(1).
		Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

func (d *MessageDao) GetMessage(ctx context.Context, db *gorm.DB, sessionID, messageID string) (*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND message_id = ?", sessionID, messageID).
		Limit(1).
		Find(&list).Error
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ListMessagesUpTo returns up to limit messages of the session of last, sent up to and including last, newest first.
func (d *MessageDao) ListMessagesUpTo(ctx context.Context, db *gorm.DB, last *Message, limit int) ([]*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND (sent_at < ? OR (sent_at = ? AND message_id <= ?))", last.SessionID, last.SentAt, last.SentAt, last.MessageID).
		Order("sent_at DESC, message_id DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

// ListMessagesAfter returns up to limit messages of the session of first, sent after first, oldest first.
func (d *MessageDao) ListMessagesAfter(ctx context.Context, db *gorm.DB, first *Message, limit int) ([]*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND (sent_at > ? OR (sent_at = ? AND message_id > ?))", first.SessionID, first.SentAt, first.SentAt, first.MessageID).
		Order("sent_at, message_id").
		Limit(limit).
		Find(&list).Error
	return list, err
}

// ListNewestMessagesBySenders returns up to limit of the newest messages of the session sent by one of the senders, newest first.
func (d *MessageDao) ListNewestMessagesBySenders(ctx context.Context, db *gorm.DB, sessionID string, senders []string, limit int) ([]*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id = ? AND sender IN ?", sessionID, senders).
		Order("sent_at DESC, message_id DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

type SenderMessageQuery struct {
	SessionIDs     []string
	Senders        []string
	AfterSentAt    time.Time
	AfterSessionID string
	AfterMessageID string
	Limit          int
}

// ListOldestMessagesBySenders returns the oldest messages of the sessions sent by one of the senders after the position,
// ordered by send time, session id and message id.
func (d *MessageDao) ListOldestMessagesBySenders(ctx context.Context, db *gorm.DB, query *SenderMessageQuery) ([]*Message, error) {
	var list []*Message
	err := db.WithContext(ctx).
		Where("session_id IN ? AND sender IN ?", query.SessionIDs, query.Senders).
		Where("(sent_at, session_id, message_id) > (?, ?, ?)", query.AfterSentAt, query.AfterSessionID, query.AfterMessageID).
		Order("sent_at, session_id, message_id").
		Limit(query.Limit).
		Find(&list).Error
	return list, err
}
