package facade

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type ReplyDelayRowView struct {
	Bucket      string `json:"bucket"`
	Handovers   int    `json:"handovers"`
	Answered    int    `json:"answered"`
	Unanswered  int    `json:"unanswered"`
	MedianDelay string `json:"medianDelay,omitempty"`
	P90Delay    string `json:"p90Delay,omitempty"`
}

type ReplyDelayView struct {
	Rows                 []*ReplyDelayRowView `json:"rows"`
	UnreachableBotAppIDs []string             `json:"unreachableBotAppIds"`
	UnreadableSessionIDs []string             `json:"unreadableSessionIds"`
}

type ReplyDelayFacade struct {
	ReplyDelayService service.ReplyDelayService
}

func (f *ReplyDelayFacade) Summarize(ctx context.Context, since time.Duration, excludedBotAppIDs []string) (*ReplyDelayView, error) {
	stats, err := f.ReplyDelayService.Summarize(ctx, since, trimAndDedupe(excludedBotAppIDs))
	if err != nil {
		return nil, err
	}
	return &ReplyDelayView{
		Rows:                 xslices.Map(stats.Rows(), toReplyDelayRowView),
		UnreachableBotAppIDs: stats.UnreachableBotAppIDs,
		UnreadableSessionIDs: stats.UnreadableSessionIDs,
	}, nil
}

func toReplyDelayRowView(row model.ReplyDelayRow) *ReplyDelayRowView {
	view := &ReplyDelayRowView{
		Bucket:     row.Bucket,
		Handovers:  row.Handovers,
		Answered:   row.Answered,
		Unanswered: row.Unanswered,
	}
	if row.Answered > 0 {
		view.MedianDelay = row.MedianDelay.Round(time.Minute).String()
		view.P90Delay = row.P90Delay.Round(time.Minute).String()
	}
	return view
}
