package botmux

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestParseObserveLastInput covers:
// - when the raw row previews the user's last input, keeps its whole text and time
// - when botmux says a bot sent the last input, marks it from a bot
// - when botmux writes the time as a string or shows only the short preview, still reads them
// - when the raw row previews no input, the session has none
func TestParseObserveLastInput(t *testing.T) {
	const observe = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_a","probe":{"status":"ok"},"sessions":[
{"identity":{"sessionId":"user"},"cli":{"id":"codex-wrapper"},"raw":{"previewUserText":"帮我补","previewUserFullText":"帮我补单测\n全部","previewUserAt":1797366782552,"lastInputFromBot":false}},
{"identity":{"sessionId":"bot"},"cli":{"id":"codex-wrapper"},"raw":{"previewUserFullText":"请 review","previewUserAt":1797366782000,"lastInputFromBot":true}},
{"identity":{"sessionId":"string"},"cli":{"id":"cursor-agent"},"raw":{"previewUserText":"继续","previewUserAt":"1797366781000"}},
{"identity":{"sessionId":"none"},"cli":{"id":"codex"},"raw":{"previewUserAt":null}}]}]}`
	sessions, _, err := botmux.ParseObserve([]byte(observe))
	require.NoError(t, err)
	require.Len(t, sessions, 4)

	t.Run("when the raw row previews the user's last input, keeps its whole text and time", func(t *testing.T) {
		assert.Equal(t, &model.SessionInput{Text: "帮我补单测\n全部", At: time.UnixMilli(1797366782552).UTC()}, sessions[0].LastInput)
	})
	t.Run("when botmux says a bot sent the last input, marks it from a bot", func(t *testing.T) {
		require.NotNil(t, sessions[1].LastInput)
		assert.True(t, sessions[1].LastInput.FromBot)
	})
	t.Run("when botmux writes the time as a string or shows only the short preview, still reads them", func(t *testing.T) {
		assert.Equal(t, &model.SessionInput{Text: "继续", At: time.UnixMilli(1797366781000).UTC()}, sessions[2].LastInput)
	})
	t.Run("when the raw row previews no input, the session has none", func(t *testing.T) {
		assert.Nil(t, sessions[3].LastInput)
	})
}

// TestSessionTokenReaderReadSession covers:
// - when botmux observe --session answers, returns the tokens and the preview of the last input of its raw row
// - when the raw row has neither, returns neither
func TestSessionTokenReaderReadSession(t *testing.T) {
	ctx := context.Background()
	answer := func(data string) func(ctx context.Context, sessionID string) ([]byte, error) {
		return func(ctx context.Context, sessionID string) ([]byte, error) { return []byte(data), nil }
	}

	t.Run("when botmux observe --session answers, returns the tokens and the preview of the last input of its raw row", func(t *testing.T) {
		reader := &botmux.SessionTokenReader{RunObserveSession: answer(`{"probe":{"status":"ok"},"raw":{"previewUserFullText":"用方案 B","previewUserAt":1797366790000,
"tokenUsage":{"in":1200,"out":30,"inputTokens":200,"outputTokens":30,"cacheReadTokens":1000,"cacheCreateTokens":0,"model":"gpt-5","turns":2}}}`)}

		observed, err := reader.ReadSession(ctx, "codex")

		require.NoError(t, err)
		assert.Equal(t, &model.SessionTokenUsage{Model: "gpt-5", Totals: model.TokenCounts{Input: 200, Output: 30, CacheRead: 1000}, Turns: 2}, observed.TokenUsage)
		assert.Equal(t, &model.SessionInput{Text: "用方案 B", At: time.UnixMilli(1797366790000).UTC()}, observed.LastInput)
	})
	t.Run("when the raw row has neither, returns neither", func(t *testing.T) {
		reader := &botmux.SessionTokenReader{RunObserveSession: answer(`{"probe":{"status":"ok"},"raw":{"tokenUsage":null}}`)}

		observed, err := reader.ReadSession(ctx, "cursor")

		require.NoError(t, err)
		assert.Nil(t, observed.TokenUsage)
		assert.Nil(t, observed.LastInput)
	})
}

// TestContentFileReaderTakeContentFiles covers:
// - when a message was sent from a content file this machine can read, takes the whole file over botmux's preview, relative to the working directory or absolute
// - when the file can not be read, or the message has none, keeps the text
func TestContentFileReaderTakeContentFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "reply.md"), []byte("完整正文"), 0o600))
	absolute := filepath.Join(t.TempDir(), "abs.md")
	require.NoError(t, os.WriteFile(absolute, []byte("绝对路径正文"), 0o600))

	t.Run("when a message was sent from a content file this machine can read, takes the whole file over botmux's preview, relative to the working directory or absolute", func(t *testing.T) {
		relative := &model.SessionMessage{Message: model.Message{Text: "完整…"}, ContentFile: "reply.md"}
		fromAbsolute := &model.SessionMessage{ContentFile: absolute}

		botmux.ContentFileReader{}.TakeContentFiles([]*model.SessionMessage{relative, fromAbsolute}, dir)

		assert.Equal(t, "完整正文", relative.Text)
		assert.Equal(t, "绝对路径正文", fromAbsolute.Text)
	})
	t.Run("when the file can not be read, or the message has none, keeps the text", func(t *testing.T) {
		missing := &model.SessionMessage{Message: model.Message{Text: "前 4000 字"}, ContentFile: "gone.md"}
		plain := &model.SessionMessage{Message: model.Message{Text: "短消息"}}

		botmux.ContentFileReader{}.TakeContentFiles([]*model.SessionMessage{missing, plain}, dir)

		assert.Equal(t, "前 4000 字", missing.Text)
		assert.Equal(t, "短消息", plain.Text)
	})
}
