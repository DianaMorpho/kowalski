package hookfile

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
)

// TestKowCommandRender covers:
// - when the paths have no special characters, runs kow through env with KOWALSKI_HOME and the args
// - when the paths have spaces, quotes them
func TestKowCommandRender(t *testing.T) {
	t.Run("when the paths have no special characters, runs kow through env with KOWALSKI_HOME and the args", func(t *testing.T) {
		command := newCommand().Render([]string{"check-send", "--runtime", "claude"})

		assert.Equal(t, "/usr/bin/env KOWALSKI_HOME=/data/kow /opt/bin/kow check-send --runtime claude", command)
	})
	t.Run("when the paths have spaces, quotes them", func(t *testing.T) {
		c := hookfile.KowCommand{KowPath: "/opt/kow bin/kow", Home: "/data/kow home"}

		command := c.Render([]string{"wake"})

		assert.Equal(t, "/usr/bin/env KOWALSKI_HOME='/data/kow home' '/opt/kow bin/kow' wake", command)
	})
}

// TestKowCommandOwner covers:
// - when a command runs kow through env with this home, counts it as this home's
// - when a command sets KOWALSKI_HOME before kow, counts it as this home's
// - when a command quotes the home and the kow path, counts it as this home's
// - when a command runs kow with another home, counts it as another home's
// - when a command runs kow without KOWALSKI_HOME and this home is the default home, counts it as this home's
// - when a command runs kow without KOWALSKI_HOME and this home is not the default home, counts it as another home's
// - when a command runs another program, counts it as nobody's
func TestKowCommandOwner(t *testing.T) {
	// countOwners puts the command in a botmux hooks.json and reads how many hooks belong to which home.
	countOwners := func(t *testing.T, c hookfile.KowCommand, command string) (int, int) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "hooks.json")
		data, err := json.Marshal([]map[string]any{{"event": "outbound.reply", "command": command, "timeoutMs": 3000}})
		require.NoError(t, err)
		writeFile(t, path, string(data))

		state, err := (&hookfile.BotmuxFile{Path: path, Command: c}).Read(nil)

		require.NoError(t, err)
		return state.Count, state.OtherHomeCount
	}

	t.Run("when a command runs kow through env with this home, counts it as this home's", func(t *testing.T) {
		this, other := countOwners(t, newCommand(), "/usr/bin/env KOWALSKI_HOME=/data/kow /any/path/kow wake")

		assert.Equal(t, []int{1, 0}, []int{this, other})
	})
	t.Run("when a command sets KOWALSKI_HOME before kow, counts it as this home's", func(t *testing.T) {
		this, other := countOwners(t, newCommand(), "KOWALSKI_HOME=/data/kow/ kow wake")

		assert.Equal(t, []int{1, 0}, []int{this, other})
	})
	t.Run("when a command quotes the home and the kow path, counts it as this home's", func(t *testing.T) {
		c := hookfile.KowCommand{KowPath: "/opt/kow bin/kow", Home: "/data/kow home", DefaultHome: testDefaultHome}

		this, other := countOwners(t, c, `env "KOWALSKI_HOME=/data/kow home" '/opt/kow bin/kow' wake`)

		assert.Equal(t, []int{1, 0}, []int{this, other})
	})
	t.Run("when a command runs kow with another home, counts it as another home's", func(t *testing.T) {
		this, other := countOwners(t, newCommand(), otherHomeCommand().Render([]string{"wake"}))

		assert.Equal(t, []int{0, 1}, []int{this, other})
	})
	t.Run("when a command runs kow without KOWALSKI_HOME and this home is the default home, counts it as this home's", func(t *testing.T) {
		c := hookfile.KowCommand{KowPath: testKowPath, Home: testDefaultHome, DefaultHome: testDefaultHome}

		this, other := countOwners(t, c, "'/somewhere/bin/kow' check-send")

		assert.Equal(t, []int{1, 0}, []int{this, other})
	})
	t.Run("when a command runs kow without KOWALSKI_HOME and this home is not the default home, counts it as another home's", func(t *testing.T) {
		this, other := countOwners(t, newCommand(), "'/somewhere/bin/kow' check-send")

		assert.Equal(t, []int{0, 1}, []int{this, other})
	})
	t.Run("when a command runs another program, counts it as nobody's", func(t *testing.T) {
		this, other := countOwners(t, newCommand(), "/usr/bin/env KOWALSKI_HOME=/data/kow /usr/local/bin/other-tool hook")

		assert.Equal(t, []int{0, 0}, []int{this, other})
	})
}
