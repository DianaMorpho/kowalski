package service

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type ReplyDelayService interface {
	Summarize(ctx context.Context, since time.Duration, excludedBotAppIDs []string) (*model.ReplyDelayStats, error)
}
