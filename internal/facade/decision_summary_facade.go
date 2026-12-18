package facade

import (
	"context"
	"errors"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

var (
	errEmptyMessageID   = errors.New("message id is empty")
	errNonPositiveLimit = errors.New("limit must be positive")
)

type DecisionOptionView struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type DecisionSummaryContentView struct {
	Title                string                `json:"title"`
	Background           string                `json:"background"`
	Stuck                string                `json:"stuck"`
	Ask                  string                `json:"ask"`
	Options              []*DecisionOptionView `json:"options"`
	Recommendation       string                `json:"recommendation"`
	RecommendationReason string                `json:"recommendationReason"`
}

type DecisionSummaryView struct {
	SessionID string                      `json:"sessionId"`
	MessageID string                      `json:"messageId"`
	AwayMs    int64                       `json:"awayMs"`
	Summary   *DecisionSummaryContentView `json:"summary"`
	LatencyMs int64                       `json:"latencyMs"`
}

type DecisionSummaryFacade struct {
	DecisionSummaryService service.DecisionSummaryService
}

func (f *DecisionSummaryFacade) Summarize(ctx context.Context, messageID string) (*DecisionSummaryView, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return nil, errEmptyMessageID
	}
	result, err := f.DecisionSummaryService.Summarize(ctx, messageID)
	if err != nil {
		return nil, err
	}
	return toDecisionSummaryView(result), nil
}

func (f *DecisionSummaryFacade) SummarizeNeeded(ctx context.Context, limit int) ([]*DecisionSummaryView, error) {
	if limit <= 0 {
		return nil, errNonPositiveLimit
	}
	results, err := f.DecisionSummaryService.SummarizeNeeded(ctx, limit)
	return xslices.Map(results, toDecisionSummaryView), err
}

func toDecisionSummaryView(result *model.DecisionSummaryResult) *DecisionSummaryView {
	summary := result.Summary
	return &DecisionSummaryView{
		SessionID: summary.SessionID,
		MessageID: summary.MessageID,
		AwayMs:    summary.Away.Milliseconds(),
		Summary:   toDecisionSummaryContentView(summary),
		LatencyMs: result.Latency.Milliseconds(),
	}
}

func toDecisionSummaryContentView(summary *model.DecisionSummary) *DecisionSummaryContentView {
	return &DecisionSummaryContentView{
		Title:      summary.Title,
		Background: summary.Background,
		Stuck:      summary.Stuck,
		Ask:        summary.Ask,
		Options: xslices.Map(summary.Options, func(option model.DecisionOption) *DecisionOptionView {
			return &DecisionOptionView{Key: option.Key, Text: option.Text}
		}),
		Recommendation:       summary.Recommendation,
		RecommendationReason: summary.RecommendationReason,
	}
}
