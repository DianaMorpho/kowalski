package dal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// TestMigrateManagedThreads covers:
// - when the database is new, creates managed_threads with a unique thread root and indexes on the direction, the session and the status
// - when the database is the last one that kept tasks and notes outside the machine, keeps every row and adds managed_threads
// - when the database is one that had no managed_threads yet, keeps every row and adds managed_threads
// - when the database already holds tasks, migrating again keeps them as they were
func TestMigrateManagedThreads(t *testing.T) {
	ctx := context.Background()
	t.Run("when the database is new, creates managed_threads with a unique thread root and indexes on the direction, the session and the status", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)

		require.NoError(t, dal.Migrate(db))

		assert.Subset(t, columnNames(t, db, "managed_threads"), []string{
			"id", "direction_id", "chat_id", "thread_root_id", "thread_id", "thread_link", "session_id", "worker_bot_app_id",
			"worker_bot_name", "task_title", "task_goal", "status", "auto_round_count", "last_triage_message_id",
			"completed_at", "closed_at", "close_reason", "gmt_created", "gmt_modified",
		})
		for _, index := range []string{"idx_managed_threads_thread_root_id", "idx_managed_threads_direction_id", "idx_managed_threads_session_id", "idx_managed_threads_status"} {
			assert.True(t, db.Migrator().HasIndex("managed_threads", index), index)
		}
	})
	t.Run("when the database is the last one that kept tasks and notes outside the machine, keeps every row and adds managed_threads", func(t *testing.T) {
		db := openLegacyDB(t)
		tables := []string{"directions", "direction_sessions", "messages", "grades", "decision_items", "decision_summaries", "transcript_cursors", "classify_cursors"}
		countMap := xslices.ToMap(tables, func(table string) (string, int64) { return table, countRows(t, db, table) })

		require.NoError(t, dal.Migrate(db))

		for _, table := range tables {
			assert.Equal(t, countMap[table], countRows(t, db, table), table)
		}
		assert.True(t, db.Migrator().HasTable("managed_threads"))
	})
	t.Run("when the database is one that had no managed_threads yet, keeps every row and adds managed_threads", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)
		require.NoError(t, dal.Migrate(db))
		require.NoError(t, db.Migrator().DropTable("managed_threads"))
		created, err := (&dal.DirectionDao{}).CreateDirection(ctx, db, &dal.Direction{Name: "proj", Description: "d"})
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, (&dal.StartedSessionDao{}).Create(ctx, db, &dal.StartedSession{SessionID: "s1", HeadlessID: "hl_1"}))

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, int64(1), countRows(t, db, "directions"))
		assert.Equal(t, int64(1), countRows(t, db, "started_sessions"))
		assert.True(t, db.Migrator().HasTable("managed_threads"))
	})
	t.Run("when the database already holds tasks, migrating again keeps them as they were", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)
		require.NoError(t, dal.Migrate(db))
		closedAt := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
		created, err := (&dal.ManagedThreadDao{}).Create(ctx, db, &dal.ManagedThread{
			DirectionID: 1, ThreadRootID: "om_root", SessionID: "s1", Status: "closed", ClosedAt: &closedAt, CloseReason: "done",
		})
		require.NoError(t, err)
		require.True(t, created)

		require.NoError(t, dal.Migrate(db))

		stored, err := (&dal.ManagedThreadDao{}).GetByThreadRootID(ctx, db, "om_root")
		require.NoError(t, err)
		assert.Equal(t, "closed", stored.Status)
		assert.Equal(t, "done", stored.CloseReason)
		require.NotNil(t, stored.ClosedAt)
		assert.True(t, stored.ClosedAt.Equal(closedAt))
		assert.Nil(t, stored.CompletedAt)
	})
}

// TestBotProfilesDaoRead covers:
// - when the file does not exist, returns no profiles
// - when the file is a list of profiles, returns them
// - when the file is an object whose bot_profiles is the list, returns them
// - when a profile has a field kow does not know, returns an error naming the file
func TestBotProfilesDaoRead(t *testing.T) {
	write := func(t *testing.T, text string) *dal.BotProfilesDao {
		path := filepath.Join(t.TempDir(), "bot_profiles.json")
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		return &dal.BotProfilesDao{Path: path}
	}
	t.Run("when the file does not exist, returns no profiles", func(t *testing.T) {
		profiles, err := (&dal.BotProfilesDao{Path: filepath.Join(t.TempDir(), "bot_profiles.json")}).Read()

		require.NoError(t, err)
		assert.Nil(t, profiles)
	})
	t.Run("when the file is a list of profiles, returns them", func(t *testing.T) {
		profiles, err := write(t, `[{"bot_app_id":"cli_a","name":"Claude","strengths":["coding"],"default_working_dir":"/work"}]`).Read()

		require.NoError(t, err)
		assert.Equal(t, []*dal.BotProfile{{BotAppID: "cli_a", Name: "Claude", Strengths: []string{"coding"}, DefaultWorkingDir: "/work"}}, profiles)
	})
	t.Run("when the file is an object whose bot_profiles is the list, returns them", func(t *testing.T) {
		profiles, err := write(t, `{"bot_profiles":[{"bot_app_id":"cli_a","open_id":"ou_a","harness":"codex","provider":"openai","description":"d"}]}`).Read()

		require.NoError(t, err)
		assert.Equal(t, []*dal.BotProfile{{BotAppID: "cli_a", OpenID: "ou_a", Harness: "codex", Provider: "openai", Description: "d"}}, profiles)
	})
	t.Run("when a profile has a field kow does not know, returns an error naming the file", func(t *testing.T) {
		_, err := write(t, `[{"bot_app_id":"cli_a","skills":["x"]}]`).Read()

		assert.ErrorContains(t, err, "bot_profiles.json")
		assert.ErrorContains(t, err, "skills")
	})
}
