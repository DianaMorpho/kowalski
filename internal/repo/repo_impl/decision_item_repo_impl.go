package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type DecisionItemRepoImpl struct {
	DB                 *gorm.DB
	DecisionItemDao    *dal.DecisionItemDao
	DecisionSummaryDao *dal.DecisionSummaryDao
}

type decisionItemKey struct {
	sessionID string
	messageID string
}

func (impl *DecisionItemRepoImpl) Save(ctx context.Context, items []*model.DecisionItem) error {
	withSummary := xslices.Filter(items, func(item *model.DecisionItem) bool { return item.Summary != nil })
	summaries := xslices.Map(withSummary, func(item *model.DecisionItem) *dal.DecisionSummary { return DecisionSummaryDO(item.Summary) })
	err := impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := impl.DecisionItemDao.SaveItems(ctx, tx, xslices.Map(items, DecisionItemDO)); err != nil {
			return err
		}
		return impl.DecisionSummaryDao.SaveSummaries(ctx, tx, summaries)
	})
	if err != nil {
		return fmt.Errorf("save decision items: %w", err)
	}
	return nil
}

func (impl *DecisionItemRepoImpl) SaveSummary(ctx context.Context, summary *model.DecisionSummary) error {
	if err := impl.DecisionSummaryDao.SaveSummaries(ctx, impl.DB, []*dal.DecisionSummary{DecisionSummaryDO(summary)}); err != nil {
		return fmt.Errorf("save summary of message %q: %w", summary.MessageID, err)
	}
	return nil
}

func (impl *DecisionItemRepoImpl) ListByStatus(ctx context.Context, status string) ([]*model.DecisionItem, error) {
	list, err := impl.DecisionItemDao.ListItemsByStatus(ctx, impl.DB, status)
	if err != nil {
		return nil, fmt.Errorf("list %s decision items: %w", status, err)
	}
	summaries, err := impl.DecisionSummaryDao.ListSummariesByItemStatus(ctx, impl.DB, status)
	if err != nil {
		return nil, fmt.Errorf("list summaries of %s decision items: %w", status, err)
	}
	return assembleDecisionItems(list, summaries), nil
}

func (impl *DecisionItemRepoImpl) Get(ctx context.Context, sessionID, messageID string) (*model.DecisionItem, error) {
	data, err := impl.DecisionItemDao.GetItem(ctx, impl.DB, sessionID, messageID)
	if err != nil {
		return nil, fmt.Errorf("get decision item of message %q of session %q: %w", messageID, sessionID, err)
	}
	if data == nil {
		return nil, fmt.Errorf("decision item of message %q of session %q: %w", messageID, sessionID, model.ErrNotFound)
	}
	summary, err := impl.DecisionSummaryDao.GetSummary(ctx, impl.DB, sessionID, messageID)
	if err != nil {
		return nil, fmt.Errorf("get summary of message %q: %w", messageID, err)
	}
	return DecisionItem(data, summary), nil
}

func (impl *DecisionItemRepoImpl) FindByMessageID(ctx context.Context, messageID string) (*model.DecisionItem, error) {
	data, err := impl.DecisionItemDao.GetFirstItemByMessageID(ctx, impl.DB, messageID)
	if err != nil {
		return nil, fmt.Errorf("find decision item of message %q: %w", messageID, err)
	}
	if data == nil {
		return nil, fmt.Errorf("decision item of message %q: %w", messageID, model.ErrNotFound)
	}
	summary, err := impl.DecisionSummaryDao.GetSummary(ctx, impl.DB, data.SessionID, data.MessageID)
	if err != nil {
		return nil, fmt.Errorf("get summary of message %q: %w", messageID, err)
	}
	return DecisionItem(data, summary), nil
}

func (impl *DecisionItemRepoImpl) ListGradedMessages(ctx context.Context, query *model.GradedMessageQuery) ([]*model.GradedMessage, error) {
	list, err := impl.DecisionItemDao.ListGradedMessages(ctx, impl.DB, &dal.GradedMessageQuery{
		Needs:               query.Needs,
		WithoutDecisionItem: query.WithoutDecisionItem,
	})
	if err != nil {
		return nil, fmt.Errorf("list graded messages: %w", err)
	}
	return xslices.Map(list, GradedMessage), nil
}

func assembleDecisionItems(list []*dal.DecisionItem, summaries []*dal.DecisionSummary) []*model.DecisionItem {
	summaryMap := xslices.ToMap(summaries, func(data *dal.DecisionSummary) (decisionItemKey, *dal.DecisionSummary) {
		return decisionItemKey{data.SessionID, data.MessageID}, data
	})
	return xslices.Map(list, func(data *dal.DecisionItem) *model.DecisionItem {
		return DecisionItem(data, summaryMap[decisionItemKey{data.SessionID, data.MessageID}])
	})
}
