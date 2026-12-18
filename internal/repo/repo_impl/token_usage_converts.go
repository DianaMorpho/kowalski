package repo_impl

import (
	"time"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func SessionTokenSnapshot(data *dal.SessionTokenSnapshot) *model.SessionTokenSnapshot {
	return &model.SessionTokenSnapshot{
		SessionID: data.SessionID,
		Model:     data.Model,
		Tokens:    model.TokenCounts{Input: data.InputTokens, Output: data.OutputTokens, CacheRead: data.CacheReadTokens, CacheCreate: data.CacheCreateTokens},
		Turns:     data.Turns,
		BotAppID:  data.BotAppID,
		BotName:   data.BotName,
		CLI:       data.CLI,
		Title:     data.Title,
		LastRead:  model.TokenRead{ActivityAt: data.LastActivityAt.UTC(), Working: data.ReadWhileWorking},
		CreatedAt: data.GmtCreated.UTC(),
		UpdatedAt: data.GmtModified.UTC(),
	}
}

func SessionTokenSnapshotDO(snapshot *model.SessionTokenSnapshot) *dal.SessionTokenSnapshot {
	return &dal.SessionTokenSnapshot{
		SessionID:         snapshot.SessionID,
		Model:             snapshot.Model,
		InputTokens:       snapshot.Tokens.Input,
		OutputTokens:      snapshot.Tokens.Output,
		CacheReadTokens:   snapshot.Tokens.CacheRead,
		CacheCreateTokens: snapshot.Tokens.CacheCreate,
		Turns:             snapshot.Turns,
		BotAppID:          snapshot.BotAppID,
		BotName:           snapshot.BotName,
		CLI:               snapshot.CLI,
		Title:             snapshot.Title,
		LastActivityAt:    snapshot.LastRead.ActivityAt.UTC(),
		ReadWhileWorking:  snapshot.LastRead.Working,
		GmtCreated:        snapshot.CreatedAt.UTC(),
		GmtModified:       snapshot.UpdatedAt.UTC(),
	}
}

// SessionTokenDeltaDO keeps the local day of the delta, which the usage report counts it for.
func SessionTokenDeltaDO(delta *model.SessionTokenDelta) *dal.SessionTokenDelta {
	return &dal.SessionTokenDelta{
		RecordedAt:        delta.RecordedAt.UTC(),
		Day:               model.UsageDay(delta.RecordedAt),
		SessionID:         delta.SessionID,
		BotAppID:          delta.BotAppID,
		BotName:           delta.BotName,
		CLI:               delta.CLI,
		Model:             delta.Model,
		DirectionID:       delta.DirectionID,
		IsKowalskiBot:     delta.IsKowalskiBot,
		IsManagedTask:     delta.IsManagedTask,
		IsBaseline:        delta.IsBaseline,
		InputTokens:       delta.Tokens.Input,
		OutputTokens:      delta.Tokens.Output,
		CacheReadTokens:   delta.Tokens.CacheRead,
		CacheCreateTokens: delta.Tokens.CacheCreate,
		TurnsDelta:        delta.TurnsDelta,
	}
}

// KowalskiLLMCallDO keeps the local day of the call, which the usage report counts it for.
func KowalskiLLMCallDO(call *model.LLMCall) *dal.KowalskiLLMCall {
	return &dal.KowalskiLLMCall{
		CalledAt:          call.CalledAt.UTC(),
		Day:               model.UsageDay(call.CalledAt),
		Purpose:           string(call.Purpose),
		CLI:               call.CLI,
		Model:             call.Model,
		DirectionID:       call.DirectionID,
		SessionID:         call.SessionID,
		InputTokens:       call.Tokens.Input,
		OutputTokens:      call.Tokens.Output,
		CacheReadTokens:   call.Tokens.CacheRead,
		CacheCreateTokens: call.Tokens.CacheCreate,
		DurationMs:        call.Duration.Milliseconds(),
		OK:                call.OK,
		Estimated:         call.Estimated,
		ReportedCostUSD:   call.ReportedCostUSD,
	}
}

func SessionUsageRow(data *dal.SessionTokenSum) *model.SessionUsageRow {
	return &model.SessionUsageRow{
		Day:           data.Day,
		SessionID:     data.SessionID,
		Model:         data.Model,
		BotAppID:      data.BotAppID,
		BotName:       data.BotName,
		CLI:           data.CLI,
		DirectionID:   data.DirectionID,
		IsKowalskiBot: data.IsKowalskiBot,
		IsManagedTask: data.IsManagedTask,
		IsBaseline:    data.IsBaseline,
		Tokens:        model.TokenCounts{Input: data.InputTokens, Output: data.OutputTokens, CacheRead: data.CacheReadTokens, CacheCreate: data.CacheCreateTokens},
		Turns:         data.Turns,
	}
}

func LLMCallUsageRow(data *dal.LLMCallSum) *model.LLMCallUsageRow {
	return &model.LLMCallUsageRow{
		Day:             data.Day,
		Purpose:         model.LLMPurpose(data.Purpose),
		CLI:             data.CLI,
		Model:           data.Model,
		DirectionID:     data.DirectionID,
		SessionID:       data.SessionID,
		Estimated:       data.Estimated,
		Calls:           data.Calls,
		FailedCalls:     data.FailedCalls,
		Duration:        time.Duration(data.DurationMs) * time.Millisecond,
		Tokens:          model.TokenCounts{Input: data.InputTokens, Output: data.OutputTokens, CacheRead: data.CacheReadTokens, CacheCreate: data.CacheCreateTokens},
		ReportedCostUSD: data.ReportedCostUSD,
	}
}

func ModelPrice(data *dal.ModelPrice) *model.ModelPrice {
	return &model.ModelPrice{
		Prefix:          data.Prefix,
		InputPerM:       data.InputPerM,
		OutputPerM:      data.OutputPerM,
		CacheReadPerM:   data.CacheReadPerM,
		CacheCreatePerM: data.CacheCreatePerM,
	}
}
