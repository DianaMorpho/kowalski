package dal

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
)

const (
	workMessageBatchSize = 500
	// workTextStart is the start of a message's text the worklog reads: enough for the mark of a message Kowalski
	// passed on, which botmux delivers after a lead such as "[来自 Kowalski 的 @mention]\n@<bot> ".
	workTextStart      = "substr(text, 1, 120)"
	workMessageColumns = "session_id, message_id, sender, sent_at, response_kind, " + workTextStart + " AS text"
	decisionDigestSQL  = `SELECT decision_items.status, decision_items.urgent, decision_items.urgent_message_sent_at,
	decision_items.message_at,
	EXISTS (SELECT 1 FROM decision_summaries
		WHERE decision_summaries.session_id = decision_items.session_id
		AND decision_summaries.message_id = decision_items.message_id) AS summarized
FROM decision_items`
)

// WorkMessage is what the worklog reads of a stored message, the text cut to its start.
type WorkMessage struct {
	SessionID    string
	MessageID    string
	Sender       string
	SentAt       time.Time
	ResponseKind string
	Text         string
}

// GradeStamp is a grade's needs and when it was given, nil when a kow before it stored no time.
type GradeStamp struct {
	Needs      string
	GmtCreated *time.Time
}

// DecisionDigest is what the worklog counts of a decision item.
type DecisionDigest struct {
	Status              string
	Urgent              bool
	UrgentMessageSentAt *time.Time
	MessageAt           time.Time
	Summarized          bool
}

type WorklogDao struct{}

// ListActiveSessionIDs returns the sessions with a message sent from start, zero for the first, up to end; messages
// keep their send time in UTC, as the arguments must be.
func (d *WorklogDao) ListActiveSessionIDs(ctx context.Context, db *gorm.DB, start, end time.Time) ([]string, error) {
	var list []string
	err := db.WithContext(ctx).Model(&Message{}).Distinct("session_id").
		Where("sent_at >= ? AND sent_at < ?", start, end).Order("session_id").Pluck("session_id", &list).Error
	return list, err
}

// ListWorkMessages returns the messages of the sessions sent before end, by session and send time, each with only the
// start of its text.
func (d *WorklogDao) ListWorkMessages(ctx context.Context, db *gorm.DB, sessionIDs []string, end time.Time) ([]*WorkMessage, error) {
	var list []*WorkMessage
	for start := 0; start < len(sessionIDs); start += workMessageBatchSize {
		batch := sessionIDs[start:min(start+workMessageBatchSize, len(sessionIDs))]
		var part []*WorkMessage
		err := db.WithContext(ctx).Model(&Message{}).Select(workMessageColumns).
			Where("session_id IN ? AND sent_at < ?", batch, end).
			Order("session_id, sent_at, message_id").Scan(&part).Error
		if err != nil {
			return nil, err
		}
		list = append(list, part...)
	}
	return list, nil
}

// ListMarkedBotMessages returns the start of the text of each bot message sent from start up to end that has one of
// the marks in that start; the caller tells a mark that starts the message after its lead from one quoted in it.
func (d *WorklogDao) ListMarkedBotMessages(ctx context.Context, db *gorm.DB, start, end time.Time, marks []string) ([]string, error) {
	var list []string
	if len(marks) == 0 {
		return list, nil
	}
	tx := db.WithContext(ctx).Model(&Message{}).Where("sender = ? AND sent_at >= ? AND sent_at < ?", "bot", start, end)
	condition := db.Where("instr("+workTextStart+", ?) > 0", marks[0])
	for _, mark := range marks[1:] {
		condition = condition.Or("instr("+workTextStart+", ?) > 0", mark)
	}
	err := tx.Where(condition).Pluck(workTextStart, &list).Error
	return list, err
}

// ListGradeStamps returns every grade's needs and when it was given; the times are filtered after reading, since
// older grades keep them in local time.
func (d *WorklogDao) ListGradeStamps(ctx context.Context, db *gorm.DB) ([]*GradeStamp, error) {
	var list []*GradeStamp
	err := db.WithContext(ctx).Model(&Grade{}).Select("needs, gmt_created").Scan(&list).Error
	return list, err
}

// ListDecisionDigests returns what the worklog counts of every decision item.
func (d *WorklogDao) ListDecisionDigests(ctx context.Context, db *gorm.DB) ([]*DecisionDigest, error) {
	var list []*DecisionDigest
	err := db.WithContext(ctx).Raw(decisionDigestSQL).Scan(&list).Error
	return list, err
}

// CountLLMCalls counts the calls of the purpose that went through on the local days from firstDay, empty for the
// first, to lastDay.
func (d *WorklogDao) CountLLMCalls(ctx context.Context, db *gorm.DB, purpose, firstDay, lastDay string) (int64, error) {
	var count int64
	err := db.WithContext(ctx).Model(&KowalskiLLMCall{}).
		Where("purpose = ? AND ok AND day >= ? AND day <= ?", purpose, firstDay, lastDay).Count(&count).Error
	return count, err
}

// ListResolvedCommentTimes returns when each resolved comment was resolved.
func (d *WorklogDao) ListResolvedCommentTimes(ctx context.Context, db *gorm.DB) ([]sql.NullTime, error) {
	var list []sql.NullTime
	err := db.WithContext(ctx).Model(&NoteComment{}).Where("status = ?", "resolved").Pluck("gmt_resolved", &list).Error
	return list, err
}
