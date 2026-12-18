package hookfile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const userCursorHooks = `{
  "version": 1,
  "hooks": {
    "preToolUse": [
      {"command": "/usr/local/bin/audit-shell", "matcher": "Shell", "timeout": 5}
    ],
    "stop": [
      {"command": "/usr/local/bin/stop-hook"}
    ]
  }
}`

func cursorFile(t *testing.T) *hookfile.EventFile {
	return hookfile.NewCursorFile(filepath.Join(t.TempDir(), ".cursor", "hooks.json"), newCommand())
}

func hookCommands(t *testing.T, path, event string) []string {
	t.Helper()
	var commands []string
	gjson.Get(readFile(t, path), "hooks."+event).ForEach(func(_, hook gjson.Result) bool {
		commands = append(commands, hook.Get("command").String())
		return true
	})
	return commands
}

// TestCursorFile covers:
// - when the file does not exist, Write creates it with version 1 and each hook right in its event's list, with its matcher and timeout
// - when Write runs again, Read says the hooks are current and Write leaves the file byte for byte
// - when the file has the user's hooks, keeps them in order and adds Kowalski's after the user's in the same event
// - when the file has Kowalski's hooks but no version, Read says they are not current and Write adds the version
// - when the file has another home's kow hooks, leaves them and counts them
// - when Remove runs, removes only this home's hooks and the events it emptied, and keeps the version and the hooks object Cursor needs
// - when the file is not valid JSON, returns ErrBadJSON and leaves the file
func TestCursorFile(t *testing.T) {
	specs := model.KowalskiHooks(model.HookTargetCursor)
	sessionRules := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow session-rules --runtime cursor"
	checkSend := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow check-send --runtime cursor"
	recordSend := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow record-send --runtime cursor"

	t.Run("when the file does not exist, Write creates it with version 1 and each hook right in its event's list, with its matcher and timeout", func(t *testing.T) {
		file := cursorFile(t)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, model.HookTargetCursor, file.Target())
		assert.JSONEq(t, `{
  "version": 1,
  "hooks": {
    "sessionStart": [{"command": "`+sessionRules+`", "timeout": 10}],
    "preToolUse": [{"command": "`+checkSend+`", "matcher": "^Shell$", "timeout": 10}],
    "postToolUse": [{"command": "`+recordSend+`", "matcher": "^Shell$", "timeout": 10}]
  }
}`, readFile(t, file.Path))
		state, err := file.Read(specs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 3}, state)
	})
	t.Run("when Write runs again, Read says the hooks are current and Write leaves the file byte for byte", func(t *testing.T) {
		file := cursorFile(t)
		writeFile(t, file.Path, userCursorHooks)
		require.NoError(t, file.Write(specs))
		before := readFile(t, file.Path)
		info, err := os.Stat(file.Path)
		require.NoError(t, err)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, before, readFile(t, file.Path))
		after, err := os.Stat(file.Path)
		require.NoError(t, err)
		assert.Equal(t, info.ModTime(), after.ModTime())
		state, err := file.Read(specs)
		require.NoError(t, err)
		assert.True(t, state.Current)
	})
	t.Run("when the file has the user's hooks, keeps them in order and adds Kowalski's after the user's in the same event", func(t *testing.T) {
		file := cursorFile(t)
		writeFile(t, file.Path, userCursorHooks)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{"/usr/local/bin/audit-shell", checkSend}, hookCommands(t, file.Path, "preToolUse"))
		assert.Equal(t, []string{"/usr/local/bin/stop-hook"}, hookCommands(t, file.Path, "stop"))
		assert.Equal(t, []string{sessionRules}, hookCommands(t, file.Path, "sessionStart"))
		assert.Equal(t, int64(1), gjson.Get(readFile(t, file.Path), "version").Int())
		assert.Equal(t, userCursorHooks, readFile(t, file.Path+".bak-before-kow"))
	})
	t.Run("when the file has Kowalski's hooks but no version, Read says they are not current and Write adds the version", func(t *testing.T) {
		file := cursorFile(t)
		require.NoError(t, file.Write(specs))
		writeFile(t, file.Path, `{"hooks":`+gjson.Get(readFile(t, file.Path), "hooks").Raw+`}`)

		state, err := file.Read(specs)
		require.NoError(t, err)
		require.NoError(t, file.Write(specs))

		assert.False(t, state.Current)
		assert.Equal(t, 3, state.Count)
		assert.Equal(t, int64(1), gjson.Get(readFile(t, file.Path), "version").Int())
		assert.Equal(t, []string{checkSend}, hookCommands(t, file.Path, "preToolUse"))
	})
	t.Run("when the file has another home's kow hooks, leaves them and counts them", func(t *testing.T) {
		file := cursorFile(t)
		other := hookfile.NewCursorFile(file.Path, otherHomeCommand())
		require.NoError(t, other.Write(specs))

		require.NoError(t, file.Write(specs))
		state, err := file.Read(specs)

		require.NoError(t, err)
		assert.True(t, state.Current)
		assert.Equal(t, 3, state.Count)
		assert.Equal(t, 3, state.OtherHomeCount)
		assert.Len(t, hookCommands(t, file.Path, "postToolUse"), 2)
	})
	t.Run("when Remove runs, removes only this home's hooks and the events it emptied, and keeps the version and the hooks object Cursor needs", func(t *testing.T) {
		withUser := cursorFile(t)
		writeFile(t, withUser.Path, userCursorHooks)
		require.NoError(t, withUser.Write(specs))
		alone := cursorFile(t)
		require.NoError(t, alone.Write(specs))

		removed, err := withUser.Remove()
		require.NoError(t, err)
		aloneRemoved, err := alone.Remove()
		require.NoError(t, err)

		assert.Equal(t, 3, removed)
		assert.JSONEq(t, userCursorHooks, readFile(t, withUser.Path))
		assert.Equal(t, 3, aloneRemoved)
		assert.JSONEq(t, `{"version": 1, "hooks": {}}`, readFile(t, alone.Path))
	})
	t.Run("when the file is not valid JSON, returns ErrBadJSON and leaves the file", func(t *testing.T) {
		file := cursorFile(t)
		writeFile(t, file.Path, `{"version": 1, "hooks": {`)

		err := file.Write(specs)

		assert.ErrorIs(t, err, hookfile.ErrBadJSON)
		assert.Equal(t, `{"version": 1, "hooks": {`, readFile(t, file.Path))
	})
}
