package botmux

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type turnSend struct {
	MessageID    string `json:"messageId"`
	DeliveryID   string `json:"deliveryId"`
	SentAtMs     int64  `json:"sentAtMs"`
	ResponseKind string `json:"responseKind"`
	PreviewText  string `json:"previewText"`
}

type TurnSendReader struct {
	Dir string
}

func NewTurnSendReader() (*TurnSendReader, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home dir: %w", err)
	}
	return &TurnSendReader{Dir: filepath.Join(home, ".botmux", "data", "turn-sends")}, nil
}

func (r *TurnSendReader) Read(session *model.Session) (*model.Transcript, error) {
	transcript := newSessionTranscript(session)
	batch, err := r.ReadSince(session, model.NewTranscriptCursor(session.ID))
	if err != nil {
		return nil, err
	}
	for _, send := range batch.Sends {
		transcript.SessionMessages = append(transcript.SessionMessages, send.Message)
	}
	return transcript, nil
}

// ReadSince reads the complete lines after the cursor without moving it, because the caller decides how many of them it takes.
func (r *TurnSendReader) ReadSince(session *model.Session, cursor *model.TranscriptCursor) (*model.TurnSendBatch, error) {
	file, err := os.Open(r.path(session))
	if errors.Is(err, fs.ErrNotExist) {
		return &model.TurnSendBatch{StartOffset: cursor.Offset, EndOffset: cursor.Offset, Sends: []*model.TurnSend{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open turn sends: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat turn sends: %w", err)
	}
	batch := &model.TurnSendBatch{StartOffset: cursor.StartOffset(info.Size()), Sends: []*model.TurnSend{}}
	if _, err := file.Seek(batch.StartOffset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek turn sends: %w", err)
	}
	offset := batch.StartOffset
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			batch.EndOffset = offset
			return batch, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read turn sends: %w", err)
		}
		offset += int64(len(line))
		if message, ok := parseTurnSend(line, session.ID); ok {
			batch.Sends = append(batch.Sends, &model.TurnSend{Message: message, EndOffset: offset})
		}
	}
}

func (r *TurnSendReader) path(session *model.Session) string {
	return filepath.Join(r.Dir, session.ID+".jsonl")
}

func newSessionTranscript(session *model.Session) *model.Transcript {
	return &model.Transcript{
		Title:                session.Title,
		HumanMessages:        []*model.HumanMessage{},
		BotMessages:          []*model.BotMessage{},
		SessionMessages:      []*model.SessionMessage{},
		SystemMessages:       []*model.Message{},
		ExternalMessageIDMap: map[string]string{},
	}
}

func parseTurnSend(line []byte, sessionID string) (*model.SessionMessage, bool) {
	var send turnSend
	if json.Unmarshal(bytes.TrimSpace(line), &send) != nil {
		return nil, false
	}
	id := cmp.Or(send.MessageID, send.DeliveryID)
	if id == "" {
		return nil, false
	}
	return &model.SessionMessage{
		Message: model.Message{
			SessionID:         sessionID,
			ID:                id,
			Sender:            model.SenderSession,
			At:                time.UnixMilli(send.SentAtMs).UTC(),
			Text:              send.PreviewText,
			ExternalMessageID: send.MessageID,
		},
		ResponseKind: cmp.Or(send.ResponseKind, responseKindProgress),
	}, true
}
