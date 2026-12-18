package service_impl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type ReplyDelayServiceImpl struct {
	SessionLister    SessionLister
	TranscriptReader TranscriptReader
	Now              func() time.Time
}

func (impl *ReplyDelayServiceImpl) Summarize(ctx context.Context, since time.Duration, excludedBotAppIDs []string) (*model.ReplyDelayStats, error) {
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, err
	}
	stats := model.NewReplyDelayStats(since, impl.Now(), unreachableBotAppIDs)
	for _, session := range sessions {
		if slices.Contains(excludedBotAppIDs, session.BotAppID) || session.IsRemote() || session.TranscriptPath == "" || session.IsAgentSubSession() {
			continue
		}
		transcript, err := impl.TranscriptReader.Read(session)
		if errors.Is(err, model.ErrTranscriptUnreadable) {
			stats.AddUnreadableSession(session.ID)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("parse transcript of session %s: %w", session.ID, err)
		}
		stats.Add(transcript.FindHandovers()...)
	}
	return stats, nil
}
