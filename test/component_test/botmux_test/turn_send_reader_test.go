package botmux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	sendLine           = `{"sentAtMs":1796077017540,"sessionId":"a1","deliveryKind":"current_session_send","messageId":"om_1","responseKind":"final","turnId":"om_turn","previewText":"MR 已提，等你 review"}` + "\n"
	sendLineBeforeKind = `{"sentAtMs":1795147758114,"messageId":"om_2","responseKind":"auxiliary","contentLength":4,"previewText":"工作记录"}` + "\n"
	dispatchReportLine = `{"sentAtMs":1795227681994,"sessionId":"a1","deliveryKind":"dispatch_report","deliveryId":"trg_1","previewText":"派发结果"}` + "\n"
	lineWithoutID      = `{"sentAtMs":1795227681994,"previewText":"no id"}` + "\n"
	unfinishedLine     = `{"sentAtMs":1796077099999,"messageId":"om_3"`
)

func newTurnSendReader(t *testing.T, content string) (*botmux.TurnSendReader, *model.Session) {
	t.Helper()
	dir := t.TempDir()
	session := &model.Session{ID: "a1", CLI: "antigravity", Title: "设计文档读不到"}
	if content != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a1.jsonl"), []byte(content), 0o600))
	}
	return &botmux.TurnSendReader{Dir: dir}, session
}

func turnSendIDs(batch *model.TurnSendBatch) []string {
	ids := []string{}
	for _, send := range batch.Sends {
		ids = append(ids, send.Message.ID)
	}
	return ids
}

// TestTurnSendReaderReadSince covers:
// - when botmux recorded a send, returns it as a session message with its external message id, time, response kind and text
// - when a line comes from before botmux recorded the delivery kind, still returns it
// - when a line is a dispatch report without a external message id, returns it under its delivery id
// - when a line has no id or is not JSON, skips it but ends the batch after it
// - when the last line is not finished, leaves it and ends the batch before it
// - when the batch has several sends, ends each send after its own line
// - when the cursor is past earlier lines, starts the batch at the cursor and returns only the lines after it
// - when the file is shorter than the cursor, reads it from the start
// - when the session sent nothing yet, returns an empty batch that starts and ends at the cursor
// - when read, leaves the cursor and its title as they were
func TestTurnSendReaderReadSince(t *testing.T) {
	t.Run("when botmux recorded a send, returns it as a session message with its external message id, time, response kind and text", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLine)

		batch, err := reader.ReadSince(session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		require.Len(t, batch.Sends, 1)
		message := batch.Sends[0].Message
		assert.Equal(t, "a1", message.SessionID)
		assert.Equal(t, "om_1", message.ID)
		assert.Equal(t, "om_1", message.ExternalMessageID)
		assert.Equal(t, model.SenderSession, message.Sender)
		assert.True(t, message.At.Equal(time.UnixMilli(1796077017540)))
		assert.Equal(t, "final", message.ResponseKind)
		assert.Equal(t, "MR 已提，等你 review", message.Text)
		assert.Empty(t, message.Needs)
	})
	t.Run("when a line comes from before botmux recorded the delivery kind, still returns it", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLineBeforeKind)

		batch, err := reader.ReadSince(session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		require.Len(t, batch.Sends, 1)
		assert.Equal(t, "auxiliary", batch.Sends[0].Message.ResponseKind)
	})
	t.Run("when a line is a dispatch report without a external message id, returns it under its delivery id", func(t *testing.T) {
		reader, session := newTurnSendReader(t, dispatchReportLine)

		batch, err := reader.ReadSince(session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		require.Len(t, batch.Sends, 1)
		message := batch.Sends[0].Message
		assert.Equal(t, "trg_1", message.ID)
		assert.Empty(t, message.ExternalMessageID)
		assert.Equal(t, "progress", message.ResponseKind)
	})
	t.Run("when a line has no id or is not JSON, skips it but ends the batch after it", func(t *testing.T) {
		content := sendLine + lineWithoutID + "not json\n"
		reader, session := newTurnSendReader(t, content)

		batch, err := reader.ReadSince(session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []string{"om_1"}, turnSendIDs(batch))
		assert.Equal(t, int64(len(sendLine)), batch.Sends[0].EndOffset)
		assert.Equal(t, int64(len(content)), batch.EndOffset)
	})
	t.Run("when the last line is not finished, leaves it and ends the batch before it", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLine+unfinishedLine)

		batch, err := reader.ReadSince(session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []string{"om_1"}, turnSendIDs(batch))
		assert.Equal(t, int64(len(sendLine)), batch.EndOffset)
	})
	t.Run("when the batch has several sends, ends each send after its own line", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLineBeforeKind+dispatchReportLine+sendLine)

		batch, err := reader.ReadSince(session, model.NewTranscriptCursor("a1"))

		require.NoError(t, err)
		assert.Equal(t, []string{"om_2", "trg_1", "om_1"}, turnSendIDs(batch))
		assert.Equal(t, []int64{
			int64(len(sendLineBeforeKind)),
			int64(len(sendLineBeforeKind + dispatchReportLine)),
			int64(len(sendLineBeforeKind + dispatchReportLine + sendLine)),
		}, []int64{batch.Sends[0].EndOffset, batch.Sends[1].EndOffset, batch.Sends[2].EndOffset})
		assert.Zero(t, batch.StartOffset)
		assert.Equal(t, batch.Sends[2].EndOffset, batch.EndOffset)
	})
	t.Run("when the cursor is past earlier lines, starts the batch at the cursor and returns only the lines after it", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLineBeforeKind+sendLine)
		cursor := &model.TranscriptCursor{SessionID: "a1", Offset: int64(len(sendLineBeforeKind))}

		batch, err := reader.ReadSince(session, cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"om_1"}, turnSendIDs(batch))
		assert.Equal(t, int64(len(sendLineBeforeKind)), batch.StartOffset)
		assert.Equal(t, int64(len(sendLineBeforeKind+sendLine)), batch.EndOffset)
		assert.Equal(t, batch.EndOffset, batch.Sends[0].EndOffset)
	})
	t.Run("when the file is shorter than the cursor, reads it from the start", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLine)
		cursor := &model.TranscriptCursor{SessionID: "a1", Offset: 10_000}

		batch, err := reader.ReadSince(session, cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"om_1"}, turnSendIDs(batch))
		assert.Zero(t, batch.StartOffset)
		assert.Equal(t, int64(len(sendLine)), batch.EndOffset)
	})
	t.Run("when the session sent nothing yet, returns an empty batch that starts and ends at the cursor", func(t *testing.T) {
		reader, session := newTurnSendReader(t, "")
		cursor := &model.TranscriptCursor{SessionID: "a1", Offset: 30}

		batch, err := reader.ReadSince(session, cursor)

		require.NoError(t, err)
		assert.Equal(t, &model.TurnSendBatch{StartOffset: 30, EndOffset: 30, Sends: []*model.TurnSend{}}, batch)
	})
	t.Run("when read, leaves the cursor and its title as they were", func(t *testing.T) {
		reader, session := newTurnSendReader(t, sendLine)
		updatedAt := time.UnixMilli(1000)
		cursor := &model.TranscriptCursor{SessionID: "a1", Title: "旧标题", UpdatedAt: updatedAt}

		_, err := reader.ReadSince(session, cursor)

		require.NoError(t, err)
		assert.Equal(t, &model.TranscriptCursor{SessionID: "a1", Title: "旧标题", UpdatedAt: updatedAt}, cursor)
	})
}

// TestTurnSendReaderRead covers:
// - when botmux recorded sends, returns all of them in order with the session title
// - when the session sent nothing yet, returns only the session title
func TestTurnSendReaderRead(t *testing.T) {
	t.Run("when botmux recorded sends, returns all of them in order with the session title", func(t *testing.T) {
		reader, session := newTurnSendReader(t, strings.Repeat(sendLine, 2)+sendLineBeforeKind)

		transcript, err := reader.Read(session)

		require.NoError(t, err)
		require.Len(t, transcript.SessionMessages, 3)
		assert.Equal(t, []string{"om_1", "om_1", "om_2"},
			[]string{transcript.SessionMessages[0].ID, transcript.SessionMessages[1].ID, transcript.SessionMessages[2].ID})
		assert.Equal(t, "设计文档读不到", transcript.Title)
		assert.Empty(t, transcript.HumanMessages)
		assert.Empty(t, transcript.BotMessages)
	})
	t.Run("when the session sent nothing yet, returns only the session title", func(t *testing.T) {
		reader, session := newTurnSendReader(t, "")

		transcript, err := reader.Read(session)

		require.NoError(t, err)
		assert.Empty(t, transcript.SessionMessages)
		assert.Equal(t, "设计文档读不到", transcript.Title)
	})
}
