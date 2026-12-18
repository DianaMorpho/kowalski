package hookfile

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const userSettings = `{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {"matcher": "AskUserQuestion", "hooks": [{"type": "command", "command": "/usr/local/bin/ask-hook", "timeout": 5}]}
    ],
    "Stop": [
      {"hooks": [{"type": "command", "command": "/usr/local/bin/stop-hook"}]}
    ]
  },
  "statusLine": {"type": "command", "command": "/usr/local/bin/status"}
}`

func claudeFile(t *testing.T) *hookfile.EventFile {
	return &hookfile.EventFile{HookTarget: model.HookTargetClaude, Path: filepath.Join(t.TempDir(), "settings.json"), Command: newCommand()}
}

func eventGroupJSON(t *testing.T, matcher, command string) string {
	t.Helper()
	group := map[string]any{"hooks": []map[string]any{{"type": "command", "command": command, "timeout": 10}}}
	if matcher != "" {
		group["matcher"] = matcher
	}
	data, err := json.Marshal(group)
	require.NoError(t, err)
	return string(data)
}

func groupCommands(t *testing.T, path, event string) []string {
	t.Helper()
	var commands []string
	gjson.Get(readFile(t, path), "hooks."+event).ForEach(func(_, group gjson.Result) bool {
		commands = append(commands, group.Get("hooks.0.command").String())
		return true
	})
	return commands
}

// TestEventFile covers:
// - when the file does not exist, Read says the hooks are not current and counts none
// - when the file does not exist, Write creates it with one group per spec under its event
// - when Write runs again, leaves the file byte for byte
// - when the file has other settings and the user's hooks, keeps them in order and adds the groups after the user's
// - when the file has this home's older groups, replaces them where they were
// - when the file has another home's kow groups, leaves them and counts them
// - when a group mixes a user command with a kow command of this home, leaves it to the user
// - when Remove runs, removes only this home's groups and the events and the hooks object it emptied
// - when Remove finds no group of this home, writes nothing and returns 0
// - when the file is not valid JSON, returns ErrBadJSON and leaves the file
// - when the file, its hooks or one of its events does not have the shape the CLI writes, returns ErrBadShape
func TestEventFile(t *testing.T) {
	specs := model.KowalskiHooks(model.HookTargetClaude)
	sessionRules := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow session-rules --runtime claude"
	checkSend := "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow check-send --runtime claude"

	t.Run("when the file does not exist, Read says the hooks are not current and counts none", func(t *testing.T) {
		file := claudeFile(t)

		state, err := file.Read(specs)

		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path}, state)
	})
	t.Run("when the file does not exist, Write creates it with one group per spec under its event", func(t *testing.T) {
		file := claudeFile(t)

		require.NoError(t, file.Write(specs))

		var settings map[string]any
		require.NoError(t, json.Unmarshal([]byte(readFile(t, file.Path)), &settings))
		assert.Equal(t, map[string]any{"hooks": map[string]any{
			"SessionStart": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": sessionRules, "timeout": 10.0}}}},
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks":   []any{map[string]any{"type": "command", "command": checkSend, "timeout": 10.0}},
			}},
		}}, settings)
		state, err := file.Read(specs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 2}, state)
	})
	t.Run("when Write runs again, leaves the file byte for byte", func(t *testing.T) {
		file := claudeFile(t)
		writeFile(t, file.Path, userSettings)
		require.NoError(t, file.Write(specs))
		before := readFile(t, file.Path)

		require.NoError(t, file.Write(specs))

		assert.Equal(t, before, readFile(t, file.Path))
	})
	t.Run("when the file has other settings and the user's hooks, keeps them in order and adds the groups after the user's", func(t *testing.T) {
		file := claudeFile(t)
		writeFile(t, file.Path, userSettings)

		require.NoError(t, file.Write(specs))

		content := readFile(t, file.Path)
		keys := []string{`"permissions"`, `"model"`, `"hooks"`, `"PreToolUse"`, `"Stop"`, `"SessionStart"`, `"statusLine"`}
		positions := make([]int, len(keys))
		for i, key := range keys {
			positions[i] = strings.Index(content, key)
			require.NotEqual(t, -1, positions[i], key)
		}
		assert.IsIncreasing(t, positions)
		assert.Equal(t, []string{"/usr/local/bin/ask-hook", checkSend}, groupCommands(t, file.Path, "PreToolUse"))
		assert.Equal(t, []string{"/usr/local/bin/stop-hook"}, groupCommands(t, file.Path, "Stop"))
		assert.Equal(t, []string{sessionRules}, groupCommands(t, file.Path, "SessionStart"))
		assert.JSONEq(t, `{"allow": ["Bash(ls:*)"]}`, gjson.Get(content, "permissions").Raw)
		assert.Equal(t, "opus", gjson.Get(content, "model").String())
		assert.Equal(t, "/usr/local/bin/status", gjson.Get(content, "statusLine.command").String())
	})
	t.Run("when the file has this home's older groups, replaces them where they were", func(t *testing.T) {
		file := claudeFile(t)
		writeFile(t, file.Path, fmt.Sprintf(`{"hooks":{"PreToolUse":[%s,%s,%s]}}`,
			eventGroupJSON(t, "AskUserQuestion", "/usr/local/bin/ask-hook"),
			eventGroupJSON(t, "Bash", oldCommand().Render([]string{"check-send"})),
			eventGroupJSON(t, "Write", "/usr/local/bin/write-hook")))

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{"/usr/local/bin/ask-hook", checkSend, "/usr/local/bin/write-hook"}, groupCommands(t, file.Path, "PreToolUse"))
		assert.Equal(t, []string{sessionRules}, groupCommands(t, file.Path, "SessionStart"))
	})
	t.Run("when the file has another home's kow groups, leaves them and counts them", func(t *testing.T) {
		file := claudeFile(t)
		other := otherHomeCommand().Render([]string{"check-send"})
		writeFile(t, file.Path, fmt.Sprintf(`{"hooks":{"PreToolUse":[%s]}}`, eventGroupJSON(t, "Bash", other)))

		require.NoError(t, file.Write(specs))

		assert.Equal(t, []string{other, checkSend}, groupCommands(t, file.Path, "PreToolUse"))
		state, err := file.Read(specs)
		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 2, OtherHomeCount: 1}, state)
	})
	t.Run("when a group mixes a user command with a kow command of this home, leaves it to the user", func(t *testing.T) {
		file := claudeFile(t)
		mixed := fmt.Sprintf(`{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/local/bin/audit"},{"type":"command","command":%q}]}`,
			newCommand().Render([]string{"check-send", "--runtime", "claude"}))
		writeFile(t, file.Path, `{"hooks":{"PreToolUse":[`+mixed+`]}}`)

		state, err := file.Read(specs)
		require.NoError(t, err)
		require.NoError(t, file.Write(specs))

		assert.Equal(t, &model.HookFileState{Path: file.Path}, state)
		content := readFile(t, file.Path)
		assert.JSONEq(t, mixed, gjson.Get(content, "hooks.PreToolUse.0").Raw)
		assert.Equal(t, checkSend, gjson.Get(content, "hooks.PreToolUse.1.hooks.0.command").String())
		removed, err := file.Remove()
		require.NoError(t, err)
		assert.Equal(t, 2, removed)
		assert.JSONEq(t, `{"hooks":{"PreToolUse":[`+mixed+`]}}`, readFile(t, file.Path))
	})
	t.Run("when Remove runs, removes only this home's groups and the events and the hooks object it emptied", func(t *testing.T) {
		file := claudeFile(t)
		writeFile(t, file.Path, `{"model":"opus","hooks":{"PreToolUse":[`+eventGroupJSON(t, "AskUserQuestion", "/usr/local/bin/ask-hook")+`]}}`)
		require.NoError(t, file.Write(specs))

		removed, err := file.Remove()

		require.NoError(t, err)
		assert.Equal(t, 2, removed)
		assert.JSONEq(t, `{"model":"opus","hooks":{"PreToolUse":[`+eventGroupJSON(t, "AskUserQuestion", "/usr/local/bin/ask-hook")+`]}}`, readFile(t, file.Path))

		onlyKow := claudeFile(t)
		writeFile(t, onlyKow.Path, `{"model":"opus"}`)
		require.NoError(t, onlyKow.Write(specs))
		removed, err = onlyKow.Remove()
		require.NoError(t, err)
		assert.Equal(t, 2, removed)
		assert.JSONEq(t, `{"model":"opus"}`, readFile(t, onlyKow.Path))
	})
	t.Run("when Remove finds no group of this home, writes nothing and returns 0", func(t *testing.T) {
		file := claudeFile(t)
		writeFile(t, file.Path, userSettings)

		removed, err := file.Remove()

		require.NoError(t, err)
		assert.Zero(t, removed)
		assert.Equal(t, userSettings, readFile(t, file.Path))
		assert.NoFileExists(t, file.Path+".bak-before-kow")
	})
	t.Run("when the file is not valid JSON, returns ErrBadJSON and leaves the file", func(t *testing.T) {
		file := claudeFile(t)
		writeFile(t, file.Path, `{"hooks": {`)

		_, readErr := file.Read(specs)
		writeErr := file.Write(specs)

		assert.ErrorIs(t, readErr, hookfile.ErrBadJSON)
		assert.ErrorIs(t, writeErr, hookfile.ErrBadJSON)
		assert.Equal(t, `{"hooks": {`, readFile(t, file.Path))
	})
	t.Run("when the file, its hooks or one of its events does not have the shape the CLI writes, returns ErrBadShape", func(t *testing.T) {
		for _, content := range []string{`[]`, `{"hooks":[]}`, `{"hooks":{"PreToolUse":{}}}`} {
			file := claudeFile(t)
			writeFile(t, file.Path, content)

			err := file.Write(specs)

			assert.ErrorIs(t, err, hookfile.ErrBadShape, content)
			assert.Equal(t, content, readFile(t, file.Path))
		}
	})
}

// TestEventFileCodexTrust covers:
// - when Codex recorded trust for some of this home's hooks, counts the others as untrusted
// - when Codex has no config.toml, counts every hook of this home as untrusted
// - when the CLI asks for no trust, counts none as untrusted
func TestEventFileCodexTrust(t *testing.T) {
	specs := model.KowalskiHooks(model.HookTargetCodex)
	codexFile := func(t *testing.T) *hookfile.EventFile {
		dir := t.TempDir()
		return &hookfile.EventFile{
			HookTarget: model.HookTargetCodex,
			Path:       filepath.Join(dir, "hooks.json"),
			Command:    newCommand(),
			TrustPath:  filepath.Join(dir, "config.toml"),
		}
	}

	t.Run("when Codex recorded trust for some of this home's hooks, counts the others as untrusted", func(t *testing.T) {
		file := codexFile(t)
		writeFile(t, file.Path, `{"hooks":{"SessionStart":[`+eventGroupJSON(t, "", "/usr/local/bin/other-tool hook")+`]}}`)
		require.NoError(t, file.Write(specs))
		writeFile(t, file.TrustPath, fmt.Sprintf(`model = "gpt"

[hooks.state."%[1]s:session_start:0:0"]
trusted_hash = "sha256:user"

[hooks.state."%[1]s:session_start:1:0"]
trusted_hash = "sha256:a"

[hooks.state."%[1]s:pre_tool_use:0:0"]
trusted_hash = "sha256:b"
`, file.Path))

		state, err := file.Read(specs)

		require.NoError(t, err)
		assert.Equal(t, &model.HookFileState{Path: file.Path, Current: true, Count: 3, Untrusted: 1}, state)
	})
	t.Run("when Codex has no config.toml, counts every hook of this home as untrusted", func(t *testing.T) {
		file := codexFile(t)
		require.NoError(t, file.Write(specs))

		state, err := file.Read(specs)

		require.NoError(t, err)
		assert.Equal(t, 3, state.Untrusted)
	})
	t.Run("when the CLI asks for no trust, counts none as untrusted", func(t *testing.T) {
		file := claudeFile(t)
		require.NoError(t, file.Write(model.KowalskiHooks(model.HookTargetClaude)))

		state, err := file.Read(model.KowalskiHooks(model.HookTargetClaude))

		require.NoError(t, err)
		assert.Zero(t, state.Untrusted)
	})
}
