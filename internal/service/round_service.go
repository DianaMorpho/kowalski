package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type RoundService interface {
	// RunRound runs the steps that keep the decision queue fresh, one after another. A failing step does not stop the round,
	// but the steps that depend on it are skipped. When ctx is done, the round stops before the next step.
	RunRound(ctx context.Context, options *model.RoundOptions) *model.RoundReport

	// RunNotesRound puts the unassigned sessions that clearly fit a direction in it, then updates the notes of every direction,
	// even when putting the sessions in directions failed. It is apart from RunRound, so writing the notes, which takes minutes,
	// does not hold up the decision queue.
	RunNotesRound(ctx context.Context, options *model.RoundOptions) *model.RoundReport
}
