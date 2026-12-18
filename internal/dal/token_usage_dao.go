package dal

import (
	"context"

	"gorm.io/gorm"
)

const (
	sessionTokenSumColumns = "day, session_id, model, bot_app_id, bot_name, cli, direction_id, is_kowalski_bot, is_managed_task, is_baseline"
	sessionTokenSumSQL     = "SELECT " + sessionTokenSumColumns + `,
	SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens,
	SUM(cache_read_tokens) AS cache_read_tokens, SUM(cache_create_tokens) AS cache_create_tokens, SUM(turns_delta) AS turns
FROM session_token_deltas WHERE day >= ? GROUP BY ` + sessionTokenSumColumns

	llmCallSumColumns = "day, purpose, cli, model, direction_id, session_id, estimated"
	llmCallSumSQL     = "SELECT " + llmCallSumColumns + `,
	COUNT(*) AS calls, SUM(CASE WHEN ok THEN 0 ELSE 1 END) AS failed_calls, SUM(duration_ms) AS duration_ms,
	SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens,
	SUM(cache_read_tokens) AS cache_read_tokens, SUM(cache_create_tokens) AS cache_create_tokens,
	SUM(reported_cost_usd) AS reported_cost_usd
FROM kowalski_llm_calls WHERE day >= ? GROUP BY ` + llmCallSumColumns
)

type TokenUsageDao struct{}

// ListSnapshots returns the snapshots of the sessions.
func (d *TokenUsageDao) ListSnapshots(ctx context.Context, db *gorm.DB, sessionIDs []string) ([]*SessionTokenSnapshot, error) {
	var list []*SessionTokenSnapshot
	if len(sessionIDs) == 0 {
		return list, nil
	}
	err := db.WithContext(ctx).Where("session_id IN ?", sessionIDs).Order("session_id, model").Find(&list).Error
	return list, err
}

// ListSnapshotTitles returns every snapshot with only its session and title; the snapshots of a session share its title.
func (d *TokenUsageDao) ListSnapshotTitles(ctx context.Context, db *gorm.DB) ([]*SessionTokenSnapshot, error) {
	var list []*SessionTokenSnapshot
	err := db.WithContext(ctx).Select("session_id", "title").Find(&list).Error
	return list, err
}

// FirstSnapshot returns the snapshot stored first, nil when there is none.
func (d *TokenUsageDao) FirstSnapshot(ctx context.Context, db *gorm.DB) (*SessionTokenSnapshot, error) {
	var list []*SessionTokenSnapshot
	if err := db.WithContext(ctx).Order("gmt_created").Limit(1).Find(&list).Error; err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// FirstLLMCall returns the call stored first, nil when there is none.
func (d *TokenUsageDao) FirstLLMCall(ctx context.Context, db *gorm.DB) (*KowalskiLLMCall, error) {
	var list []*KowalskiLLMCall
	if err := db.WithContext(ctx).Order("called_at").Limit(1).Find(&list).Error; err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ReplaceSnapshots makes list the snapshots of the session.
func (d *TokenUsageDao) ReplaceSnapshots(ctx context.Context, db *gorm.DB, sessionID string, list []*SessionTokenSnapshot) error {
	if err := db.WithContext(ctx).Where("session_id = ?", sessionID).Delete(&SessionTokenSnapshot{}).Error; err != nil {
		return err
	}
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).Create(&list).Error
}

func (d *TokenUsageDao) CreateDeltas(ctx context.Context, db *gorm.DB, list []*SessionTokenDelta) error {
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).Create(&list).Error
}

func (d *TokenUsageDao) CreateLLMCall(ctx context.Context, db *gorm.DB, data *KowalskiLLMCall) error {
	return db.WithContext(ctx).Create(data).Error
}

// SumSessionDeltas adds up the deltas from fromDay on, by day, session, model and what they counted for; empty fromDay
// takes every day.
func (d *TokenUsageDao) SumSessionDeltas(ctx context.Context, db *gorm.DB, fromDay string) ([]*SessionTokenSum, error) {
	var list []*SessionTokenSum
	err := db.WithContext(ctx).Raw(sessionTokenSumSQL, fromDay).Scan(&list).Error
	return list, err
}

// SumLLMCalls adds up the calls from fromDay on, by day, purpose, model and scope; empty fromDay takes every day.
func (d *TokenUsageDao) SumLLMCalls(ctx context.Context, db *gorm.DB, fromDay string) ([]*LLMCallSum, error) {
	var list []*LLMCallSum
	err := db.WithContext(ctx).Raw(llmCallSumSQL, fromDay).Scan(&list).Error
	return list, err
}
