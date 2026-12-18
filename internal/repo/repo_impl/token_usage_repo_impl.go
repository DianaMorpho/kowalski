package repo_impl

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type TokenUsageRepoImpl struct {
	DB            *gorm.DB
	TokenUsageDao *dal.TokenUsageDao
}

func (impl *TokenUsageRepoImpl) Transaction(ctx context.Context, f func(r repo.TokenUsageRepo) error) error {
	return impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return f(&TokenUsageRepoImpl{DB: tx, TokenUsageDao: impl.TokenUsageDao})
	})
}

func (impl *TokenUsageRepoImpl) ListSessionSnapshots(ctx context.Context, sessionIDs []string) (map[string][]*model.SessionTokenSnapshot, error) {
	list, err := impl.TokenUsageDao.ListSnapshots(ctx, impl.DB, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("read token snapshots: %w", err)
	}
	return xslices.GroupBy(xslices.Map(list, SessionTokenSnapshot), func(snapshot *model.SessionTokenSnapshot) string { return snapshot.SessionID }), nil
}

func (impl *TokenUsageRepoImpl) SessionTrackingSince(ctx context.Context) (time.Time, error) {
	first, err := impl.TokenUsageDao.FirstSnapshot(ctx, impl.DB)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the first token snapshot: %w", err)
	}
	if first == nil {
		return time.Time{}, nil
	}
	return first.GmtCreated.UTC(), nil
}

func (impl *TokenUsageRepoImpl) CountingSince(ctx context.Context) (time.Time, error) {
	since, err := impl.SessionTrackingSince(ctx)
	if err != nil {
		return time.Time{}, err
	}
	call, err := impl.TokenUsageDao.FirstLLMCall(ctx, impl.DB)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the first llm call: %w", err)
	}
	if call != nil && (since.IsZero() || call.CalledAt.Before(since)) {
		since = call.CalledAt.UTC()
	}
	return since, nil
}

func (impl *TokenUsageRepoImpl) SaveSessionTokens(ctx context.Context, sessionID string, snapshots []*model.SessionTokenSnapshot, deltas []*model.SessionTokenDelta) error {
	if err := impl.TokenUsageDao.ReplaceSnapshots(ctx, impl.DB, sessionID, xslices.Map(snapshots, SessionTokenSnapshotDO)); err != nil {
		return fmt.Errorf("store token snapshots of session %s: %w", sessionID, err)
	}
	if err := impl.TokenUsageDao.CreateDeltas(ctx, impl.DB, xslices.Map(deltas, SessionTokenDeltaDO)); err != nil {
		return fmt.Errorf("record token usage of session %s: %w", sessionID, err)
	}
	return nil
}

func (impl *TokenUsageRepoImpl) SaveLLMCall(ctx context.Context, call *model.LLMCall) error {
	if err := impl.TokenUsageDao.CreateLLMCall(ctx, impl.DB, KowalskiLLMCallDO(call)); err != nil {
		return fmt.Errorf("record llm call: %w", err)
	}
	return nil
}

func (impl *TokenUsageRepoImpl) ListSessionUsage(ctx context.Context, fromDay string) ([]*model.SessionUsageRow, error) {
	list, err := impl.TokenUsageDao.SumSessionDeltas(ctx, impl.DB, fromDay)
	if err != nil {
		return nil, fmt.Errorf("add up token usage of sessions: %w", err)
	}
	return xslices.Map(list, SessionUsageRow), nil
}

func (impl *TokenUsageRepoImpl) ListLLMCallUsage(ctx context.Context, fromDay string) ([]*model.LLMCallUsageRow, error) {
	list, err := impl.TokenUsageDao.SumLLMCalls(ctx, impl.DB, fromDay)
	if err != nil {
		return nil, fmt.Errorf("add up llm calls: %w", err)
	}
	return xslices.Map(list, LLMCallUsageRow), nil
}

func (impl *TokenUsageRepoImpl) ListSessionTitles(ctx context.Context) (map[string]string, error) {
	list, err := impl.TokenUsageDao.ListSnapshotTitles(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("read session titles: %w", err)
	}
	return xslices.ToMap(list, func(data *dal.SessionTokenSnapshot) (string, string) { return data.SessionID, data.Title }), nil
}

type ModelPriceRepoImpl struct {
	ModelPricingDao *dal.ModelPricingDao
}

func (impl *ModelPriceRepoImpl) List(ctx context.Context) ([]*model.ModelPrice, error) {
	pricing, err := impl.ModelPricingDao.Read()
	if err != nil || pricing == nil {
		return nil, err
	}
	prices := xslices.Map(pricing.Models, ModelPrice)
	for _, price := range prices {
		if err := price.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", impl.ModelPricingDao.Path, err)
		}
	}
	return prices, nil
}
