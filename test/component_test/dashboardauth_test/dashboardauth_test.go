package dashboardauth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
)

// TestStoreToken covers:
// - when there is no token file, stores a 43-letter base64url token readable only by the user
// - when there is a token file, returns its token and keeps it
// - when the token file holds no token, stores a new one
func TestStoreToken(t *testing.T) {
	t.Run("when there is no token file, stores a 43-letter base64url token readable only by the user", func(t *testing.T) {
		store := dashboardauth.Store{Dir: filepath.Join(t.TempDir(), "home")}

		token, err := store.Token()

		require.NoError(t, err)
		assert.Regexp(t, `^[A-Za-z0-9_-]{43}$`, token)
		info, err := os.Stat(store.TokenPath())
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("when there is a token file, returns its token and keeps it", func(t *testing.T) {
		store := dashboardauth.Store{Dir: t.TempDir()}
		first, err := store.Token()
		require.NoError(t, err)

		second, err := store.Token()

		require.NoError(t, err)
		assert.Equal(t, first, second)
	})
	t.Run("when the token file holds no token, stores a new one", func(t *testing.T) {
		store := dashboardauth.Store{Dir: t.TempDir()}
		require.NoError(t, os.WriteFile(store.TokenPath(), []byte("\n"), 0o600))

		token, err := store.Token()

		require.NoError(t, err)
		assert.Len(t, token, 43)
	})
}

// TestStoreRotate covers:
// - when rotated, stores and returns a token different from the old one
func TestStoreRotate(t *testing.T) {
	t.Run("when rotated, stores and returns a token different from the old one", func(t *testing.T) {
		store := dashboardauth.Store{Dir: t.TempDir()}
		old, err := store.Token()
		require.NoError(t, err)

		rotated, err := store.Rotate()

		require.NoError(t, err)
		assert.NotEqual(t, old, rotated)
		stored, err := store.ReadToken()
		require.NoError(t, err)
		assert.Equal(t, rotated, stored)
	})
}

// TestStorePort covers:
// - when the dashboard never started, returns ErrNoPort
// - when a port was saved, returns it from a file readable only by the user
// - when the port file holds no port, returns ErrNoPort
func TestStorePort(t *testing.T) {
	t.Run("when the dashboard never started, returns ErrNoPort", func(t *testing.T) {
		_, err := dashboardauth.Store{Dir: t.TempDir()}.Port()

		assert.ErrorIs(t, err, dashboardauth.ErrNoPort)
	})
	t.Run("when a port was saved, returns it from a file readable only by the user", func(t *testing.T) {
		store := dashboardauth.Store{Dir: t.TempDir()}
		require.NoError(t, store.SavePort(51234))

		port, err := store.Port()

		require.NoError(t, err)
		assert.Equal(t, 51234, port)
		info, err := os.Stat(store.PortPath())
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("when the port file holds no port, returns ErrNoPort", func(t *testing.T) {
		store := dashboardauth.Store{Dir: t.TempDir()}
		require.NoError(t, os.WriteFile(store.PortPath(), []byte("abc"), 0o600))

		_, err := store.Port()

		assert.ErrorIs(t, err, dashboardauth.ErrNoPort)
	})
}

// TestSameToken covers:
// - when the tokens are equal, returns true
// - when the tokens differ or the first is empty, returns false
func TestSameToken(t *testing.T) {
	t.Run("when the tokens are equal, returns true", func(t *testing.T) {
		assert.True(t, dashboardauth.SameToken("abc", "abc"))
	})
	t.Run("when the tokens differ or the first is empty, returns false", func(t *testing.T) {
		assert.False(t, dashboardauth.SameToken("abc", "abd"))
		assert.False(t, dashboardauth.SameToken("", ""))
	})
}
