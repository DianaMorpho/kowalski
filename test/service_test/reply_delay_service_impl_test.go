package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

var replyDelayNow = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

func handoverTranscript() *model.Transcript {
	return &model.Transcript{
		HumanMessages:   []*model.HumanMessage{{Message: model.Message{At: replyDelayNow.Add(-30 * time.Minute)}}},
		SessionMessages: []*model.SessionMessage{{Message: model.Message{At: replyDelayNow.Add(-20 * time.Minute)}, ResponseKind: "final"}},
	}
}

func newReplyDelayService(lister *fakeSessionLister, reader *fakeTranscriptReader) *service_impl.ReplyDelayServiceImpl {
	return &service_impl.ReplyDelayServiceImpl{
		SessionLister:    lister,
		TranscriptReader: reader,
		Now:              func() time.Time { return replyDelayNow },
	}
}

// TestReplyDelayServiceImplSummarize covers:
// - when sessions have handovers, counts them all in the all row
// - when a session belongs to an excluded bot, does not read its transcript
// - when a session has no transcript path, skips it
// - when another agent started a headless session, skips it
// - when a transcript cannot be opened, skips the session and lists it as unreadable
// - when a transcript cannot be parsed, returns an error
// - when botmux daemons could not be read, returns their bot app ids
// - when listing sessions fails, returns the error
func TestReplyDelayServiceImplSummarize(t *testing.T) {
	t.Run("when sessions have handovers, counts them all in the all row", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{
			{ID: "s1", TranscriptPath: "/t/s1"},
			{ID: "s2", TranscriptPath: "/t/s2", Closed: true},
		}}
		reader := &fakeTranscriptReader{results: map[string]*readResult{"/t/s1": {transcript: handoverTranscript()}, "/t/s2": {transcript: handoverTranscript()}}}

		stats, err := newReplyDelayService(lister, reader).Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Empty(t, stats.UnreadableSessionIDs)
		rows := stats.Rows()
		assert.Equal(t, 2, rows[len(rows)-1].Handovers)
	})
	t.Run("when a session belongs to an excluded bot, does not read its transcript", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{
			{ID: "s1", BotAppID: "cli_bot1", TranscriptPath: "/t/s1"},
			{ID: "s2", BotAppID: "cli_bot2", TranscriptPath: "/t/s2"},
		}}
		reader := &fakeTranscriptReader{results: map[string]*readResult{"/t/s2": {transcript: handoverTranscript()}}}

		stats, err := newReplyDelayService(lister, reader).Summarize(context.Background(), time.Hour, []string{"cli_bot1"})

		require.NoError(t, err)
		assert.Equal(t, []string{"/t/s2"}, reader.readPaths)
		rows := stats.Rows()
		assert.Equal(t, 1, rows[len(rows)-1].Handovers)
	})
	t.Run("when a session has no transcript path, skips it", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{{ID: "s1"}}}
		reader := &fakeTranscriptReader{}

		_, err := newReplyDelayService(lister, reader).Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Empty(t, reader.readPaths)
	})
	t.Run("when another agent started a headless session, skips it", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{
			{ID: "agent", HeadlessID: "hl_1", TranscriptPath: "/t/agent"},
			{ID: "mine", HeadlessID: "hl_2", StartedInKowalski: true, TranscriptPath: "/t/mine"},
		}}
		reader := &fakeTranscriptReader{results: map[string]*readResult{}}

		_, err := newReplyDelayService(lister, reader).Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"/t/mine"}, reader.readPaths)
	})
	t.Run("when a transcript cannot be opened, skips the session and lists it as unreadable", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{
			{ID: "s1", TranscriptPath: "/t/s1"},
			{ID: "s2", TranscriptPath: "/t/s2"},
		}}
		reader := &fakeTranscriptReader{
			results: map[string]*readResult{
				"/t/s1": {err: fmt.Errorf("open: %w", model.ErrTranscriptUnreadable)},
				"/t/s2": {transcript: handoverTranscript()},
			},
		}

		stats, err := newReplyDelayService(lister, reader).Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"s1"}, stats.UnreadableSessionIDs)
		rows := stats.Rows()
		assert.Equal(t, 1, rows[len(rows)-1].Handovers)
	})
	t.Run("when a transcript cannot be parsed, returns an error", func(t *testing.T) {
		lister := &fakeSessionLister{sessions: []*model.Session{{ID: "s1", TranscriptPath: "/t/s1"}}}
		reader := &fakeTranscriptReader{results: map[string]*readResult{"/t/s1": {err: errors.New("bad json")}}}

		_, err := newReplyDelayService(lister, reader).Summarize(context.Background(), time.Hour, nil)

		assert.ErrorContains(t, err, "session s1")
	})
	t.Run("when botmux daemons could not be read, returns their bot app ids", func(t *testing.T) {
		lister := &fakeSessionLister{unreachable: []string{"cli_a", "cli_b"}}

		stats, err := newReplyDelayService(lister, &fakeTranscriptReader{}).Summarize(context.Background(), time.Hour, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_a", "cli_b"}, stats.UnreachableBotAppIDs)
	})
	t.Run("when listing sessions fails, returns the error", func(t *testing.T) {
		lister := &fakeSessionLister{err: errors.New("observe failed")}

		_, err := newReplyDelayService(lister, &fakeTranscriptReader{}).Summarize(context.Background(), time.Hour, nil)

		assert.ErrorContains(t, err, "observe failed")
	})
}
