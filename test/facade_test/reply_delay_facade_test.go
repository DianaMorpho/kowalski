package facade

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeReplyDelayService struct {
	since             time.Duration
	excludedBotAppIDs []string
	stats             *model.ReplyDelayStats
	err               error
}

func (s *fakeReplyDelayService) Summarize(ctx context.Context, since time.Duration, excludedBotAppIDs []string) (*model.ReplyDelayStats, error) {
	s.since, s.excludedBotAppIDs = since, excludedBotAppIDs
	return s.stats, s.err
}

// TestReplyDelayFacadeSummarize covers:
// - when bot ids have blanks, spaces and duplicates, passes them trimmed and deduplicated
// - when buckets have answered handovers, shows delays as strings rounded to the minute
// - when a bucket has no answered handovers, leaves its delays empty
// - when the service reports unreachable bots and unreadable sessions, returns them in the view
// - when the service fails, returns the error
func TestReplyDelayFacadeSummarize(t *testing.T) {
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

	t.Run("when bot ids have blanks, spaces and duplicates, passes them trimmed and deduplicated", func(t *testing.T) {
		service := &fakeReplyDelayService{stats: model.NewReplyDelayStats(time.Hour, now, nil)}
		f := &facade.ReplyDelayFacade{ReplyDelayService: service}

		_, err := f.Summarize(context.Background(), 2*time.Hour, []string{" cli_b ", "", "cli_a", "cli_b"})

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_b", "cli_a"}, service.excludedBotAppIDs)
		assert.Equal(t, 2*time.Hour, service.since)
	})
	t.Run("when buckets have answered handovers, shows delays as strings rounded to the minute", func(t *testing.T) {
		stats := model.NewReplyDelayStats(time.Hour, now, nil)
		stats.Add(model.Handover{At: now, Away: time.Minute, Delay: 90*time.Second + 400*time.Millisecond, Answered: true})
		f := &facade.ReplyDelayFacade{ReplyDelayService: &fakeReplyDelayService{stats: stats}}

		view, err := f.Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Equal(t, "under 30m0s", view.Rows[0].Bucket)
		assert.Equal(t, 1, view.Rows[0].Answered)
		assert.Equal(t, "2m0s", view.Rows[0].MedianDelay)
		assert.Equal(t, "2m0s", view.Rows[0].P90Delay)
	})
	t.Run("when a bucket has no answered handovers, leaves its delays empty", func(t *testing.T) {
		stats := model.NewReplyDelayStats(time.Hour, now, nil)
		stats.Add(model.Handover{At: now, Away: time.Minute})
		f := &facade.ReplyDelayFacade{ReplyDelayService: &fakeReplyDelayService{stats: stats}}

		view, err := f.Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Equal(t, 1, view.Rows[0].Unanswered)
		assert.Empty(t, view.Rows[0].MedianDelay)
		assert.Empty(t, view.Rows[0].P90Delay)
	})
	t.Run("when the service reports unreachable bots and unreadable sessions, returns them in the view", func(t *testing.T) {
		stats := model.NewReplyDelayStats(time.Hour, now, []string{"cli_a"})
		stats.AddUnreadableSession("s1")
		f := &facade.ReplyDelayFacade{ReplyDelayService: &fakeReplyDelayService{stats: stats}}

		view, err := f.Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_a"}, view.UnreachableBotAppIDs)
		assert.Equal(t, []string{"s1"}, view.UnreadableSessionIDs)
	})
	t.Run("when the service fails, returns the error", func(t *testing.T) {
		f := &facade.ReplyDelayFacade{ReplyDelayService: &fakeReplyDelayService{err: model.ErrNotFound}}

		_, err := f.Summarize(context.Background(), time.Hour, nil)

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}
