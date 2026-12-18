package dal

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
)

func fileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return sha256.Sum256(data)
}

func databasePath(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var rows []struct{ File string }
	require.NoError(t, db.Raw("PRAGMA database_list").Scan(&rows).Error)
	return rows[0].File
}

// TestDatabaseFileCopyTo covers:
// - when the database is the last one that kept tasks and notes outside the machine, writes a copy with up-to-date tables and every row, and leaves the database file as it was
// - when another connection keeps writing to the database, copies what was there and does not stop the writes
// - when the copy's directory does not exist, creates it
// - when a database already exists at the path, returns an error
func TestDatabaseFileCopyTo(t *testing.T) {
	t.Run("when the database is the last one that kept tasks and notes outside the machine, writes a copy with up-to-date tables and every row, and leaves the database file as it was", func(t *testing.T) {
		legacy := openLegacyDB(t)
		path := databasePath(t, legacy)
		closeTestDB(t, legacy)
		before := fileHash(t, path)
		copyPath := filepath.Join(t.TempDir(), "copy.db")

		require.NoError(t, (&dal.DatabaseFile{Path: path}).CopyTo(copyPath))

		assert.Equal(t, before, fileHash(t, path))
		copied, err := dal.Open(copyPath)
		require.NoError(t, err)
		defer closeTestDB(t, copied)
		assert.Contains(t, columnNames(t, copied, "messages"), "external_message_id")
		assert.Equal(t, int64(1), countRows(t, copied, "messages"))
		assert.True(t, copied.Migrator().HasTable("note_comments"))
	})
	t.Run("when another connection keeps writing to the database, copies what was there and does not stop the writes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "kowalski.db")
		require.NoError(t, (&dal.DatabaseFile{Path: path}).Create())
		writer, err := dal.Open(path)
		require.NoError(t, err)
		defer closeTestDB(t, writer)
		require.NoError(t, writer.Exec("INSERT INTO directions (name, description) VALUES ('a', '')").Error)
		copyPath := filepath.Join(t.TempDir(), "copy.db")

		require.NoError(t, (&dal.DatabaseFile{Path: path}).CopyTo(copyPath))
		require.NoError(t, writer.Exec("INSERT INTO directions (name, description) VALUES ('b', '')").Error)

		copied, err := dal.Open(copyPath)
		require.NoError(t, err)
		defer closeTestDB(t, copied)
		assert.Equal(t, int64(1), countRows(t, copied, "directions"))
		assert.Equal(t, int64(2), countRows(t, writer, "directions"))
	})
	t.Run("when the copy's directory does not exist, creates it", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "kowalski.db")
		require.NoError(t, (&dal.DatabaseFile{Path: path}).Create())
		copyPath := filepath.Join(t.TempDir(), "new", "home", "kowalski.db")

		require.NoError(t, (&dal.DatabaseFile{Path: path}).CopyTo(copyPath))

		assert.FileExists(t, copyPath)
	})
	t.Run("when a database already exists at the path, returns an error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "kowalski.db")
		require.NoError(t, (&dal.DatabaseFile{Path: path}).Create())
		copyPath := filepath.Join(t.TempDir(), "copy.db")
		require.NoError(t, (&dal.DatabaseFile{Path: copyPath}).Create())

		assert.Error(t, (&dal.DatabaseFile{Path: path}).CopyTo(copyPath))
	})
}

// TestDatabaseFileReplace covers:
// - when the database and its WAL files exist, removes them and moves the other database in its place
// - when the database does not exist, moves the other database in its place
func TestDatabaseFileReplace(t *testing.T) {
	t.Run("when the database and its WAL files exist, removes them and moves the other database in its place", func(t *testing.T) {
		dir := t.TempDir()
		database := &dal.DatabaseFile{Path: filepath.Join(dir, "kowalski.db")}
		for _, path := range []string{database.Path, database.Path + "-wal", database.Path + "-shm"} {
			require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
		}
		staging := filepath.Join(dir, "kowalski.db.migrating")
		require.NoError(t, os.WriteFile(staging, []byte("new"), 0o600))

		require.NoError(t, database.Replace(staging))

		data, err := os.ReadFile(database.Path)
		require.NoError(t, err)
		assert.Equal(t, "new", string(data))
		assert.NoFileExists(t, database.Path+"-wal")
		assert.NoFileExists(t, database.Path+"-shm")
		assert.NoFileExists(t, staging)
	})
	t.Run("when the database does not exist, moves the other database in its place", func(t *testing.T) {
		dir := t.TempDir()
		database := &dal.DatabaseFile{Path: filepath.Join(dir, "kowalski.db")}
		staging := filepath.Join(dir, "kowalski.db.migrating")
		require.NoError(t, os.WriteFile(staging, []byte("new"), 0o600))

		require.NoError(t, database.Replace(staging))

		assert.FileExists(t, database.Path)
	})
}

// TestCountDaoCountHome covers:
// - when the database has rows, counts the directions, those without a notes file, the sessions, the messages, and the pending and the other decision items
func TestCountDaoCountHome(t *testing.T) {
	t.Run("when the database has rows, counts the directions, those without a notes file, the sessions, the messages, and the pending and the other decision items", func(t *testing.T) {
		db := openLegacyDB(t)
		require.NoError(t, dal.Migrate(db))
		require.NoError(t, db.Exec("INSERT INTO directions (name, description, notes_file) VALUES ('b', '', 'b')").Error)
		require.NoError(t, db.Exec("INSERT INTO decision_items (session_id, message_id, needs, message_at, status) VALUES ('s1', 'm2', 'decide', '2026-11-01 00:00:00', 'handled'), ('s1', 'm3', 'decide', '2026-11-01 00:00:00', 'closed')").Error)

		counts, err := (&dal.CountDao{}).CountHome(context.Background(), db)

		require.NoError(t, err)
		assert.Equal(t, &dal.HomeCounts{Directions: 2, DirectionsWithoutNotes: 1, Sessions: 1, Messages: 1, PendingItems: 1, DoneItems: 2}, counts)
	})
}
