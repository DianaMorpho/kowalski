package hookfile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const userAntigravityGroup = `{"PreToolUse":[{"matcher":"ask_question","hooks":[{"type":"command","command":"/usr/local/bin/botmux hook antigravity","timeout":90000}]}]}`

func antigravityFile(t *testing.T) *hookfile.AntigravityFile {
	return &hookfile.AntigravityFile{Path: filepath.Join(t.TempDir(), "config", "hooks.json"), Command: newCommand()}
}

func groupNames(t *testing.T, path string) []string {
	t.Helper()
	var names []string
	gjson.Parse(readFile(t, path)).ForEach(func(key, _ gjson.Result) bool {
		names = append(names, key.String())
		return true
	})
	return names
}

// TestAntigravityFile covers:
// - when the file does not exist, Read says the hooks are not current and counts none
// - when the file does not exist, Write creates it with a kowalski group, tool hooks under a matcher and the others right in the event
// - when Write runs again, leaves the file byte for byte
// - when the file has the user's groups, keeps them in order and adds the kowalski group after them
// - when a user group is named kowalski, names the group kowalski-2
// - when this home's group has another name, rewrites it under that name
// - when the file has another home's kow group, leaves it and counts it
// - when Remove runs, removes only this home's group and returns how many hooks it had
// - when Remove finds no group of this home, writes nothing and returns 0
// - when the file is not a JSON object, returns ErrBadShape
func TestAntigravityFile(t *testing.T) {
	specs := model.KowalskiHooks(model.HookTargetAntigravity)
	sessionRules := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow session-rules --runtime antigravity"
	checkSend := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow check-send --runtime antigravity"
	recordSend := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow record-send --runtime antigravity"

	t.Run("when the file does not exist, Read says the hooks are not current and counts none", func(t *testing.T) {
		file := antigravityFile(t)

		state, err := file.Read(specs)

		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path}, state)
	})
	t.Run("when the file does not exist, Write creates it with a kowalski group, tool hooks under a matcher and the others right in the event", func(t *testing.T) {
		file := antigravityFile(t)

		require.NoError(t, file.Write(specs))

		assert.JSONEq(t, `{"kowalski": {
			"PreInvocation": [{"type": "command", "command": "`+sessionRules+`", "timeout": 10}],
			"PreToolUse": [{"matcher": "run_command", "hooks": [{"type": "command", "command": "`+checkSend+`", "timeout": 10}]}],
			"PostToolUse": [{"matcher": "run_command", "hooks": [{"type": "command", "command": "`+recordSend+`", "timeout": 10}]}]
		}}`, readFile(t, file.Path))
		state, err := file.Read(specs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 3}, state)
	})
	t.Run("when Write runs again, leaves the file byte for byte", func(t *testing.T) {
		file := antigravityFile(t)
		writeFile(t, file.Path, `{"botmux":`+userAntigravityGroup+`}`)
		require.NoError(t, file.Write(specs))
		before := readFile(t, file.Path)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, before, readFile(t, file.Path))
	})
	t.Run("when the file has the user's groups, keeps them in order and adds the kowalski group after them", func(t *testing.T) {
		file := antigravityFile(t)
		writeFile(t, file.Path, `{"botmux":`+userAntigravityGroup+`,"mine":{"PreInvocation":[{"type":"command","command":"/usr/local/bin/hello"}]}}`)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{"botmux", "mine", "kowalski"}, groupNames(t, file.Path))
		assert.JSONEq(t, userAntigravityGroup, gjson.Get(readFile(t, file.Path), "botmux").Raw)
	})
	t.Run("when a user group is named kowalski, names the group kowalski-2", func(t *testing.T) {
		file := antigravityFile(t)
		writeFile(t, file.Path, `{"kowalski":`+userAntigravityGroup+`}`)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{"kowalski", "kowalski-2"}, groupNames(t, file.Path))
		assert.JSONEq(t, userAntigravityGroup, gjson.Get(readFile(t, file.Path), "kowalski").Raw)
	})
	t.Run("when this home's group has another name, rewrites it under that name", func(t *testing.T) {
		file := antigravityFile(t)
		old := `{"PreInvocation":[{"type":"command","command":"` + oldCommand().Render([]string{"session-rules", "--runtime", "antigravity"}) + `","timeout":10}]}`
		writeFile(t, file.Path, `{"my-kow":`+old+`,"botmux":`+userAntigravityGroup+`}`)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{"my-kow", "botmux"}, groupNames(t, file.Path))
		assert.Equal(t, sessionRules, gjson.Get(readFile(t, file.Path), "my-kow.PreInvocation.0.command").String())
	})
	t.Run("when the file has another home's kow group, leaves it and counts it", func(t *testing.T) {
		file := antigravityFile(t)
		other := `{"PreInvocation":[{"type":"command","command":"` + otherHomeCommand().Render([]string{"session-rules"}) + `","timeout":10}]}`
		writeFile(t, file.Path, `{"kowalski":`+other+`}`)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{"kowalski", "kowalski-2"}, groupNames(t, file.Path))
		assert.JSONEq(t, other, gjson.Get(readFile(t, file.Path), "kowalski").Raw)
		state, err := file.Read(specs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 3, OtherHomeCount: 1}, state)
	})
	t.Run("when Remove runs, removes only this home's group and returns how many hooks it had", func(t *testing.T) {
		file := antigravityFile(t)
		writeFile(t, file.Path, `{"botmux":`+userAntigravityGroup+`}`)
		require.NoError(t, file.Write(specs))

		removed, err := file.Remove()

		require.NoError(t, err)
		assert.Equal(t, 3, removed)
		assert.JSONEq(t, `{"botmux":`+userAntigravityGroup+`}`, readFile(t, file.Path))
	})
	t.Run("when Remove finds no group of this home, writes nothing and returns 0", func(t *testing.T) {
		file := antigravityFile(t)
		original := `{ "botmux": ` + userAntigravityGroup + ` }`
		writeFile(t, file.Path, original)

		removed, err := file.Remove()

		require.NoError(t, err)
		assert.Zero(t, removed)
		assert.Equal(t, original, readFile(t, file.Path))
	})
	t.Run("when the file is not a JSON object, returns ErrBadShape", func(t *testing.T) {
		file := antigravityFile(t)
		writeFile(t, file.Path, `["kowalski"]`)

		_, err := file.Read(specs)

		assert.ErrorIs(t, err, hookfile.ErrBadShape)
		assert.True(t, strings.HasPrefix(readFile(t, file.Path), `["kowalski"]`))
	})
}
