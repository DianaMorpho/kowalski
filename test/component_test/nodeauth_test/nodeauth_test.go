package nodeauth

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/nodeauth"
)

// TestStore covers:
// - when there is no token file, makes a token readable only by the user and returns the same one after
// - when rotated, stores a new token
// - when a token file holds too short a token, reads no token, and Token makes a new one
// - when compared, a token equals only itself, and an empty one never
func TestStore(t *testing.T) {
	t.Run("when there is no token file, makes a token readable only by the user and returns the same one after", func(t *testing.T) {
		store := nodeauth.Store{Dir: filepath.Join(t.TempDir(), "home")}
		_, err := store.ReadToken()
		require.ErrorIs(t, err, fs.ErrNotExist)

		token, err := store.Token()
		require.NoError(t, err)
		again, err := store.Token()
		require.NoError(t, err)

		assert.GreaterOrEqual(t, len(token), 32)
		assert.Equal(t, token, again)
		info, err := os.Stat(store.TokenPath())
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		assert.Equal(t, "node.token", filepath.Base(store.TokenPath()))
	})
	t.Run("when rotated, stores a new token", func(t *testing.T) {
		store := nodeauth.Store{Dir: t.TempDir()}
		first, err := store.Token()
		require.NoError(t, err)

		rotated, err := store.Rotate()
		require.NoError(t, err)

		assert.NotEqual(t, first, rotated)
		stored, err := store.ReadToken()
		require.NoError(t, err)
		assert.Equal(t, rotated, stored)
	})
	t.Run("when a token file holds too short a token, reads no token, and Token makes a new one", func(t *testing.T) {
		store := nodeauth.Store{Dir: t.TempDir()}
		require.NoError(t, os.WriteFile(store.TokenPath(), []byte("short\n"), 0o600))

		_, err := store.ReadToken()
		require.ErrorIs(t, err, nodeauth.ErrNoToken)
		token, err := store.Token()

		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(token), 32)
	})
	t.Run("when compared, a token equals only itself, and an empty one never", func(t *testing.T) {
		assert.True(t, nodeauth.SameToken("abc", "abc"))
		assert.False(t, nodeauth.SameToken("abc", "abd"))
		assert.False(t, nodeauth.SameToken("", ""))
	})
}
