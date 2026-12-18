package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type DecisionItemRepo interface {
	// Save stores the items with their summaries and replaces the ones stored before.
	Save(ctx context.Context, items []*model.DecisionItem) error

	// SaveSummary stores the summary of an item and replaces the one stored before, and leaves the item as stored.
	SaveSummary(ctx context.Context, summary *model.DecisionSummary) error

	// ListByStatus returns the items with the status and their summaries, newest message first.
	ListByStatus(ctx context.Context, status string) ([]*model.DecisionItem, error)

	// Get returns the item of the session's message with its summary, or model.ErrNotFound.
	Get(ctx context.Context, sessionID, messageID string) (*model.DecisionItem, error)

	// FindByMessageID returns the item of the message with its summary, or model.ErrNotFound; when sessions share the id, the oldest wins.
	FindByMessageID(ctx context.Context, messageID string) (*model.DecisionItem, error)

	// ListGradedMessages returns the graded session messages that match the query, oldest first.
	ListGradedMessages(ctx context.Context, query *model.GradedMessageQuery) ([]*model.GradedMessage, error)
}
