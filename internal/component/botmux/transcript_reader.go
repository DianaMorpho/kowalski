package botmux

import (
	"fmt"
	"io"
	"os"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type TranscriptReader struct{}

func (TranscriptReader) Read(session *model.Session) (*model.Transcript, error) {
	file, err := os.Open(session.TranscriptPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrTranscriptUnreadable, err)
	}
	defer file.Close()
	transcript, _, err := ParseTranscript(file, session.HeadlessID != "")
	if err != nil {
		return nil, err
	}
	setSessionID(transcript, session.ID)
	return transcript, nil
}

func (TranscriptReader) ReadSince(session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, error) {
	file, err := os.Open(session.TranscriptPath)
	if err != nil {
		return nil, fmt.Errorf("open transcript: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat transcript: %w", err)
	}
	startOffset := cursor.StartOffset(info.Size())
	if _, err := file.Seek(startOffset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek transcript: %w", err)
	}
	transcript, readBytes, err := ParseTranscript(file, session.HeadlessID != "")
	if err != nil {
		return nil, fmt.Errorf("parse transcript: %w", err)
	}
	setSessionID(transcript, session.ID)
	cursor.Advance(startOffset, readBytes)
	cursor.TakeTitle(transcript.Title)
	return transcript, nil
}

func setSessionID(transcript *model.Transcript, sessionID string) {
	for _, message := range transcript.HumanMessages {
		message.SessionID = sessionID
	}
	for _, message := range transcript.SessionMessages {
		message.SessionID = sessionID
	}
	for _, message := range transcript.BotMessages {
		message.SessionID = sessionID
	}
	for _, message := range transcript.SystemMessages {
		message.SessionID = sessionID
	}
}
