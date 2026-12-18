package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type DecisionQueueService interface {
	// List returns the decision items the query picks, newest message first, with their messages, sessions, directions
	// and notes links. When botmux can not list the sessions, the items come without them and the queue says why.
	List(ctx context.Context, query *model.QueueQuery) (*model.DecisionQueue, error)
}
