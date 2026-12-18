package facade

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeDecisionSummaryService struct {
	messageID string
	limit     int
	results   []*model.DecisionSummaryResult
	err       error
	called    bool
}

func (s *fakeDecisionSummaryService) Summarize(ctx context.Context, messageID string) (*model.DecisionSummaryResult, error) {
	s.called = true
	s.messageID = messageID
	if s.err != nil {
		return nil, s.err
	}
	return s.results[0], nil
}

func (s *fakeDecisionSummaryService) SummarizeNeeded(ctx context.Context, limit int) ([]*model.DecisionSummaryResult, error) {
	s.called = true
	s.limit = limit
	return s.results, s.err
}

func newDecisionSummaryResult() *model.DecisionSummaryResult {
	message := &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m1"}}
	summary := model.NewDecisionSummary(message, 2*time.Hour, model.DecisionSummaryContent{
		Title: "t", Background: "b", Stuck: "s", Ask: "q",
		Options:        []model.DecisionOption{{Key: "A", Text: "go"}},
		Recommendation: "A", RecommendationReason: "safer",
	})
	return &model.DecisionSummaryResult{Summary: summary, Latency: 1500 * time.Millisecond}
}

// TestDecisionSummaryFacadeSummarize covers:
// - when the message id has spaces, passes it trimmed to the service
// - when the message id is blank, returns an error and does not call the service
// - when the service returns a summary, returns it as a view with camelCase fields, away and latency in milliseconds
// - when the service fails, returns its error
func TestDecisionSummaryFacadeSummarize(t *testing.T) {
	ctx := context.Background()

	t.Run("when the message id has spaces, passes it trimmed to the service", func(t *testing.T) {
		service := &fakeDecisionSummaryService{results: []*model.DecisionSummaryResult{newDecisionSummaryResult()}}
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: service}

		_, err := f.Summarize(ctx, " m1 ")

		require.NoError(t, err)
		assert.Equal(t, "m1", service.messageID)
	})
	t.Run("when the message id is blank, returns an error and does not call the service", func(t *testing.T) {
		service := &fakeDecisionSummaryService{}
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: service}

		_, err := f.Summarize(ctx, "  ")

		assert.Error(t, err)
		assert.False(t, service.called)
	})
	t.Run("when the service returns a summary, returns it as a view with camelCase fields, away and latency in milliseconds", func(t *testing.T) {
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: &fakeDecisionSummaryService{results: []*model.DecisionSummaryResult{newDecisionSummaryResult()}}}

		view, err := f.Summarize(ctx, "m1")

		require.NoError(t, err)
		assert.Equal(t, "s1", view.SessionID)
		assert.Equal(t, "m1", view.MessageID)
		assert.Equal(t, (2 * time.Hour).Milliseconds(), view.AwayMs)
		assert.Equal(t, int64(1500), view.LatencyMs)
		assert.Equal(t, "q", view.Summary.Ask)
		assert.Equal(t, "b", view.Summary.Background)
		assert.Equal(t, []*facade.DecisionOptionView{{Key: "A", Text: "go"}}, view.Summary.Options)
		assert.Equal(t, "safer", view.Summary.RecommendationReason)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		errService := errors.New("boom")
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: &fakeDecisionSummaryService{err: errService}}

		_, err := f.Summarize(ctx, "m1")

		assert.ErrorIs(t, err, errService)
	})
}

// TestDecisionSummaryFacadeSummarizeNeeded covers:
// - when the limit is not positive, returns an error and does not call the service
// - when the service returns summaries, returns a view for each in order
// - when there are no pending messages, returns an empty list
// - when the service fails, returns its error
func TestDecisionSummaryFacadeSummarizeNeeded(t *testing.T) {
	ctx := context.Background()

	t.Run("when the limit is not positive, returns an error and does not call the service", func(t *testing.T) {
		service := &fakeDecisionSummaryService{}
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: service}

		_, err := f.SummarizeNeeded(ctx, 0)

		assert.Error(t, err)
		assert.False(t, service.called)
	})
	t.Run("when the service returns summaries, returns a view for each in order", func(t *testing.T) {
		second := newDecisionSummaryResult()
		second.Summary.MessageID = "m2"
		service := &fakeDecisionSummaryService{results: []*model.DecisionSummaryResult{newDecisionSummaryResult(), second}}
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: service}

		views, err := f.SummarizeNeeded(ctx, 3)

		require.NoError(t, err)
		require.Len(t, views, 2)
		assert.Equal(t, "m1", views[0].MessageID)
		assert.Equal(t, "m2", views[1].MessageID)
		assert.Equal(t, 3, service.limit)
	})
	t.Run("when there are no pending messages, returns an empty list", func(t *testing.T) {
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: &fakeDecisionSummaryService{}}

		views, err := f.SummarizeNeeded(ctx, 3)

		require.NoError(t, err)
		assert.NotNil(t, views)
		assert.Empty(t, views)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		errService := errors.New("boom")
		f := &facade.DecisionSummaryFacade{DecisionSummaryService: &fakeDecisionSummaryService{err: errService}}

		_, err := f.SummarizeNeeded(ctx, 3)

		assert.ErrorIs(t, err, errService)
	})
}
