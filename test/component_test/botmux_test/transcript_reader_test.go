package botmux

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func humanLine(t *testing.T, id, text string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"type": "user", "uuid": id, "timestamp": "2026-01-02T03:04:05.000Z",
		"origin":  map[string]any{"kind": "human"},
		"message": map[string]any{"content": text},
	})
	require.NoError(t, err)
	return string(data) + "\n"
}

func botLine(t *testing.T, id string) string {
	t.Helper()
	return buildInboundLine(t, id, "<user_message>\nbuild passed\n</user_message>\n<sender type=\"bot\" open_id=\"ou_bot1\" />")
}

func titleLine(title string) string {
	return fmt.Sprintf("{\"type\":\"ai-title\",\"aiTitle\":%q}\n", title)
}

func writeTranscript(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func appendTranscript(t *testing.T, path, content string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	require.NoError(t, err)
	defer file.Close()
	_, err = file.WriteString(content)
	require.NoError(t, err)
}

func newSession(path string) *model.Session {
	return &model.Session{ID: "s1", TranscriptPath: path}
}

func humanIDs(transcript *model.Transcript) []string {
	ids := []string{}
	for _, m := range transcript.HumanMessages {
		ids = append(ids, m.ID)
	}
	return ids
}

// TestTranscriptReaderRead covers:
// - when the file does not exist, returns an unreadable transcript error
// - when the file does not exist, the error also matches fs.ErrNotExist
// - when the file is empty, returns an empty transcript
// - when the file has messages, sets the session id on each of them
func TestTranscriptReaderRead(t *testing.T) {
	t.Run("when the file does not exist, returns an unreadable transcript error", func(t *testing.T) {
		_, err := botmux.TranscriptReader{}.Read(newSession(filepath.Join(t.TempDir(), "missing.jsonl")))

		assert.ErrorIs(t, err, model.ErrTranscriptUnreadable)
	})
	t.Run("when the file does not exist, the error also matches fs.ErrNotExist", func(t *testing.T) {
		_, err := botmux.TranscriptReader{}.Read(newSession(filepath.Join(t.TempDir(), "missing.jsonl")))

		assert.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("when the file is empty, returns an empty transcript", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "empty.jsonl")
		require.NoError(t, os.WriteFile(path, nil, 0o600))

		transcript, err := botmux.TranscriptReader{}.Read(newSession(path))

		require.NoError(t, err)
		assert.Empty(t, transcript.HumanMessages)
		assert.Empty(t, transcript.SessionMessages)
	})
	t.Run("when the file has messages, sets the session id on each of them", func(t *testing.T) {
		path := writeTranscript(t, humanLine(t, "u1", "hi")+buildSentLines(t, "tool1", `botmux send "ok"`)+buildInboundLine(t, "b1", "[BOTMUX_RECOVERY] continue")+botLine(t, "c1"))

		transcript, err := botmux.TranscriptReader{}.Read(&model.Session{ID: "s9", TranscriptPath: path})

		require.NoError(t, err)
		require.Len(t, transcript.HumanMessages, 1)
		require.Len(t, transcript.SessionMessages, 1)
		assert.Equal(t, "s9", transcript.HumanMessages[0].SessionID)
		assert.Equal(t, "s9", transcript.SessionMessages[0].SessionID)
		require.Len(t, transcript.SystemMessages, 1)
		assert.Equal(t, "s9", transcript.SystemMessages[0].SessionID)
		require.Len(t, transcript.BotMessages, 1)
		assert.Equal(t, "s9", transcript.BotMessages[0].SessionID)
	})
}

// TestTranscriptReaderReadSince covers:
// - when the cursor is new, returns all messages and moves the cursor to the end of the complete lines
// - when the file has not changed, returns no messages and keeps the offset
// - when lines are appended, returns only the new messages
// - when the last line has no newline, returns it only after it is completed
// - when a send has no result yet, returns it in the read that finds its result
// - when a send has --content-file, returns the file content as its text
// - when the file is smaller than the cursor offset, reads it again from the start
// - when the file has a title, stores it in the cursor
// - when a later read has no title, keeps the cursor title
// - when the file is missing, returns an error and keeps the cursor
// - when messages are read, sets the session id on each of them
func TestTranscriptReaderReadSince(t *testing.T) {
	reader := botmux.TranscriptReader{}

	t.Run("when the cursor is new, returns all messages and moves the cursor to the end of the complete lines", func(t *testing.T) {
		content := humanLine(t, "u1", "hi") + humanLine(t, "u2", "yo")
		path := writeTranscript(t, content)
		cursor := model.NewTranscriptCursor("s1")

		transcript, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"u1", "u2"}, humanIDs(transcript))
		assert.Equal(t, int64(len(content)), cursor.Offset)
	})
	t.Run("when the file has not changed, returns no messages and keeps the offset", func(t *testing.T) {
		content := humanLine(t, "u1", "hi")
		path := writeTranscript(t, content)
		cursor := model.NewTranscriptCursor("s1")
		_, err := reader.ReadSince(newSession(path), cursor)
		require.NoError(t, err)

		transcript, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Empty(t, transcript.HumanMessages)
		assert.Equal(t, int64(len(content)), cursor.Offset)
	})
	t.Run("when lines are appended, returns only the new messages", func(t *testing.T) {
		path := writeTranscript(t, humanLine(t, "u1", "hi"))
		cursor := model.NewTranscriptCursor("s1")
		_, err := reader.ReadSince(newSession(path), cursor)
		require.NoError(t, err)
		appendTranscript(t, path, humanLine(t, "u2", "yo"))

		transcript, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"u2"}, humanIDs(transcript))
	})
	t.Run("when the last line has no newline, returns it only after it is completed", func(t *testing.T) {
		whole := humanLine(t, "u2", "yo")
		path := writeTranscript(t, humanLine(t, "u1", "hi")+whole[:len(whole)-1])
		cursor := model.NewTranscriptCursor("s1")
		first, err := reader.ReadSince(newSession(path), cursor)
		require.NoError(t, err)
		appendTranscript(t, path, "\n")

		second, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"u1"}, humanIDs(first))
		assert.Equal(t, []string{"u2"}, humanIDs(second))
	})
	t.Run("when a send has no result yet, returns it in the read that finds its result", func(t *testing.T) {
		path := writeTranscript(t, buildSendLine(t, "tool1", `botmux send "ok"`))
		cursor := model.NewTranscriptCursor("s1")
		first, err := reader.ReadSince(newSession(path), cursor)
		require.NoError(t, err)
		appendTranscript(t, path, buildResultLine(t, "tool1", "ok"))

		second, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Empty(t, first.SessionMessages)
		require.Len(t, second.SessionMessages, 1)
		assert.Equal(t, "tool1:0", second.SessionMessages[0].ID)
	})
	t.Run("when a send has --content-file, returns the file content as its text", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "weekly-out.txt"), []byte("本周指标"), 0o600))
		path := writeTranscript(t, buildSendLineInDir(t, "tool1", `botmux send --content-file weekly-out.txt`, dir)+buildResultLine(t, "tool1", "ok"))

		transcript, err := reader.ReadSince(newSession(path), model.NewTranscriptCursor("s1"))

		require.NoError(t, err)
		require.Len(t, transcript.SessionMessages, 1)
		assert.Equal(t, "本周指标", transcript.SessionMessages[0].Text)
	})
	t.Run("when the file is smaller than the cursor offset, reads it again from the start", func(t *testing.T) {
		path := writeTranscript(t, humanLine(t, "u1", "hi")+humanLine(t, "u2", "a much longer message text"))
		cursor := model.NewTranscriptCursor("s1")
		_, err := reader.ReadSince(newSession(path), cursor)
		require.NoError(t, err)
		rewritten := humanLine(t, "u1", "hi") + humanLine(t, "u3", "n")
		require.NoError(t, os.WriteFile(path, []byte(rewritten), 0o644))

		transcript, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Equal(t, []string{"u1", "u3"}, humanIDs(transcript))
		assert.Equal(t, int64(len(rewritten)), cursor.Offset)
	})
	t.Run("when the file has a title, stores it in the cursor", func(t *testing.T) {
		path := writeTranscript(t, titleLine("T1")+humanLine(t, "u1", "hi"))
		cursor := model.NewTranscriptCursor("s1")

		_, err := reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Equal(t, "T1", cursor.Title)
	})
	t.Run("when a later read has no title, keeps the cursor title", func(t *testing.T) {
		path := writeTranscript(t, titleLine("T1")+humanLine(t, "u1", "hi"))
		cursor := model.NewTranscriptCursor("s1")
		_, err := reader.ReadSince(newSession(path), cursor)
		require.NoError(t, err)
		appendTranscript(t, path, humanLine(t, "u2", "yo"))

		_, err = reader.ReadSince(newSession(path), cursor)

		require.NoError(t, err)
		assert.Equal(t, "T1", cursor.Title)
	})
	t.Run("when the file is missing, returns an error and keeps the cursor", func(t *testing.T) {
		cursor := &model.TranscriptCursor{SessionID: "s1", Offset: 9, Title: "T1"}

		_, err := reader.ReadSince(newSession(filepath.Join(t.TempDir(), "none.jsonl")), cursor)

		assert.ErrorIs(t, err, os.ErrNotExist)
		assert.Equal(t, int64(9), cursor.Offset)
		assert.Equal(t, "T1", cursor.Title)
	})
	t.Run("when messages are read, sets the session id on each of them", func(t *testing.T) {
		path := writeTranscript(t, humanLine(t, "u1", "hi")+buildSentLines(t, "tool1", `botmux send "ok"`)+buildInboundLine(t, "b1", "[BOTMUX_RECOVERY] continue")+botLine(t, "c1"))

		transcript, err := reader.ReadSince(&model.Session{ID: "s9", TranscriptPath: path}, model.NewTranscriptCursor("s9"))

		require.NoError(t, err)
		require.Len(t, transcript.HumanMessages, 1)
		require.Len(t, transcript.SessionMessages, 1)
		assert.Equal(t, "s9", transcript.HumanMessages[0].SessionID)
		assert.Equal(t, "s9", transcript.SessionMessages[0].SessionID)
		require.Len(t, transcript.SystemMessages, 1)
		assert.Equal(t, "s9", transcript.SystemMessages[0].SessionID)
		require.Len(t, transcript.BotMessages, 1)
		assert.Equal(t, "s9", transcript.BotMessages[0].SessionID)
	})
}
