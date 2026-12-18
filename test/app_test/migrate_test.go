package app

import (
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// newOldHome makes a Kowalski home with a direction, a config.json that still has the profile keys of an older kow,
// and an inbox file.
func newOldHome(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := filepath.Join(t.TempDir(), "old")
	initHome(t, home)
	a, err := app.Open(home, model.DefaultConfig())
	require.NoError(t, err)
	_, err = a.DirectionFacade.Add(context.Background(), "billing", "money")
	require.NoError(t, err)
	require.NoError(t, a.Close())
	config := `{"user_open_id":"ou_user","bot_lark_profile":"bot","user_lark_profile":"me","llm_cli":"codex","notes_interval":"2h0m0s"}`
	require.NoError(t, os.WriteFile(filepath.Join(home, "config.json"), []byte(config), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "inbox"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, "inbox", "s1.jsonl"), []byte(`{"messageId":"om_1","text":"hi"}`+"\n"), 0o600))
	return home
}

func homeHashes(t *testing.T, home string) map[string][32]byte {
	t.Helper()
	hashes := map[string][32]byte{}
	for _, name := range []string{"kowalski.db", "config.json", filepath.Join("inbox", "s1.jsonl")} {
		data, err := os.ReadFile(filepath.Join(home, name))
		require.NoError(t, err)
		hashes[name] = sha256.Sum256(data)
	}
	return hashes
}

// TestNewMigrateFacade covers:
// - when migrating into a new home, copies the directions, the inbox and the config without retired keys, names the notes vault, creates it, and leaves the old home as it was
// - when kow run of the new home is running, refuses to migrate
func TestNewMigrateFacade(t *testing.T) {
	ctx := context.Background()
	t.Run("when migrating into a new home, copies the directions, the inbox and the config without retired keys, names the notes vault, creates it, and leaves the old home as it was", func(t *testing.T) {
		from := newOldHome(t)
		before := homeHashes(t, from)
		home := filepath.Join(t.TempDir(), "new")
		f, err := app.NewMigrateFacade(home, from)
		require.NoError(t, err)

		view, err := f.Migrate(ctx, &facade.MigrateInput{DashboardPort: 9000})

		require.NoError(t, err)
		assert.Equal(t, before, homeHashes(t, from))
		assert.Equal(t, int64(1), view.Counts.Directions)
		a, err := app.Open(home, model.DefaultConfig())
		require.NoError(t, err)
		defer a.Close()
		directions, err := a.DirectionFacade.List(ctx)
		require.NoError(t, err)
		require.Len(t, directions, 1)
		assert.Equal(t, "billing", directions[0].Name)
		config, err := os.ReadFile(filepath.Join(home, "config.json"))
		require.NoError(t, err)
		assert.False(t, gjson.GetBytes(config, "bot_lark_profile").Exists())
		assert.Equal(t, "ou_user", gjson.GetBytes(config, "user_open_id").String())
		assert.Equal(t, "codex", gjson.GetBytes(config, "llm_cli").String())
		assert.Equal(t, filepath.Join(view.Home, "notes"), gjson.GetBytes(config, "notes_dir").String())
		assert.Equal(t, int64(9000), gjson.GetBytes(config, "dashboard_port").Int())
		assert.FileExists(t, filepath.Join(home, "inbox", "s1.jsonl"))
		assert.DirExists(t, filepath.Join(home, "notes", ".git"))
		assert.NoFileExists(t, filepath.Join(home, "kowalski.db.migrating"))
	})
	t.Run("when kow run of the new home is running, refuses to migrate", func(t *testing.T) {
		from := newOldHome(t)
		home, err := os.MkdirTemp("", "km")
		require.NoError(t, err)
		t.Cleanup(func() { os.RemoveAll(home) })
		listener, err := wakesignal.Listen(app.WakeSocketPath(home))
		require.NoError(t, err)
		defer listener.Close()
		f, err := app.NewMigrateFacade(home, from)
		require.NoError(t, err)

		_, err = f.Migrate(ctx, &facade.MigrateInput{Force: true})

		assert.ErrorIs(t, err, model.ErrKowRunRunning)
	})
}
