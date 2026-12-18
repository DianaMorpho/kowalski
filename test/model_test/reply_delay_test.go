package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func handoverWith(away, delay time.Duration, answered bool) model.Handover {
	return model.Handover{At: baseTime, Away: away, Delay: delay, Answered: answered}
}

func handoverCounts(rows []model.ReplyDelayRow) []int {
	counts := make([]int, len(rows))
	for i, row := range rows {
		counts[i] = row.Handovers
	}
	return counts
}

// TestNewReplyDelayStats covers:
// - when created, has one row per away bucket and an all row, all empty
// - when created, keeps a copy of the unreachable bot app ids
func TestNewReplyDelayStats(t *testing.T) {
	t.Run("when created, has one row per away bucket and an all row, all empty", func(t *testing.T) {
		rows := model.NewReplyDelayStats(time.Hour, baseTime, nil).Rows()

		var names []string
		for _, row := range rows {
			names = append(names, row.Bucket)
		}
		assert.Equal(t, []string{"under 30m0s", "30m0s-2h0m0s", "2h0m0s-24h0m0s", "over 24h0m0s", "all"}, names)
		assert.Equal(t, []int{0, 0, 0, 0, 0}, handoverCounts(rows))
	})
	t.Run("when created, keeps a copy of the unreachable bot app ids", func(t *testing.T) {
		unreachable := []string{"cli_a"}

		stats := model.NewReplyDelayStats(time.Hour, baseTime, unreachable)
		unreachable[0] = "changed"

		assert.Equal(t, []string{"cli_a"}, stats.UnreachableBotAppIDs)
	})
}

// TestReplyDelayStatsAdd covers:
// - when away time is exactly on a bucket bound, counts it in the higher bucket
// - when a handover is outside the window, leaves it out
// - when a handover is exactly on the window edges, counts it
// - when handovers are unanswered, counts them apart from answered ones
func TestReplyDelayStatsAdd(t *testing.T) {
	now := baseTime.Add(time.Hour)
	since := 2 * time.Hour

	t.Run("when away time is exactly on a bucket bound, counts it in the higher bucket", func(t *testing.T) {
		stats := model.NewReplyDelayStats(since, now, nil)

		stats.Add(
			handoverWith(29*time.Minute, time.Minute, true),
			handoverWith(30*time.Minute, time.Minute, true),
			handoverWith(2*time.Hour, time.Minute, true),
			handoverWith(24*time.Hour, time.Minute, true),
		)

		assert.Equal(t, []int{1, 1, 1, 1, 4}, handoverCounts(stats.Rows()))
	})
	t.Run("when a handover is outside the window, leaves it out", func(t *testing.T) {
		old := handoverWith(time.Minute, time.Minute, true)
		old.At = now.Add(-since - time.Second)
		future := handoverWith(time.Minute, time.Minute, true)
		future.At = now.Add(time.Second)
		stats := model.NewReplyDelayStats(since, now, nil)

		stats.Add(old, future)

		assert.Equal(t, []int{0, 0, 0, 0, 0}, handoverCounts(stats.Rows()))
	})
	t.Run("when a handover is exactly on the window edges, counts it", func(t *testing.T) {
		first := handoverWith(time.Minute, time.Minute, true)
		first.At = now.Add(-since)
		last := handoverWith(time.Minute, time.Minute, true)
		last.At = now
		stats := model.NewReplyDelayStats(since, now, nil)

		stats.Add(first, last)

		rows := stats.Rows()
		assert.Equal(t, 2, rows[len(rows)-1].Handovers)
	})
	t.Run("when handovers are unanswered, counts them apart from answered ones", func(t *testing.T) {
		stats := model.NewReplyDelayStats(since, now, nil)

		stats.Add(handoverWith(time.Minute, time.Minute, true), handoverWith(time.Minute, 0, false))

		row := stats.Rows()[0]
		assert.Equal(t, 2, row.Handovers)
		assert.Equal(t, 1, row.Answered)
		assert.Equal(t, 1, row.Unanswered)
	})
}

// TestReplyDelayStatsRows covers:
// - when there are few answered handovers, uses nearest-rank median and p90
// - when a bucket has no answered handovers, leaves its delays zero
func TestReplyDelayStatsRows(t *testing.T) {
	now := baseTime.Add(time.Hour)
	since := 2 * time.Hour

	t.Run("when there are few answered handovers, uses nearest-rank median and p90", func(t *testing.T) {
		stats := model.NewReplyDelayStats(since, now, nil)
		for _, minutes := range []int{50, 10, 30, 20} {
			stats.Add(handoverWith(time.Minute, time.Duration(minutes)*time.Minute, true))
		}

		row := stats.Rows()[0]

		assert.Equal(t, 20*time.Minute, row.MedianDelay)
		assert.Equal(t, 50*time.Minute, row.P90Delay)
	})
	t.Run("when a bucket has no answered handovers, leaves its delays zero", func(t *testing.T) {
		row := model.NewReplyDelayStats(since, now, nil).Rows()[1]

		assert.Zero(t, row.MedianDelay)
		assert.Zero(t, row.P90Delay)
	})
}

// TestReplyDelayStatsAddUnreadableSession covers:
// - when sessions cannot be read, lists their ids in order
func TestReplyDelayStatsAddUnreadableSession(t *testing.T) {
	t.Run("when sessions cannot be read, lists their ids in order", func(t *testing.T) {
		stats := model.NewReplyDelayStats(time.Hour, baseTime, nil)

		stats.AddUnreadableSession("s2")
		stats.AddUnreadableSession("s1")

		assert.Equal(t, []string{"s2", "s1"}, stats.UnreadableSessionIDs)
	})
}
