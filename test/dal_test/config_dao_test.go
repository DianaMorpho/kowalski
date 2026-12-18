package dal

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
)

// TestConfigDao covers:
// - when the file does not exist, Read returns nil without an error
// - when a config is written, Read returns it
// - when a config is written, the file is readable only by the user and ends with a newline
// - when the directory does not exist, Write creates it
// - when the file has a field kow does not know, Read returns an error
// - when the file has the profile keys an older kow wrote, Read skips them
// - when the file is not JSON, Read returns an error
func TestConfigDao(t *testing.T) {
	config := &dal.Config{
		UserOpenID:         "ou_user",
		UrgentBotAppID:     "cli_bot",
		UrgentBotmuxNotify: new(true),
		LLMCLI:             "claude",
		NotesInterval:      "30m0s",
		NotesDir:           "/vault",
		ObsidianVault:      "work",
		DashboardPort:      8421,
	}

	t.Run("when the file does not exist, Read returns nil without an error", func(t *testing.T) {
		data, err := (&dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}).Read()

		require.NoError(t, err)
		assert.Nil(t, data)
	})
	t.Run("when a config is written, Read returns it", func(t *testing.T) {
		dao := &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}

		require.NoError(t, dao.Write(config))
		data, err := dao.Read()

		require.NoError(t, err)
		assert.Equal(t, config, data)
	})
	t.Run("when a config is written, the file is readable only by the user and ends with a newline", func(t *testing.T) {
		dao := &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}

		require.NoError(t, dao.Write(config))

		info, err := os.Stat(dao.Path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		data, err := os.ReadFile(dao.Path)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"user_open_id": "ou_user"`)
		assert.Equal(t, byte('\n'), data[len(data)-1])
	})
	t.Run("when the directory does not exist, Write creates it", func(t *testing.T) {
		dao := &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "nested", "home", "config.json")}

		require.NoError(t, dao.Write(&dal.Config{UserOpenID: "ou_user"}))

		assert.FileExists(t, dao.Path)
	})
	t.Run("when the file has a field kow does not know, Read returns an error", func(t *testing.T) {
		dao := &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}
		require.NoError(t, os.WriteFile(dao.Path, []byte(`{"user_open_id":"ou_user","notes_intervl":"1h"}`), 0o600))

		_, err := dao.Read()

		assert.ErrorContains(t, err, "notes_intervl")
	})
	t.Run("when the file has the profile keys an older kow wrote, Read skips them", func(t *testing.T) {
		dao := &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}
		require.NoError(t, os.WriteFile(dao.Path, []byte(`{"user_open_id":"ou_user","bot_lark_profile":"bot","user_lark_profile":"me"}`), 0o600))

		data, err := dao.Read()

		require.NoError(t, err)
		assert.Equal(t, &dal.Config{UserOpenID: "ou_user"}, data)
	})
	t.Run("when the file is not JSON, Read returns an error", func(t *testing.T) {
		dao := &dal.ConfigDao{Path: filepath.Join(t.TempDir(), "config.json")}
		require.NoError(t, os.WriteFile(dao.Path, []byte(`user_open_id = "ou_user"`), 0o600))

		_, err := dao.Read()

		assert.Error(t, err)
	})
}

// TestDatabaseFile covers:
// - when the database does not exist, Exists returns false and Create makes it with the tables
// - when Create runs on an existing database, keeps its data
func TestDatabaseFile(t *testing.T) {
	t.Run("when the database does not exist, Exists returns false and Create makes it with the tables", func(t *testing.T) {
		file := &dal.DatabaseFile{Path: filepath.Join(t.TempDir(), "home", "kowalski.db")}
		require.False(t, file.Exists())

		require.NoError(t, file.Create())

		assert.True(t, file.Exists())
		db, err := dal.Open(file.Path)
		require.NoError(t, err)
		defer closeTestDB(t, db)
		for _, table := range []string{"messages", "directions", "decision_items", "classify_cursors"} {
			assert.True(t, db.Migrator().HasTable(table), table)
		}
	})
	t.Run("when Create runs on an existing database, keeps its data", func(t *testing.T) {
		file := &dal.DatabaseFile{Path: filepath.Join(t.TempDir(), "kowalski.db")}
		require.NoError(t, file.Create())
		db, err := dal.Open(file.Path)
		require.NoError(t, err)
		require.NoError(t, db.Create(&dal.Direction{Name: "ops", Description: "on call"}).Error)
		closeTestDB(t, db)

		require.NoError(t, file.Create())

		db, err = dal.Open(file.Path)
		require.NoError(t, err)
		defer closeTestDB(t, db)
		var count int64
		require.NoError(t, db.Model(&dal.Direction{}).Count(&count).Error)
		assert.Equal(t, int64(1), count)
	})
}

// TestHomeDirPurge covers:
// - when the home does not exist, returns nil
// - when the directory has none of the markers, returns ErrNotKowalskiHome and deletes nothing
// - when the directory has kowalski.db, deletes it with everything in it
// - when the directory has only config.json, deletes it
func TestHomeDirPurge(t *testing.T) {
	markers := []string{"kowalski.db", "config.json"}

	t.Run("when the home does not exist, returns nil", func(t *testing.T) {
		assert.NoError(t, (&dal.HomeDir{Path: filepath.Join(t.TempDir(), "missing"), Markers: markers}).Purge())
	})
	t.Run("when the directory has none of the markers, returns ErrNotKowalskiHome and deletes nothing", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o600))

		err := (&dal.HomeDir{Path: dir, Markers: markers}).Purge()

		assert.ErrorIs(t, err, dal.ErrNotKowalskiHome)
		assert.FileExists(t, filepath.Join(dir, "notes.txt"))
	})
	t.Run("when the directory has kowalski.db, deletes it with everything in it", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "home")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "inbox"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "kowalski.db"), nil, 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "inbox", "a1.jsonl"), []byte("{}"), 0o600))

		require.NoError(t, (&dal.HomeDir{Path: dir, Markers: markers}).Purge())

		assert.NoDirExists(t, dir)
	})
	t.Run("when the directory has only config.json, deletes it", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "home")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o600))

		require.NoError(t, (&dal.HomeDir{Path: dir, Markers: markers}).Purge())

		assert.NoDirExists(t, dir)
	})
}

func closeTestDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
}
