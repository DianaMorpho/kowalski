package hookfile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
	"github.com/DianaMorpho/kowalski/internal/model"
)

var botmuxSpecs = []*model.HookSpec{
	{Event: "outbound.reply", Args: []string{"wake"}, Timeout: 3 * time.Second},
	{Event: "topic.new", Args: []string{"record-received"}, Timeout: 3 * time.Second, FullContent: true},
}

type botmuxEntry struct {
	Event     string         `json:"event"`
	Command   string         `json:"command"`
	TimeoutMs int64          `json:"timeoutMs"`
	Redact    map[string]any `json:"redact,omitempty"`
}

func readBotmuxEntries(t *testing.T, path string) []*botmuxEntry {
	t.Helper()
	var entries []*botmuxEntry
	require.NoError(t, json.Unmarshal([]byte(readFile(t, path)), &entries))
	return entries
}

func botmuxEntryJSON(t *testing.T, event, command string) string {
	t.Helper()
	data, err := json.Marshal(&botmuxEntry{Event: event, Command: command, TimeoutMs: 3000})
	require.NoError(t, err)
	return string(data)
}

// TestBotmuxFile covers:
// - when the file does not exist, Read says the hooks are not current and counts none
// - when the file does not exist, Write creates it with one entry per spec
// - when Write runs again, leaves the file byte for byte
// - when the file has the user's entries, keeps them in order and adds the hooks after them
// - when the file has this home's older entries, replaces them where they were
// - when the file has another home's kow entries, leaves them and counts them
// - when Remove runs, removes only this home's entries and returns how many
// - when Remove finds no entry of this home, writes nothing and returns 0
// - when Write changes an existing file, keeps the original next to it once
// - when the file is not valid JSON, returns ErrBadJSON and leaves the file
// - when the file is not a JSON array, returns ErrBadShape
func TestBotmuxFile(t *testing.T) {
	userEntry := `{"event":"outbound.send","command":"/usr/local/bin/notify","timeoutMs":1000}`

	t.Run("when the file does not exist, Read says the hooks are not current and counts none", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}

		state, err := file.Read(botmuxSpecs)

		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path}, state)
	})
	t.Run("when the file does not exist, Write creates it with one entry per spec", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "data", "hooks.json"), Command: newCommand()}

		require.NoError(t, file.Write(botmuxSpecs))

		assert.Equal(t, []*botmuxEntry{
			{Event: "outbound.reply", Command: "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow wake", TimeoutMs: 3000},
			{
				Event:     "topic.new",
				Command:   "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow record-received",
				TimeoutMs: 3000,
				Redact:    map[string]any{"fullContentEvents": []any{"topic.new"}},
			},
		}, readBotmuxEntries(t, file.Path))
		state, err := file.Read(botmuxSpecs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 2}, state)
	})
	t.Run("when Write runs again, leaves the file byte for byte", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		writeFile(t, file.Path, "["+userEntry+"]")
		require.NoError(t, file.Write(botmuxSpecs))
		before := readFile(t, file.Path)

		require.NoError(t, file.Write(botmuxSpecs))

		assert.Equal(t, before, readFile(t, file.Path))
	})
	t.Run("when the file has the user's entries, keeps them in order and adds the hooks after them", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		secondUserEntry := `{"event":"session.exit","command":"/usr/local/bin/cleanup","timeoutMs":500,"note":"mine"}`
		writeFile(t, file.Path, "["+userEntry+","+secondUserEntry+"]")

		require.NoError(t, file.Write(botmuxSpecs))

		var raw []map[string]any
		require.NoError(t, json.Unmarshal([]byte(readFile(t, file.Path)), &raw))
		require.Len(t, raw, 4)
		assert.Equal(t, "/usr/local/bin/notify", raw[0]["command"])
		assert.Equal(t, map[string]any{"event": "session.exit", "command": "/usr/local/bin/cleanup", "timeoutMs": 500.0, "note": "mine"}, raw[1])
		assert.Equal(t, "outbound.reply", raw[2]["event"])
		assert.Equal(t, "topic.new", raw[3]["event"])
	})
	t.Run("when the file has this home's older entries, replaces them where they were", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		old := botmuxEntryJSON(t, "outbound.reply", oldCommand().Render([]string{"wake"}))
		writeFile(t, file.Path, "["+userEntry+","+old+`,{"event":"thread.reply","command":"/usr/local/bin/log","timeoutMs":1}]`)
		state, err := file.Read(botmuxSpecs)
		require.NoError(t, err)
		require.Equal(t, &model.HookFileState{Path: file.Path, Count: 1}, state)

		require.NoError(t, file.Write(botmuxSpecs))

		entries := readBotmuxEntries(t, file.Path)
		require.Len(t, entries, 4)
		assert.Equal(t, []string{
			"/usr/local/bin/notify",
			"/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow wake",
			"/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow record-received",
			"/usr/local/bin/log",
		}, []string{entries[0].Command, entries[1].Command, entries[2].Command, entries[3].Command})
	})
	t.Run("when the file has another home's kow entries, leaves them and counts them", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		other := botmuxEntryJSON(t, "outbound.reply", otherHomeCommand().Render([]string{"wake"}))
		writeFile(t, file.Path, "["+other+"]")

		require.NoError(t, file.Write(botmuxSpecs))

		entries := readBotmuxEntries(t, file.Path)
		require.Len(t, entries, 3)
		assert.Equal(t, otherHomeCommand().Render([]string{"wake"}), entries[0].Command)
		state, err := file.Read(botmuxSpecs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 2, OtherHomeCount: 1}, state)
	})
	t.Run("when Remove runs, removes only this home's entries and returns how many", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		other := botmuxEntryJSON(t, "outbound.reply", otherHomeCommand().Render([]string{"wake"}))
		writeFile(t, file.Path, "["+userEntry+","+other+"]")
		require.NoError(t, file.Write(botmuxSpecs))

		removed, err := file.Remove()

		require.NoError(t, err)
		assert.Equal(t, 2, removed)
		entries := readBotmuxEntries(t, file.Path)
		require.Len(t, entries, 2)
		assert.Equal(t, "/usr/local/bin/notify", entries[0].Command)
		assert.Equal(t, otherHomeCommand().Render([]string{"wake"}), entries[1].Command)
	})
	t.Run("when Remove finds no entry of this home, writes nothing and returns 0", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		original := "[ " + userEntry + " ]"
		writeFile(t, file.Path, original)

		removed, err := file.Remove()

		require.NoError(t, err)
		assert.Zero(t, removed)
		assert.Equal(t, original, readFile(t, file.Path))
		assert.NoFileExists(t, file.Path+".bak-before-kow")
	})
	t.Run("when Write changes an existing file, keeps the original next to it once", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		original := "[" + userEntry + "]"
		writeFile(t, file.Path, original)

		require.NoError(t, file.Write(botmuxSpecs))
		_, err := file.Remove()
		require.NoError(t, err)

		assert.Equal(t, original, readFile(t, file.Path+".bak-before-kow"))
	})
	t.Run("when the file is not valid JSON, returns ErrBadJSON and leaves the file", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		writeFile(t, file.Path, `[{"event":`)

		_, readErr := file.Read(botmuxSpecs)
		writeErr := file.Write(botmuxSpecs)
		_, removeErr := file.Remove()

		assert.ErrorIs(t, readErr, hookfile.ErrBadJSON)
		assert.ErrorIs(t, writeErr, hookfile.ErrBadJSON)
		assert.ErrorIs(t, removeErr, hookfile.ErrBadJSON)
		assert.Equal(t, `[{"event":`, readFile(t, file.Path))
	})
	t.Run("when the file is not a JSON array, returns ErrBadShape", func(t *testing.T) {
		file := &hookfile.BotmuxFile{Path: filepath.Join(t.TempDir(), "hooks.json"), Command: newCommand()}
		writeFile(t, file.Path, `{"hooks":[]}`)

		err := file.Write(botmuxSpecs)

		assert.ErrorIs(t, err, hookfile.ErrBadShape)
		data, readErr := os.ReadFile(file.Path)
		require.NoError(t, readErr)
		assert.Equal(t, `{"hooks":[]}`, string(data))
	})
}
