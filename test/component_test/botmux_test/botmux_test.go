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

func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/observe.json")
	require.NoError(t, err)
	return data
}

// TestParseObserve covers:
// - when the daemon probe is not ok, skips its sessions and returns its app id
// - when the session is not claude-code, keeps it with its cli
// - when the session has a thread link, uses it as the link
// - when the session has no thread link, uses the chat link
// - when the session has task fields, converts epoch milliseconds to time
// - when the raw row has a title and the identity a root message id, keeps both
// - when the raw row has a headless id, keeps it, and a chat session has none
// - when the data is not valid JSON, returns an error
func TestParseObserve(t *testing.T) {
	sessions, failedAppIDs, err := botmux.ParseObserve(readFixture(t))
	require.NoError(t, err)
	sessionMap := map[string]*model.Session{}
	for _, s := range sessions {
		sessionMap[s.ID] = s
	}

	t.Run("when the daemon probe is not ok, skips its sessions and returns its app id", func(t *testing.T) {
		assert.Equal(t, []string{"cli_b"}, failedAppIDs)
		assert.NotContains(t, sessionMap, "sess-7")
		assert.Contains(t, sessionMap, "sess-8")
	})
	t.Run("when the session is not claude-code, keeps it with its cli", func(t *testing.T) {
		assert.Equal(t, "codex", sessionMap["sess-6"].CLI)
		assert.Equal(t, "claude-code", sessionMap["sess-1"].CLI)
		assert.Len(t, sessions, 8)
	})
	t.Run("when the session has a thread link, uses it as the link", func(t *testing.T) {
		assert.Equal(t, "https://example.com/thread/1", sessionMap["sess-1"].Link)
	})
	t.Run("when the session has no thread link, uses the chat link", func(t *testing.T) {
		assert.Equal(t, "https://example.com/chat/3", sessionMap["sess-3"].Link)
	})
	t.Run("when the session has task fields, converts epoch milliseconds to time", func(t *testing.T) {
		s := sessionMap["sess-1"]
		assert.Equal(t, "needs_you", s.Task.Kind)
		assert.Equal(t, "attention", s.Task.Reason)
		assert.Equal(t, "please check", s.Task.Detail)
		assert.True(t, s.Task.At.Equal(time.UnixMilli(1700000050000)))
		assert.True(t, s.LastActivityAt.Equal(time.UnixMilli(1700000000001)))
		assert.True(t, sessionMap["sess-4"].Task.At.IsZero())
		assert.True(t, sessionMap["sess-5"].Closed)
	})
	t.Run("when the raw row has a title and the identity a root message id, keeps both", func(t *testing.T) {
		assert.Equal(t, "看下 codex 会话", sessionMap["sess-6"].Title)
		assert.Equal(t, "om_root6", sessionMap["sess-6"].RootMessageID)
		assert.Empty(t, sessionMap["sess-1"].Title)
	})
	t.Run("when the raw row has a headless id, keeps it, and a chat session has none", func(t *testing.T) {
		assert.Equal(t, "hl_9", sessionMap["sess-9"].HeadlessID)
		assert.Empty(t, sessionMap["sess-8"].HeadlessID)
	})
	t.Run("when the data is not valid JSON, returns an error", func(t *testing.T) {
		_, _, err := botmux.ParseObserve([]byte("not json"))
		assert.Error(t, err)
	})
}

// TestFindTranscript covers:
// - when a project directory has the session file, returns its path
// - when no project directory has the session file, returns an empty path and no error
func TestFindTranscript(t *testing.T) {
	projectsDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectsDir, "-work-1"), 0o755))
	want := filepath.Join(projectsDir, "-work-1", "sess-1.jsonl")
	require.NoError(t, os.WriteFile(want, nil, 0o644))

	t.Run("when a project directory has the session file, returns its path", func(t *testing.T) {
		got, err := botmux.FindTranscript(projectsDir, "sess-1")
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})
	t.Run("when no project directory has the session file, returns an empty path and no error", func(t *testing.T) {
		got, err := botmux.FindTranscript(projectsDir, "sess-2")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

// TestSessionListerList covers:
// - when botmux observe succeeds, fills the transcript path of sessions that have one
// - when botmux observe runs past the timeout, stops it and returns ErrTimeout
// - when made by NewSessionLister, gives botmux observe a deadline
// - when botmux observe fails, returns an error
// - when the botmux command exits with an error, returns what it printed to stderr
func TestSessionListerList(t *testing.T) {
	data := readFixture(t)

	t.Run("when botmux observe succeeds, fills the transcript path of sessions that have one", func(t *testing.T) {
		projectsDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(projectsDir, "-work-2"), 0o755))
		want := filepath.Join(projectsDir, "-work-2", "sess-2.jsonl")
		require.NoError(t, os.WriteFile(want, nil, 0o644))
		lister := &botmux.SessionLister{
			ProjectsDir: projectsDir,
			RunObserve:  func(ctx context.Context) ([]byte, error) { return data, nil },
		}

		sessions, failedAppIDs, err := lister.List(context.Background())
		require.NoError(t, err)
		assert.Equal(t, []string{"cli_b"}, failedAppIDs)
		for _, s := range sessions {
			if s.ID == "sess-2" {
				assert.Equal(t, want, s.TranscriptPath)
			} else {
				assert.Empty(t, s.TranscriptPath)
			}
		}
	})
	t.Run("when botmux observe runs past the timeout, stops it and returns ErrTimeout", func(t *testing.T) {
		lister := &botmux.SessionLister{
			ProjectsDir: t.TempDir(),
			Timeout:     10 * time.Millisecond,
			RunObserve: func(ctx context.Context) ([]byte, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}

		_, _, err := lister.List(context.Background())

		assert.ErrorIs(t, err, botmux.ErrTimeout)
	})
	t.Run("when made by NewSessionLister, gives botmux observe a deadline", func(t *testing.T) {
		lister, err := botmux.NewSessionLister()
		require.NoError(t, err)
		hasDeadline := false
		lister.RunObserve = func(ctx context.Context) ([]byte, error) {
			_, hasDeadline = ctx.Deadline()
			return data, nil
		}

		_, _, err = lister.List(context.Background())

		require.NoError(t, err)
		assert.True(t, hasDeadline)
	})
	t.Run("when botmux observe fails, returns an error", func(t *testing.T) {
		lister := &botmux.SessionLister{
			ProjectsDir: t.TempDir(),
			RunObserve:  func(ctx context.Context) ([]byte, error) { return nil, assert.AnError },
		}

		_, _, err := lister.List(context.Background())
		assert.ErrorIs(t, err, assert.AnError)
	})
	t.Run("when the botmux command exits with an error, returns what it printed to stderr", func(t *testing.T) {
		binDir := t.TempDir()
		script := "#!/bin/sh\necho 'ERR_DLOPEN_FAILED: pty.node' >&2\nexit 1\n"
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "botmux"), []byte(script), 0o755))
		t.Setenv("PATH", binDir)
		lister, err := botmux.NewSessionLister()
		require.NoError(t, err)

		_, _, err = lister.List(context.Background())

		assert.ErrorContains(t, err, "exit status 1")
		assert.ErrorContains(t, err, "ERR_DLOPEN_FAILED: pty.node")
	})
}

// TestParseObserveTokenUsage covers:
// - when the raw row counts tokens without a split by model, keeps the totals under the model the session runs and the turns, and leaves the split empty
// - when the raw row splits the tokens by model, keeps the split too
// - when the raw row counts no tokens and has no spawn time, the session has neither
func TestParseObserveTokenUsage(t *testing.T) {
	const observe = `{"schemaVersion":1,"daemons":[{"larkAppId":"cli_a","probe":{"status":"ok"},"sessions":[
{"identity":{"sessionId":"claude"},"cli":{"id":"claude-code"},"raw":{"spawnedAt":1797366785761,
 "tokenUsage":{"in":2744371,"out":14585,"inputTokens":48,"outputTokens":14585,"cacheReadTokens":2602513,"cacheCreateTokens":141810,"model":"claude-opus-5-5","turns":23}}},
{"identity":{"sessionId":"agy"},"cli":{"id":"antigravity"},"raw":{
 "tokenUsage":{"in":52452,"out":1176,"inputTokens":22336,"outputTokens":1176,"cacheReadTokens":30116,"cacheCreateTokens":0,"model":"gemini-4-neon",
  "models":[{"model":"gemini-4-neon","inputTokens":22000,"outputTokens":1000,"cacheReadTokens":30116,"cacheCreateTokens":0},
            {"model":"gemini-4-flash","inputTokens":336,"outputTokens":176,"cacheReadTokens":0,"cacheCreateTokens":0}],"turns":3}}},
{"identity":{"sessionId":"quiet"},"cli":{"id":"codex"},"raw":{}}]}]}`
	sessions, _, err := botmux.ParseObserve([]byte(observe))
	require.NoError(t, err)
	require.Len(t, sessions, 3)

	t.Run("when the raw row counts tokens without a split by model, keeps the totals under the model the session runs and the turns, and leaves the split empty", func(t *testing.T) {
		assert.Equal(t, &model.SessionTokenUsage{
			Model:  "claude-opus-5-5",
			Totals: model.TokenCounts{Input: 48, Output: 14585, CacheRead: 2602513, CacheCreate: 141810},
			Turns:  23,
		}, sessions[0].TokenUsage)
		assert.True(t, sessions[0].SpawnedAt.Equal(time.UnixMilli(1797366785761)))
	})
	t.Run("when the raw row splits the tokens by model, keeps the split too", func(t *testing.T) {
		usage := sessions[1].TokenUsage
		require.NotNil(t, usage)
		assert.Equal(t, []model.ModelTokens{
			{Model: "gemini-4-neon", Tokens: model.TokenCounts{Input: 22000, Output: 1000, CacheRead: 30116}},
			{Model: "gemini-4-flash", Tokens: model.TokenCounts{Input: 336, Output: 176}},
		}, usage.ByModel)
		assert.Equal(t, int64(3), usage.Turns)
	})
	t.Run("when the raw row counts no tokens and has no spawn time, the session has neither", func(t *testing.T) {
		assert.Nil(t, sessions[2].TokenUsage)
		assert.True(t, sessions[2].SpawnedAt.IsZero())
	})
}

// TestSessionTokenReaderRead covers:
// - when botmux observe answers with the session itself, not a list of daemons, returns the tokens of its raw row
// - when the raw row counts no tokens, returns nil
// - when botmux has no such session, returns an error with the probe's status
// - when botmux observe runs past the timeout, stops it and returns ErrTimeout
// - when botmux observe fails, returns an error
// - when made by NewSessionTokenReader, asks botmux observe for the one session with its raw row
func TestSessionTokenReaderRead(t *testing.T) {
	ctx := context.Background()
	answer := func(data string) func(ctx context.Context, sessionID string) ([]byte, error) {
		return func(ctx context.Context, sessionID string) ([]byte, error) { return []byte(data), nil }
	}

	t.Run("when botmux observe answers with the session itself, not a list of daemons, returns the tokens of its raw row", func(t *testing.T) {
		data, err := os.ReadFile("testdata/observe_session.json")
		require.NoError(t, err)
		reader := &botmux.SessionTokenReader{RunObserveSession: answer(string(data))}

		usage, err := reader.Read(ctx, "sess-1")

		require.NoError(t, err)
		assert.Equal(t, &model.SessionTokenUsage{
			Model:  "claude-opus-5-5",
			Totals: model.TokenCounts{Input: 16, Output: 1519, CacheRead: 579902, CacheCreate: 62731},
			Turns:  8,
		}, usage)
	})
	t.Run("when the raw row counts no tokens, returns nil", func(t *testing.T) {
		reader := &botmux.SessionTokenReader{RunObserveSession: answer(`{"probe":{"status":"ok"},"identity":{"sessionId":"agy"},"closed":false,"raw":{"tokenUsage":null}}`)}

		usage, err := reader.Read(ctx, "agy")

		require.NoError(t, err)
		assert.Nil(t, usage)
	})
	t.Run("when botmux has no such session, returns an error with the probe's status", func(t *testing.T) {
		reader := &botmux.SessionTokenReader{RunObserveSession: answer(`{"probe":{"status":"not_found"},"identity":{"sessionId":"gone"},"closed":"unknown"}`)}

		_, err := reader.Read(ctx, "gone")

		assert.ErrorContains(t, err, "not_found")
	})
	t.Run("when botmux observe runs past the timeout, stops it and returns ErrTimeout", func(t *testing.T) {
		reader := &botmux.SessionTokenReader{
			Timeout: 10 * time.Millisecond,
			RunObserveSession: func(ctx context.Context, sessionID string) ([]byte, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}

		_, err := reader.Read(ctx, "slow")

		assert.ErrorIs(t, err, botmux.ErrTimeout)
	})
	t.Run("when botmux observe fails, returns an error", func(t *testing.T) {
		reader := &botmux.SessionTokenReader{RunObserveSession: func(ctx context.Context, sessionID string) ([]byte, error) { return nil, assert.AnError }}

		_, err := reader.Read(ctx, "s1")

		assert.ErrorIs(t, err, assert.AnError)
	})
	t.Run("when made by NewSessionTokenReader, asks botmux observe for the one session with its raw row", func(t *testing.T) {
		binDir := t.TempDir()
		argsPath := filepath.Join(binDir, "args")
		script := "#!/bin/sh\necho \"$@\" > " + argsPath + "\necho '{\"probe\":{\"status\":\"ok\"},\"raw\":{}}'\n"
		require.NoError(t, os.WriteFile(filepath.Join(binDir, "botmux"), []byte(script), 0o755))
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		_, err := botmux.NewSessionTokenReader().Read(ctx, "sess-9")

		require.NoError(t, err)
		args, err := os.ReadFile(argsPath)
		require.NoError(t, err)
		assert.Equal(t, "observe --session sess-9 --include-raw\n", string(args))
	})
}
