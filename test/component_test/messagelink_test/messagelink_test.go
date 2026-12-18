package messagelink

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/messagelink"
)

// writeScript writes an executable shell script and returns its path.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "links")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700))
	return path
}

// TestCommandResolveLinks covers:
// - when no command is configured or no message is asked about, returns no link and runs nothing
// - when the command prints {"links": ...}, returns the links after it read the message ids as JSON on stdin
// - when the command prints the plain map of links, returns it, and blank output finds no link
// - when the line has arguments, passes them to the program as they are, without a shell
// - when the command fails, returns an error with what it printed on stderr
// - when the command runs past the timeout, stops it and returns an error
// - when the command prints no JSON or the program is not found, returns an error
func TestCommandResolveLinks(t *testing.T) {
	ctx := context.Background()

	t.Run("when no command is configured or no message is asked about, returns no link and runs nothing", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "ran")
		script := writeScript(t, "touch '"+marker+"'\necho '{}'\n")

		unset, err := messagelink.NewCommand("  ").ResolveLinks(ctx, []string{"om_a"})
		require.NoError(t, err)
		none, err := messagelink.NewCommand(script).ResolveLinks(ctx, nil)
		require.NoError(t, err)

		assert.Empty(t, unset)
		assert.Empty(t, none)
		assert.NoFileExists(t, marker)
	})
	t.Run(`when the command prints {"links": ...}, returns the links after it read the message ids as JSON on stdin`, func(t *testing.T) {
		stdin := filepath.Join(t.TempDir(), "stdin.json")
		script := writeScript(t, "cat > '"+stdin+"'\nprintf '%s' '{\"links\":{\"om_a\":\"https://chat.example.com/m/om_a\"}}'\n")

		links, err := messagelink.NewCommand(script).ResolveLinks(ctx, []string{"om_a", "om_b"})

		require.NoError(t, err)
		assert.Equal(t, map[string]string{"om_a": "https://chat.example.com/m/om_a"}, links)
		data, err := os.ReadFile(stdin)
		require.NoError(t, err)
		assert.JSONEq(t, `{"message_ids":["om_a","om_b"]}`, string(data))
	})
	t.Run("when the command prints the plain map of links, returns it, and blank output finds no link", func(t *testing.T) {
		plain := writeScript(t, "cat > /dev/null\necho '{\"om_a\":\"https://chat.example.com/m/om_a\",\"links\":\"https://chat.example.com/m/links\"}'\n")
		blank := writeScript(t, "cat > /dev/null\necho\n")

		links, err := messagelink.NewCommand(plain).ResolveLinks(ctx, []string{"om_a", "links"})
		require.NoError(t, err)
		nothing, err := messagelink.NewCommand(blank).ResolveLinks(ctx, []string{"om_a"})
		require.NoError(t, err)

		assert.Equal(t, map[string]string{"om_a": "https://chat.example.com/m/om_a", "links": "https://chat.example.com/m/links"}, links)
		assert.Empty(t, nothing)
	})
	t.Run("when the line has arguments, passes them to the program as they are, without a shell", func(t *testing.T) {
		dir := t.TempDir()
		args := filepath.Join(dir, "args")
		script := writeScript(t, "cat > /dev/null\nfor arg in \"$@\"; do echo \"$arg\" >> '"+args+"'; done\necho '{}'\n")

		_, err := messagelink.NewCommand(script+"  --as user  ;touch${IFS}"+filepath.Join(dir, "pwned")+"  $(id)").ResolveLinks(ctx, []string{"om_a"})

		require.NoError(t, err)
		data, err := os.ReadFile(args)
		require.NoError(t, err)
		assert.Equal(t, "--as\nuser\n;touch${IFS}"+filepath.Join(dir, "pwned")+"\n$(id)\n", string(data))
		assert.NoFileExists(t, filepath.Join(dir, "pwned"))
	})
	t.Run("when the command fails, returns an error with what it printed on stderr", func(t *testing.T) {
		script := writeScript(t, "cat > /dev/null\necho 'not logged in' >&2\nexit 3\n")

		_, err := messagelink.NewCommand(script).ResolveLinks(ctx, []string{"om_a"})

		assert.ErrorContains(t, err, "exit status 3")
		assert.ErrorContains(t, err, "not logged in")
	})
	t.Run("when the command runs past the timeout, stops it and returns an error", func(t *testing.T) {
		command := messagelink.NewCommand(writeScript(t, "sleep 10\n"))
		command.Timeout = 200 * time.Millisecond
		started := time.Now()

		_, err := command.ResolveLinks(ctx, []string{"om_a"})

		assert.ErrorContains(t, err, "did not finish within 200ms")
		assert.Less(t, time.Since(started), 5*time.Second)
	})
	t.Run("when the command prints no JSON or the program is not found, returns an error", func(t *testing.T) {
		text := writeScript(t, "cat > /dev/null\necho 'om_a https://chat.example.com/m/om_a'\n")

		_, textErr := messagelink.NewCommand(text).ResolveLinks(ctx, []string{"om_a"})
		_, missingErr := messagelink.NewCommand(filepath.Join(t.TempDir(), "missing")).ResolveLinks(ctx, []string{"om_a"})

		assert.ErrorContains(t, textErr, "printed no links")
		assert.Error(t, missingErr)
	})
}
