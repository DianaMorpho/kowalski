package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// UsageService counts the tokens the sessions botmux runs and Kowalski's own LLM calls use, and what they cost.
type UsageService interface {
	// RecordSessionTokens stores what each session used since botmux was last observed.
	RecordSessionTokens(ctx context.Context, sessions []*model.Session) error

	// Report adds up the usage of the window with its estimated cost.
	Report(ctx context.Context, window model.UsageWindow) (*model.UsageReport, error)
}
