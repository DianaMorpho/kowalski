package model

import (
	"fmt"
	"math"
	"slices"
	"time"
)

var awayBucketUpperBounds = []time.Duration{30 * time.Minute, 2 * time.Hour, 24 * time.Hour}

const allBucketName = "all"

type ReplyDelayRow struct {
	Bucket      string
	Handovers   int
	Answered    int
	Unanswered  int
	MedianDelay time.Duration
	P90Delay    time.Duration
}

type ReplyDelayStats struct {
	UnreachableBotAppIDs []string
	UnreadableSessionIDs []string

	windowStart time.Time
	windowEnd   time.Time
	rows        []ReplyDelayRow
	delaysList  [][]time.Duration
}

func NewReplyDelayStats(since time.Duration, now time.Time, unreachableBotAppIDs []string) *ReplyDelayStats {
	rowCount := len(awayBucketUpperBounds) + 2
	rows := make([]ReplyDelayRow, rowCount)
	for i := range rowCount - 1 {
		rows[i].Bucket = bucketName(i)
	}
	rows[rowCount-1].Bucket = allBucketName
	return &ReplyDelayStats{
		UnreachableBotAppIDs: append([]string{}, unreachableBotAppIDs...),
		UnreadableSessionIDs: []string{},
		windowStart:          now.Add(-since),
		windowEnd:            now,
		rows:                 rows,
		delaysList:           make([][]time.Duration, rowCount),
	}
}

func (s *ReplyDelayStats) AddUnreadableSession(sessionID string) {
	s.UnreadableSessionIDs = append(s.UnreadableSessionIDs, sessionID)
}

func (s *ReplyDelayStats) Add(handovers ...Handover) {
	allIndex := len(s.rows) - 1
	for _, handover := range handovers {
		if handover.At.Before(s.windowStart) || handover.At.After(s.windowEnd) {
			continue
		}
		for _, index := range []int{bucketIndex(handover.Away), allIndex} {
			s.rows[index].Handovers++
			if !handover.Answered {
				s.rows[index].Unanswered++
				continue
			}
			s.rows[index].Answered++
			s.delaysList[index] = append(s.delaysList[index], handover.Delay)
		}
	}
}

func (s *ReplyDelayStats) Rows() []ReplyDelayRow {
	rows := slices.Clone(s.rows)
	for i, delays := range s.delaysList {
		if len(delays) == 0 {
			continue
		}
		sorted := slices.Sorted(slices.Values(delays))
		rows[i].MedianDelay = nearestRank(sorted, 50)
		rows[i].P90Delay = nearestRank(sorted, 90)
	}
	return rows
}

func bucketIndex(away time.Duration) int {
	if index := slices.IndexFunc(awayBucketUpperBounds, func(upperBound time.Duration) bool { return away < upperBound }); index >= 0 {
		return index
	}
	return len(awayBucketUpperBounds)
}

func bucketName(index int) string {
	last := len(awayBucketUpperBounds)
	switch index {
	case 0:
		return "under " + awayBucketUpperBounds[0].String()
	case last:
		return "over " + awayBucketUpperBounds[last-1].String()
	default:
		return fmt.Sprintf("%s-%s", awayBucketUpperBounds[index-1], awayBucketUpperBounds[index])
	}
}

func nearestRank(sortedDelays []time.Duration, percent float64) time.Duration {
	rank := int(math.Ceil(percent / 100 * float64(len(sortedDelays))))
	return sortedDelays[max(rank, 1)-1]
}

// MedianDelay is the median delay of the handovers by nearest rank, as the reply delay rows take it; 0 for none.
func MedianDelay(handovers []Handover) time.Duration {
	if len(handovers) == 0 {
		return 0
	}
	delays := make([]time.Duration, 0, len(handovers))
	for _, handover := range handovers {
		delays = append(delays, handover.Delay)
	}
	slices.Sort(delays)
	return nearestRank(delays, 50)
}
