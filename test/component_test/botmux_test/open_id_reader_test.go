package botmux

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
)

func writeDataFiles(t *testing.T, fileMap map[string]string) *botmux.OpenIDReader {
	t.Helper()
	dir := t.TempDir()
	for name, content := range fileMap {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	return &botmux.OpenIDReader{DataDir: dir}
}

// TestOpenIDReaderRead covers:
// - when bots-info and bot-openids files exist, returns the open id of every bot once
// - when identities record bots as senders, adds them to the bots but not the unknown ones
// - when other bot apps give the user other open ids, returns them all with the given one
// - when some apps list the user by email and others by union id, links them through the user's email in identities
// - when the given open id comes from an app that lists the user by email, still reaches the apps that use union ids
// - when the caches list another allowed user, leaves that user's open ids out
// - when another user is recorded in identities without an email, leaves that user out
// - when a cache or a bot entry has an empty open id, leaves it out and does not link users through it
// - when no cache knows the given open id, returns only the given one
// - when botmux has no data files, returns only the given open id and no bots
// - when a file is not valid JSON, returns an error naming the file
func TestOpenIDReaderRead(t *testing.T) {
	t.Run("when bots-info and bot-openids files exist, returns the open id of every bot once", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"bots-info.json":           `[{"larkAppId":"cli_a","botOpenId":"ou_a_self","botName":"A"},{"larkAppId":"cli_b","botOpenId":"ou_b_self","botName":"B"}]`,
			"bot-openids-cli_a.json":   `{"B":"ou_b_in_a","A":"ou_a_self"}`,
			"bot-openids-cli_b.json":   `{"A":"ou_a_in_b"}`,
			"allowed-users-cache.json": `not a cache file name`,
		})

		openIDs, err := reader.Read("ou_user_in_a")

		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"ou_a_self", "ou_b_self", "ou_b_in_a", "ou_a_in_b"}, openIDs.BotOpenIDs)
	})
	t.Run("when identities record bots as senders, adds them to the bots but not the unknown ones", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"bots-info.json":           `[{"botOpenId":"ou_a_self"}]`,
			"identities-cli_a.json":    `[{"openId":"ou_bot_seen","type":"bot","source":"sender"},{"openId":"ou_colleague","type":"unknown","name":"Someone","source":"mention"}]`,
			"observed-bots-cli_a.json": `{"ou_colleague":{"name":"Someone"}}`,
		})

		openIDs, err := reader.Read("ou_user")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_a_self", "ou_bot_seen"}, openIDs.BotOpenIDs)
	})
	t.Run("when other bot apps give the user other open ids, returns them all with the given one", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_a.json": `{"map":{"on_user":"ou_user_in_a"},"updatedAt":1}`,
			"allowed-users-cache-cli_b.json": `{"map":{"on_user":"ou_user_in_b"},"updatedAt":1}`,
			"allowed-users-cache-cli_c.json": `{"map":{"on_user":"ou_user_in_c"},"updatedAt":1}`,
		})

		openIDs, err := reader.Read("ou_user_in_b")

		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"ou_user_in_a", "ou_user_in_b", "ou_user_in_c"}, openIDs.UserOpenIDs)
	})
	t.Run("when some apps list the user by email and others by union id, links them through the user's email in identities", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_a.json": `{"map":{"on_user":"ou_user_in_a"}}`,
			"allowed-users-cache-cli_b.json": `{"map":{"on_user":"ou_user_in_b"}}`,
			"allowed-users-cache-cli_c.json": `{"map":{"user@example.com":"ou_user_in_c"}}`,
			"identities-cli_b.json":          `[{"openId":"ou_user_in_b","type":"user","email":"user@example.com","source":"contact_api"}]`,
			"identities-cli_d.json":          `[{"openId":"ou_user_in_d","type":"user","email":"user@example.com","source":"contact_api"}]`,
		})

		openIDs, err := reader.Read("ou_user_in_a")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_user_in_a", "ou_user_in_b", "ou_user_in_c", "ou_user_in_d"}, openIDs.UserOpenIDs)
	})
	t.Run("when the given open id comes from an app that lists the user by email, still reaches the apps that use union ids", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_a.json": `{"map":{"on_user":"ou_user_in_a"}}`,
			"allowed-users-cache-cli_c.json": `{"map":{"user@example.com":"ou_user_in_c"}}`,
			"identities-cli_a.json":          `[{"openId":"ou_user_in_a","type":"user","email":"user@example.com"}]`,
		})

		openIDs, err := reader.Read("ou_user_in_c")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_user_in_a", "ou_user_in_c"}, openIDs.UserOpenIDs)
	})
	t.Run("when another user is recorded in identities without an email, leaves that user out", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_a.json": `{"map":{"on_user":"ou_user_in_a"}}`,
			"identities-cli_a.json":          `[{"openId":"ou_user_in_a","type":"user","email":"user@example.com"},{"openId":"ou_colleague","type":"user","source":"sender"}]`,
		})

		openIDs, err := reader.Read("ou_user_in_a")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_user_in_a"}, openIDs.UserOpenIDs)
	})
	t.Run("when a cache or a bot entry has an empty open id, leaves it out and does not link users through it", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"bots-info.json":                 `[{"botOpenId":""},{"botOpenId":"ou_bot"}]`,
			"allowed-users-cache-cli_a.json": `{"map":{"on_user":"ou_user_in_a"}}`,
			"allowed-users-cache-cli_b.json": `{"map":{"on_user":"","on_colleague":""}}`,
			"allowed-users-cache-cli_c.json": `{"map":{"on_colleague":"ou_colleague_in_c"}}`,
		})

		openIDs, err := reader.Read("ou_user_in_a")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_user_in_a"}, openIDs.UserOpenIDs)
		assert.Equal(t, []string{"ou_bot"}, openIDs.BotOpenIDs)
	})
	t.Run("when the caches list another allowed user, leaves that user's open ids out", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_a.json": `{"map":{"on_user":"ou_user_in_a","on_colleague":"ou_colleague_in_a"}}`,
			"allowed-users-cache-cli_b.json": `{"map":{"on_user":"ou_user_in_b","on_colleague":"ou_colleague_in_b"}}`,
		})

		openIDs, err := reader.Read("ou_user_in_a")

		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"ou_user_in_a", "ou_user_in_b"}, openIDs.UserOpenIDs)
	})
	t.Run("when no cache knows the given open id, returns only the given one", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{
			"allowed-users-cache-cli_a.json": `{"map":{"user@example.com":"ou_user_in_a"}}`,
		})

		openIDs, err := reader.Read("ou_unknown")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_unknown"}, openIDs.UserOpenIDs)
	})
	t.Run("when botmux has no data files, returns only the given open id and no bots", func(t *testing.T) {
		reader := &botmux.OpenIDReader{DataDir: filepath.Join(t.TempDir(), "missing")}

		openIDs, err := reader.Read("ou_user")

		require.NoError(t, err)
		assert.Equal(t, []string{"ou_user"}, openIDs.UserOpenIDs)
		assert.Empty(t, openIDs.BotOpenIDs)
	})
	t.Run("when a file is not valid JSON, returns an error naming the file", func(t *testing.T) {
		reader := writeDataFiles(t, map[string]string{"bot-openids-cli_a.json": `{`})

		_, err := reader.Read("ou_user")

		assert.ErrorContains(t, err, "bot-openids-cli_a.json")
	})
}
