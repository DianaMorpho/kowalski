package dal

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

var remoteNodeTables = []string{"remote_nodes", "remote_sessions", "remote_node_commands"}

// TestMigrateRemoteNodes covers:
// - when the database is new, creates the nodes, the sessions they reported and the commands for them, indexed by node and status
// - when the database is the one before the nodes, keeps every row and adds the three node tables empty
func TestMigrateRemoteNodes(t *testing.T) {
	t.Run("when the database is new, creates the nodes, the sessions they reported and the commands for them, indexed by node and status", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)

		require.NoError(t, dal.Migrate(db))

		assert.Subset(t, columnNames(t, db, "remote_nodes"), []string{
			"node_id", "hostname", "botmux_version", "bot_apps_json", "last_seen_at", "last_error", "gmt_created", "gmt_modified",
		})
		assert.Subset(t, columnNames(t, db, "remote_sessions"), []string{"session_id", "node_id", "session_json", "updated_at"})
		assert.Subset(t, columnNames(t, db, "remote_node_commands"), []string{
			"id", "node_id", "kind", "session_id", "status", "acted", "error_text", "gmt_created", "gmt_modified", "completed_at",
		})
		assert.True(t, db.Migrator().HasIndex("remote_sessions", "idx_remote_sessions_node_id"))
		assert.True(t, db.Migrator().HasIndex("remote_node_commands", "idx_remote_node_commands_node_id"))
		assert.True(t, db.Migrator().HasIndex("remote_node_commands", "idx_remote_node_commands_status"))
	})
	t.Run("when the database is the one before the nodes, keeps every row and adds the three node tables empty", func(t *testing.T) {
		db := openLegacyDB(t)
		require.NoError(t, dal.Migrate(db))
		for _, table := range remoteNodeTables {
			require.NoError(t, db.Migrator().DropTable(table))
		}
		tables := []string{"directions", "direction_sessions", "messages", "grades", "decision_items", "decision_summaries", "transcript_cursors", "classify_cursors"}
		countMap := xslices.ToMap(tables, func(table string) (string, int64) { return table, countRows(t, db, table) })

		require.NoError(t, dal.Migrate(db))

		for _, table := range tables {
			assert.Equal(t, countMap[table], countRows(t, db, table), table)
		}
		for _, table := range remoteNodeTables {
			assert.True(t, db.Migrator().HasTable(table), table)
			assert.Zero(t, countRows(t, db, table), table)
		}
	})
}
