package service_impl

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// LLMCallRecorder records each call Kowalski makes to its LLM for one purpose, with the direction and session the
// call's context is about.
type LLMCallRecorder struct {
	Purpose        model.LLMPurpose
	TokenUsageRepo repo.TokenUsageRepo
	Now            func() time.Time
	// ErrorLog gets the calls it could not record, which never fail the call itself.
	ErrorLog io.Writer
}

func (r *LLMCallRecorder) ObserveCall(ctx context.Context, call *llm.Call) {
	scope := llm.CallScopeFrom(ctx)
	record := &model.LLMCall{
		CalledAt:    r.Now().Add(-call.Duration),
		Purpose:     r.Purpose,
		CLI:         string(call.CLI),
		Model:       call.Model,
		DirectionID: scope.DirectionID,
		SessionID:   scope.SessionID,
		Tokens: model.TokenCounts{
			Input:       call.Usage.InputTokens,
			Output:      call.Usage.OutputTokens,
			CacheRead:   call.Usage.CacheReadTokens,
			CacheCreate: call.Usage.CacheCreateTokens,
		},
		Duration:        call.Duration,
		OK:              call.Err == nil,
		Estimated:       call.Usage.Estimated,
		ReportedCostUSD: call.Usage.ReportedCostUSD,
	}
	// A call that timed out has a done context, and its usage still counts.
	if err := r.TokenUsageRepo.SaveLLMCall(context.WithoutCancel(ctx), record); err != nil && r.ErrorLog != nil {
		fmt.Fprintf(r.ErrorLog, "kow: %s llm call not recorded: %v\n", r.Purpose, err)
	}
}
