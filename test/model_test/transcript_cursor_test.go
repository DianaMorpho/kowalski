package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestNewTranscriptCursor covers:
// - when created, starts at offset 0 with no title
func TestNewTranscriptCursor(t *testing.T) {
	t.Run("when created, starts at offset 0 with no title", func(t *testing.T) {
		c := model.NewTranscriptCursor("s1")

		assert.Equal(t, "s1", c.SessionID)
		assert.Zero(t, c.Offset)
		assert.Empty(t, c.Title)
		assert.False(t, c.UpdatedAt.IsZero())
	})
}

// TestTranscriptCursorStartOffset covers:
// - when the file is longer than the offset, starts at the offset
// - when the file is exactly as long as the offset, starts at the offset
// - when the file is shorter than the offset, starts at 0
func TestTranscriptCursorStartOffset(t *testing.T) {
	t.Run("when the file is longer than the offset, starts at the offset", func(t *testing.T) {
		c := &model.TranscriptCursor{Offset: 100}

		assert.Equal(t, int64(100), c.StartOffset(150))
	})
	t.Run("when the file is exactly as long as the offset, starts at the offset", func(t *testing.T) {
		c := &model.TranscriptCursor{Offset: 100}

		assert.Equal(t, int64(100), c.StartOffset(100))
	})
	t.Run("when the file is shorter than the offset, starts at 0", func(t *testing.T) {
		c := &model.TranscriptCursor{Offset: 100}

		assert.Equal(t, int64(0), c.StartOffset(99))
	})
}

// TestTranscriptCursorAdvance covers:
// - when advanced from the stored offset, moves the offset by the bytes read
// - when advanced from 0 after a rewrite, sets the offset to the bytes read
// - when advanced, updates the update time
func TestTranscriptCursorAdvance(t *testing.T) {
	t.Run("when advanced from the stored offset, moves the offset by the bytes read", func(t *testing.T) {
		c := &model.TranscriptCursor{Offset: 100}

		c.Advance(100, 25)

		assert.Equal(t, int64(125), c.Offset)
	})
	t.Run("when advanced from 0 after a rewrite, sets the offset to the bytes read", func(t *testing.T) {
		c := &model.TranscriptCursor{Offset: 100}

		c.Advance(0, 40)

		assert.Equal(t, int64(40), c.Offset)
	})
	t.Run("when advanced, updates the update time", func(t *testing.T) {
		c := &model.TranscriptCursor{UpdatedAt: longAgo}

		c.Advance(0, 1)

		assert.True(t, c.UpdatedAt.After(longAgo))
	})
}

// TestTranscriptCursorTakeTitle covers:
// - when the title is not empty, replaces the stored title
// - when the title is empty, keeps the stored title
func TestTranscriptCursorTakeTitle(t *testing.T) {
	t.Run("when the title is not empty, replaces the stored title", func(t *testing.T) {
		c := &model.TranscriptCursor{Title: "old"}

		c.TakeTitle("new")

		assert.Equal(t, "new", c.Title)
	})
	t.Run("when the title is empty, keeps the stored title", func(t *testing.T) {
		c := &model.TranscriptCursor{Title: "old", UpdatedAt: longAgo}

		c.TakeTitle("")

		assert.Equal(t, "old", c.Title)
		assert.Equal(t, longAgo, c.UpdatedAt)
	})
}

// TestTranscriptCursorNeedsSync covers:
// - when the session is open, returns true
// - when the session closed and was not read since, returns true
// - when the session closed and was read since, returns false
func TestTranscriptCursorNeedsSync(t *testing.T) {
	t.Run("when the session is open, returns true", func(t *testing.T) {
		assert.True(t, (&model.TranscriptCursor{FinalSynced: true}).NeedsSync(false))
	})
	t.Run("when the session closed and was not read since, returns true", func(t *testing.T) {
		assert.True(t, (&model.TranscriptCursor{}).NeedsSync(true))
	})
	t.Run("when the session closed and was read since, returns false", func(t *testing.T) {
		assert.False(t, (&model.TranscriptCursor{FinalSynced: true}).NeedsSync(true))
	})
}

// TestTranscriptCursorRecordSynced covers:
// - when the session was closed while read, marks the cursor final and updates the update time
// - when the session was open while read, clears the final mark
func TestTranscriptCursorRecordSynced(t *testing.T) {
	t.Run("when the session was closed while read, marks the cursor final and updates the update time", func(t *testing.T) {
		c := &model.TranscriptCursor{UpdatedAt: longAgo}

		c.RecordSynced(true)

		assert.True(t, c.FinalSynced)
		assert.True(t, c.UpdatedAt.After(longAgo))
	})
	t.Run("when the session was open while read, clears the final mark", func(t *testing.T) {
		c := &model.TranscriptCursor{FinalSynced: true}

		c.RecordSynced(false)

		assert.False(t, c.FinalSynced)
	})
}

// TestTranscriptCursorAdvanceInbox covers:
// - when advanced, sets the inbox offset and keeps the transcript offset
func TestTranscriptCursorAdvanceInbox(t *testing.T) {
	t.Run("when advanced, sets the inbox offset and keeps the transcript offset", func(t *testing.T) {
		c := &model.TranscriptCursor{Offset: 100, InboxOffset: 10}

		c.AdvanceInbox(40)

		assert.Equal(t, int64(40), c.InboxOffset)
		assert.Equal(t, int64(100), c.Offset)
		assert.False(t, c.UpdatedAt.IsZero())
	})
}
