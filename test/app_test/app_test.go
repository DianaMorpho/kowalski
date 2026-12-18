package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const oldDirectionsSQL = "CREATE TABLE `directions` (`id` integer PRIMARY KEY AUTOINCREMENT,`name` text NOT NULL,`description` text NOT NULL,`notes_doc_url` text,`notes_covered_until` datetime,`task_list_id` text,`p0_section_id` text,`p1_section_id` text,`notes_section_id` text,`notes_task_id` text,`gmt_created` datetime,`gmt_modified` datetime)"

// TestHome covers:
// - when KOWALSKI_HOME is set, returns it
// - when KOWALSKI_HOME is not set, returns .kowalski under the user home
func TestHome(t *testing.T) {
	t.Run("when KOWALSKI_HOME is set, returns it", func(t *testing.T) {
		t.Setenv("KOWALSKI_HOME", "/data/kow")

		home, err := app.Home()

		require.NoError(t, err)
		assert.Equal(t, "/data/kow", home)
	})
	t.Run("when KOWALSKI_HOME is not set, returns .kowalski under the user home", func(t *testing.T) {
		t.Setenv("KOWALSKI_HOME", "")
		t.Setenv("HOME", "/users/test")

		home, err := app.Home()

		require.NoError(t, err)
		assert.Equal(t, "/users/test/.kowalski", home)
	})
}

func initHome(t *testing.T, home string) {
	t.Helper()
	_, _, err := app.Init(context.Background(), home, model.DefaultConfig())
	require.NoError(t, err)
}

// TestInit covers:
// - when the home directory does not exist, creates it and the database with the tables
// - when the home directory does not exist, creates the notes vault with its folders, INDEX.md and a git repository
// - when the config names a notes folder, creates the vault there
// - when run again, keeps the stored data
func TestInit(t *testing.T) {
	ctx := context.Background()

	t.Run("when the home directory does not exist, creates it and the database with the tables", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "nested", "home")

		path, _, err := app.Init(ctx, home, model.DefaultConfig())

		require.NoError(t, err)
		assert.Equal(t, filepath.Join(home, "kowalski.db"), path)
		assert.FileExists(t, path)
		a, err := app.Open(home, model.DefaultConfig())
		require.NoError(t, err)
		defer a.Close()
		_, err = a.DirectionFacade.List(ctx)
		assert.NoError(t, err)
		assert.NotNil(t, a.MessageFacade)
		assert.NotNil(t, a.GradeFacade)
		assert.NotNil(t, a.DecisionItemFacade)
		assert.NotNil(t, a.DecisionSummaryFacade)
		assert.NotNil(t, a.RoundFacade)
	})
	t.Run("when the home directory does not exist, creates the notes vault with its folders, INDEX.md and a git repository", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")

		_, notesDir, err := app.Init(ctx, home, model.DefaultConfig())

		require.NoError(t, err)
		assert.Equal(t, filepath.Join(home, "notes"), notesDir)
		for _, dir := range []string{"directions", "knowledge", "archive", ".git"} {
			assert.DirExists(t, filepath.Join(notesDir, dir))
		}
		assert.FileExists(t, filepath.Join(notesDir, "INDEX.md"))
	})
	t.Run("when the config names a notes folder, creates the vault there", func(t *testing.T) {
		home, vault := filepath.Join(t.TempDir(), "home"), filepath.Join(t.TempDir(), "vault")

		_, notesDir, err := app.Init(ctx, home, &model.Config{NotesDir: vault})

		require.NoError(t, err)
		assert.Equal(t, vault, notesDir)
		assert.FileExists(t, filepath.Join(vault, "INDEX.md"))
		assert.NoDirExists(t, filepath.Join(home, "notes"))
	})
	t.Run("when run again, keeps the stored data", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		initHome(t, home)
		a, err := app.Open(home, model.DefaultConfig())
		require.NoError(t, err)
		_, err = a.DirectionFacade.Add(ctx, "billing", "")
		require.NoError(t, err)
		require.NoError(t, a.Close())

		initHome(t, home)

		a, err = app.Open(home, model.DefaultConfig())
		require.NoError(t, err)
		defer a.Close()
		_, err = a.DirectionFacade.Get(ctx, "billing")
		assert.NoError(t, err)
	})
}

// TestOpen covers:
// - when the database file is missing, returns an error that says to run kow init first
// - when the database file exists, returns an app with working services
// - when the database was made by an older kow, upgrades it before use
func TestOpen(t *testing.T) {
	t.Run("when the database file is missing, returns an error that says to run kow init first", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")

		_, err := app.Open(home, model.DefaultConfig())

		require.Error(t, err)
		assert.Contains(t, err.Error(), "run kow init first")
		assert.NoDirExists(t, home)
	})
	t.Run("when the database file exists, returns an app with working services", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		initHome(t, home)

		a, err := app.Open(home, model.DefaultConfig())

		require.NoError(t, err)
		defer a.Close()
		_, err = a.DirectionFacade.Add(context.Background(), "billing", "")
		assert.NoError(t, err)
	})
	t.Run("when the database was made by an older kow, upgrades it before use", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home")
		require.NoError(t, os.MkdirAll(home, 0o700))
		db, err := dal.Open(filepath.Join(home, "kowalski.db"))
		require.NoError(t, err)
		require.NoError(t, db.Exec(oldDirectionsSQL).Error)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())

		a, err := app.Open(home, model.DefaultConfig())

		require.NoError(t, err)
		defer a.Close()
		_, err = a.DirectionFacade.Add(context.Background(), "billing", "")
		assert.NoError(t, err)
	})
}

// TestNewInboxFacade covers:
// - when botmux reports a reply in a session, adds it to the inbox under the home without opening the database
func TestNewInboxFacade(t *testing.T) {
	t.Run("when botmux reports a reply in a session, adds it to the inbox under the home without opening the database", func(t *testing.T) {
		home := t.TempDir()
		input := `{"event":"thread.reply","emittedAt":"2026-11-30T22:19:00.930Z","messageId":"om_r1","sessionId":"a1","senderOpenId":"ou_user","content":"hi"}`

		err := app.NewInboxFacade(home).RecordReceived(context.Background(), []byte(input))

		require.NoError(t, err)
		assert.FileExists(t, filepath.Join(home, "inbox", "a1.jsonl"))
		assert.NoFileExists(t, filepath.Join(home, "kowalski.db"))
	})
}
