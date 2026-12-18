package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type DecisionSummaryService interface {
	// Summarize writes and stores the summary of the decision item of the message, whatever its status.
	Summarize(ctx context.Context, messageID string) (*model.DecisionSummaryResult, error)

	// SummarizeNeeded summarizes up to limit of the newest pending decision items that have no summary.
	SummarizeNeeded(ctx context.Context, limit int) ([]*model.DecisionSummaryResult, error)
}
