package model

import "time"

type TranscriptCursor struct {
	SessionID   string
	Offset      int64
	InboxOffset int64
	Title       string
	// FinalSynced says the session was already closed when its transcript was last read, so there is nothing more to read.
	FinalSynced bool
	UpdatedAt   time.Time
}

func NewTranscriptCursor(sessionID string) *TranscriptCursor {
	return &TranscriptCursor{SessionID: sessionID, UpdatedAt: time.Now()}
}

func (c *TranscriptCursor) StartOffset(fileSize int64) int64 {
	if fileSize < c.Offset {
		return 0
	}
	return c.Offset
}

func (c *TranscriptCursor) Advance(startOffset, readBytes int64) {
	c.Offset = startOffset + readBytes
	c.UpdatedAt = time.Now()
}

func (c *TranscriptCursor) AdvanceInbox(offset int64) {
	c.InboxOffset = offset
	c.UpdatedAt = time.Now()
}

func (c *TranscriptCursor) TakeTitle(title string) {
	if title == "" {
		return
	}
	c.Title = title
	c.UpdatedAt = time.Now()
}

// NeedsSync says whether the transcript may have messages not read yet: always for an open session, and once more for a session
// that closed after it was last read.
func (c *TranscriptCursor) NeedsSync(sessionClosed bool) bool {
	return !sessionClosed || !c.FinalSynced
}

func (c *TranscriptCursor) RecordSynced(sessionClosed bool) {
	c.FinalSynced = sessionClosed
	c.UpdatedAt = time.Now()
}
