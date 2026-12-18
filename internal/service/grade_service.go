package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type GradeService interface {
	// Grade grades the session messages without a grade by the rules, then sends up to llmLimit of the newest ones the rules left to the LLM.
	Grade(ctx context.Context, userOpenID string, llmLimit int) (*model.GradeReport, error)
}
