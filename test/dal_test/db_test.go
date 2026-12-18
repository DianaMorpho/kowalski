package dal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
)

const (
	messagesWithNeedsSQL    = "CREATE TABLE `messages` (`session_id` text,`message_id` text,`sender` text NOT NULL,`sent_at` datetime NOT NULL,`text` text NOT NULL,`sender_open_id` text NOT NULL,`mention_open_ids` text NOT NULL,`mention_back` numeric NOT NULL,`response_kind` text NOT NULL,`content_file` text NOT NULL,`lark_message_id` text,`needs` text NOT NULL DEFAULT \"\",PRIMARY KEY (`session_id`,`message_id`))"
	messagesWithoutNeedsSQL = "CREATE TABLE `messages` (`session_id` text,`message_id` text,`sender` text NOT NULL,`sent_at` datetime NOT NULL,`text` text NOT NULL,`sender_open_id` text NOT NULL,`mention_open_ids` text NOT NULL,`mention_back` numeric NOT NULL,`response_kind` text NOT NULL,`content_file` text NOT NULL,`lark_message_id` text,PRIMARY KEY (`session_id`,`message_id`))"
)

// unanchoredCommentSQLs are the note comments of a kow that kept no words around a quote.
var unanchoredCommentSQLs = []string{
	"CREATE TABLE `note_comments` (`id` integer PRIMARY KEY AUTOINCREMENT,`direction_id` integer NOT NULL,`source` text NOT NULL,`quote` text NOT NULL DEFAULT '',`body` text NOT NULL,`status` text NOT NULL,`reply` text NOT NULL DEFAULT '',`gmt_created` datetime,`gmt_resolved` datetime)",
	"CREATE INDEX `idx_note_comments_direction_id` ON `note_comments`(`direction_id`)",
	"CREATE INDEX `idx_note_comments_status` ON `note_comments`(`status`)",
	"INSERT INTO note_comments (direction_id, source, quote, body, status, reply, gmt_created) VALUES (1, 'obsidian', '值守', '删掉', 'open', '', '2026-12-01 00:00:00')",
	"INSERT INTO note_comments (direction_id, source, quote, body, status, reply, gmt_created) VALUES (1, 'cli', '', '短一点', 'resolved', '改好了', '2026-12-01 00:00:00')",
}

// snapshotsWithoutActivitySQLs are the token snapshots of a kow that did not keep the read of the session.
var snapshotsWithoutActivitySQLs = []string{
	"CREATE TABLE `session_token_snapshots` (`session_id` text,`model` text,`input_tokens` integer NOT NULL DEFAULT 0,`output_tokens` integer NOT NULL DEFAULT 0,`cache_read_tokens` integer NOT NULL DEFAULT 0,`cache_create_tokens` integer NOT NULL DEFAULT 0,`turns` integer NOT NULL DEFAULT 0,`bot_app_id` text NOT NULL DEFAULT '',`bot_name` text NOT NULL DEFAULT '',`cli` text NOT NULL DEFAULT '',`title` text NOT NULL DEFAULT '',`gmt_created` datetime,`gmt_modified` datetime,PRIMARY KEY (`session_id`,`model`))",
	"INSERT INTO session_token_snapshots (session_id, model, input_tokens, turns, gmt_created, gmt_modified) VALUES ('s1', 'claude-opus-5-5', 48, 3, '2026-12-15 17:39:00', '2026-12-15 17:39:00')",
}

var sharedLinkItemTableSQLs = []string{
	"CREATE TABLE `decision_items` (`session_id` text,`message_id` text,`needs` text NOT NULL,`message_at` datetime NOT NULL,`status` text NOT NULL,`message_link` text,`task_id` text,`task_has_summary` numeric,`task_completed` numeric,`urgent_message_sent_at` datetime,`gmt_modified` datetime,`urgent` numeric NOT NULL DEFAULT false,`task_in_urgent_section` numeric NOT NULL DEFAULT false,PRIMARY KEY (`session_id`,`message_id`))",
	"CREATE INDEX `idx_decision_items_status` ON `decision_items`(`status`)",
}

var levelTableSQLs = []string{
	"CREATE TABLE `grades` (`session_id` text,`message_id` text,`level` text NOT NULL,`rule` text NOT NULL,`reason` text NOT NULL,`gmt_created` datetime,PRIMARY KEY (`session_id`,`message_id`))",
	"CREATE INDEX `idx_grades_level` ON `grades`(`level`)",
	"CREATE TABLE `decision_items` (`session_id` text,`message_id` text,`level` text NOT NULL,`message_at` datetime NOT NULL,`status` text NOT NULL,`message_link` text,`task_id` text,`task_has_summary` numeric,`task_completed` numeric,`urgent_message_sent_at` datetime,`gmt_modified` datetime,PRIMARY KEY (`session_id`,`message_id`))",
	"CREATE INDEX `idx_decision_items_status` ON `decision_items`(`status`)",
	"CREATE TABLE `directions` (`id` integer PRIMARY KEY AUTOINCREMENT,`name` text NOT NULL,`description` text NOT NULL,`notes_doc_url` text,`notes_covered_until` datetime,`task_list_id` text,`p0_section_id` text,`p1_section_id` text,`notes_section_id` text,`notes_task_id` text,`gmt_created` datetime,`gmt_modified` datetime)",
	"CREATE UNIQUE INDEX `idx_directions_name` ON `directions`(`name`)",
	"CREATE TABLE `unassigned_task_list` (`id` integer PRIMARY KEY AUTOINCREMENT,`task_list_id` text NOT NULL,`p0_section_id` text NOT NULL,`p1_section_id` text NOT NULL)",
}

// legacyRowsSQLs fill every table of the schema the last kow that kept tasks and notes outside the machine made.
var legacyRowsSQLs = []string{
	"INSERT INTO directions (id, name, description, notes_doc_url, notes_doc_share_pending, notes_covered_until, notes_covered_session_id, notes_covered_message_id, task_list_id, urgent_section_id, decide_section_id) " +
		"VALUES (1, 'dirA', 'desc', 'https://example.com/docx/1', 0, '2026-11-01 00:00:00', 's1', 'm1', 'listA', 'urgentA', 'decideA')",
	"INSERT INTO direction_sessions (direction_id, session_id) VALUES (1, 's1')",
	"INSERT INTO messages (session_id, message_id, sender, sent_at, text, sender_open_id, mention_open_ids, mention_back, response_kind, content_file, lark_message_id, needs, raised_hand) " +
		"VALUES ('s1', 'm1', 'session', '2026-11-01 00:00:00', 'hello', '', '[]', 0, 'final', '', 'om_1', 'decide', 1)",
	"INSERT INTO grades (session_id, message_id, needs, rule, reason) VALUES ('s1', 'm1', 'decide', 'r', 'why')",
	"INSERT INTO decision_items (session_id, message_id, needs, message_at, status, message_link, session_link, task_id, task_source_link, task_has_summary, task_completed, task_in_urgent_section, urgent) " +
		"VALUES ('s1', 'm1', 'decide', '2026-11-01 00:00:00', 'pending', 'https://example.com/m1', 'https://example.com/s1', 'task1', 'https://example.com/m1', 1, 0, 1, 1)",
	"INSERT INTO decision_summaries (session_id, message_id, away_ms, title, background, stuck, ask, options, recommendation, recommendation_reason) " +
		"VALUES ('s1', 'm1', 1000, 'title', 'bg', 'stuck', 'ask', '[]', 'rec', 'because')",
	"INSERT INTO transcript_cursors (session_id, offset, title) VALUES ('s1', 42, 'session one')",
	"INSERT INTO classify_cursors (session_id, seen_until_at, seen_until_message_id) VALUES ('s1', '2026-11-01 00:00:00', 'm1')",
	"INSERT INTO unassigned_task_list (id, task_list_id, urgent_section_id, decide_section_id) VALUES (1, 'listU', 'urgentU', 'decideU')",
}

func openLegacyDB(t *testing.T) *gorm.DB {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("testdata", "legacy_schema.sql"))
	require.NoError(t, err)
	statements := xslices.Filter(strings.Split(string(schema), ";\n"), func(sql string) bool { return strings.TrimSpace(sql) != "" })
	return openDB(t, append(statements, legacyRowsSQLs...))
}

func countRows(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Table(table).Count(&count).Error)
	return count
}

func openLevelDB(t *testing.T, messagesSQL string) *gorm.DB {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	for _, sql := range append([]string{messagesSQL}, levelTableSQLs...) {
		require.NoError(t, db.Exec(sql).Error)
	}
	return db
}

func insertMessage(t *testing.T, db *gorm.DB, messageID, needs string) {
	t.Helper()
	require.NoError(t, db.Exec("INSERT INTO messages (session_id, message_id, sender, sent_at, text, sender_open_id, mention_open_ids, mention_back, response_kind, content_file, needs) "+
		"VALUES ('s1', ?, 'session', '2026-11-01 00:00:00', 't', '', '[]', 0, 'final', '', ?)", messageID, needs).Error)
}

func insertGrade(t *testing.T, db *gorm.DB, messageID, level string) {
	t.Helper()
	require.NoError(t, db.Exec("INSERT INTO grades (session_id, message_id, level, rule, reason) VALUES ('s1', ?, ?, 'r', '')", messageID, level).Error)
}

func insertDecisionItem(t *testing.T, db *gorm.DB, messageID, level string) {
	t.Helper()
	require.NoError(t, db.Exec("INSERT INTO decision_items (session_id, message_id, level, message_at, status) VALUES ('s1', ?, ?, '2026-11-01 00:00:00', 'pending')", messageID, level).Error)
}

func gradeNeedsMap(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	var list []*dal.Grade
	require.NoError(t, db.Find(&list).Error)
	return xslices.ToMap(list, func(data *dal.Grade) (string, string) { return data.MessageID, data.Needs })
}

func itemNeedsMap(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	var list []*dal.DecisionItem
	require.NoError(t, db.Find(&list).Error)
	return xslices.ToMap(list, func(data *dal.DecisionItem) (string, string) { return data.MessageID, data.Needs })
}

func urgentItemIDs(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var list []*dal.DecisionItem
	require.NoError(t, db.Where("urgent").Order("message_id").Find(&list).Error)
	return xslices.Map(list, func(data *dal.DecisionItem) string { return data.MessageID })
}

func openDB(t *testing.T, sqls []string) *gorm.DB {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	for _, sql := range sqls {
		require.NoError(t, db.Exec(sql).Error)
	}
	return db
}

func insertSharedLinkItem(t *testing.T, db *gorm.DB, messageID, status, link string) {
	t.Helper()
	require.NoError(t, db.Exec("INSERT INTO decision_items (session_id, message_id, needs, message_at, status, message_link) VALUES ('s1', ?, 'decide', '2026-11-01 00:00:00', ?, ?)",
		messageID, status, link).Error)
}

type itemLinks struct {
	MessageLink string
	SessionLink string
}

func itemLinksMap(t *testing.T, db *gorm.DB) map[string]itemLinks {
	t.Helper()
	var list []*dal.DecisionItem
	require.NoError(t, db.Find(&list).Error)
	return xslices.ToMap(list, func(data *dal.DecisionItem) (string, itemLinks) {
		return data.MessageID, itemLinks{MessageLink: data.MessageLink, SessionLink: data.SessionLink}
	})
}

func columnNames(t *testing.T, db *gorm.DB, table string) []string {
	t.Helper()
	columnTypes, err := db.Migrator().ColumnTypes(table)
	require.NoError(t, err)
	return xslices.Map(columnTypes, gorm.ColumnType.Name)
}

// TestMigrate covers:
// - when the database is new, creates messages with a raised hand, decision items with needs and an urgent flag, directions with a notes file, note comments and the started sessions
// - when the database is new, creates the token snapshots of the sessions, their deltas with the day and the baseline flag, and Kowalski's own llm calls
// - when the database is the last one that kept tasks and notes outside the machine, keeps every row of every table, adds the notes file, the note comments and the started sessions, and reads the directions and items it kept
// - when the database is the one before token usage, keeps every row and adds the three token usage tables empty
// - when the token snapshots were stored before they kept the read of the session, adds last_activity_at and read_while_working and reads the old rows with neither
// - when the messages keep their message ids in lark_message_id, renames the column to external_message_id and keeps every id
// - when an older kow added lark_message_id back next to external_message_id, copies the ids that external_message_id lacks
// - when the database stores levels, renames the level columns
// - when grades and decision items store levels, turns P0 into decide with the item marked urgent, P2 into info, and P1 into review or decide as the message declared, else decide
// - when grades and decision items store the needs urgent, turns them into decide and marks the items urgent
// - when decision items keep the message link and the session link in one column, keeps each old link as a session link
// - when run again after the message link of an item was set, keeps it
// - when the messages table has no needs column yet, turns P1 into decide
// - when the note comments keep no words around their quotes, adds empty quote_prefix and quote_suffix and keeps every comment
// - when the database has the index on the grade level, drops it and indexes the grade needs
// - when run a second time, changes nothing
// - when several processes migrate a new database at once, all of them succeed
func TestMigrate(t *testing.T) {
	newLevelDB := func(t *testing.T) *gorm.DB {
		db := openLevelDB(t, messagesWithNeedsSQL)
		insertMessage(t, db, "urgent", "")
		insertMessage(t, db, "declared-review", "review")
		insertMessage(t, db, "declared-decide", "decide")
		insertMessage(t, db, "declared-info", "info")
		insertMessage(t, db, "declared-none", "")
		insertMessage(t, db, "progress", "")
		insertGrade(t, db, "urgent", "P0")
		insertGrade(t, db, "declared-review", "P1")
		insertGrade(t, db, "declared-decide", "P1")
		insertGrade(t, db, "declared-info", "P1")
		insertGrade(t, db, "declared-none", "P1")
		insertGrade(t, db, "progress", "P2")
		insertGrade(t, db, "no-message", "P1")
		insertDecisionItem(t, db, "urgent", "P0")
		insertDecisionItem(t, db, "declared-review", "P1")
		insertDecisionItem(t, db, "declared-none", "P1")
		return db
	}

	t.Run("when the database is new, creates messages with a raised hand, decision items with needs and an urgent flag, directions with a notes file, note comments and the started sessions", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)

		require.NoError(t, dal.Migrate(db))

		assert.Contains(t, columnNames(t, db, "messages"), "raised_hand")
		assert.Contains(t, columnNames(t, db, "grades"), "needs")
		assert.Subset(t, columnNames(t, db, "decision_items"), []string{"needs", "urgent"})
		assert.NotContains(t, columnNames(t, db, "decision_items"), "task_id")
		assert.Contains(t, columnNames(t, db, "directions"), "notes_file")
		assert.NotContains(t, columnNames(t, db, "directions"), "task_list_id")
		assert.True(t, db.Migrator().HasTable("note_comments"))
		assert.Subset(t, columnNames(t, db, "started_sessions"), []string{"session_id", "headless_id", "gmt_created"})
		assert.False(t, db.Migrator().HasTable("unassigned_task_list"))
		assert.True(t, db.Migrator().HasIndex("grades", "idx_grades_needs"))
	})
	t.Run("when the database is new, creates the token snapshots of the sessions, their deltas with the day and the baseline flag, and Kowalski's own llm calls", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)

		require.NoError(t, dal.Migrate(db))

		assert.Subset(t, columnNames(t, db, "session_token_snapshots"), []string{
			"session_id", "model", "input_tokens", "output_tokens", "cache_read_tokens", "cache_create_tokens", "turns", "bot_app_id", "bot_name", "cli", "title",
			"last_activity_at", "read_while_working", "gmt_modified",
		})
		assert.Subset(t, columnNames(t, db, "session_token_deltas"), []string{
			"id", "recorded_at", "day", "session_id", "bot_app_id", "bot_name", "cli", "model", "direction_id", "is_kowalski_bot", "is_managed_task", "is_baseline",
			"input_tokens", "output_tokens", "cache_read_tokens", "cache_create_tokens", "turns_delta",
		})
		assert.Subset(t, columnNames(t, db, "kowalski_llm_calls"), []string{
			"id", "called_at", "day", "purpose", "cli", "model", "direction_id", "session_id", "input_tokens", "output_tokens", "cache_read_tokens",
			"cache_create_tokens", "duration_ms", "ok", "estimated", "reported_cost_usd",
		})
		assert.True(t, db.Migrator().HasIndex("session_token_deltas", "idx_session_token_deltas_day"))
		assert.True(t, db.Migrator().HasIndex("kowalski_llm_calls", "idx_kowalski_llm_calls_day"))
	})
	t.Run("when the database is the one before token usage, keeps every row and adds the three token usage tables empty", func(t *testing.T) {
		db := openLegacyDB(t)
		require.NoError(t, dal.Migrate(db))
		for _, table := range []string{"session_token_snapshots", "session_token_deltas", "kowalski_llm_calls"} {
			require.NoError(t, db.Migrator().DropTable(table))
		}
		tables := []string{"directions", "direction_sessions", "messages", "grades", "decision_items", "decision_summaries", "transcript_cursors", "classify_cursors"}
		countMap := xslices.ToMap(tables, func(table string) (string, int64) { return table, countRows(t, db, table) })

		require.NoError(t, dal.Migrate(db))

		for _, table := range tables {
			assert.Equal(t, countMap[table], countRows(t, db, table), table)
		}
		for _, table := range []string{"session_token_snapshots", "session_token_deltas", "kowalski_llm_calls"} {
			assert.True(t, db.Migrator().HasTable(table), table)
			assert.Zero(t, countRows(t, db, table), table)
		}
	})
	t.Run("when the token snapshots were stored before they kept the read of the session, adds last_activity_at and read_while_working and reads the old rows with neither", func(t *testing.T) {
		db := openDB(t, snapshotsWithoutActivitySQLs)

		require.NoError(t, dal.Migrate(db))

		assert.Subset(t, columnNames(t, db, "session_token_snapshots"), []string{"last_activity_at", "read_while_working"})
		list, err := (&dal.TokenUsageDao{}).ListSnapshots(context.Background(), db, []string{"s1"})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, int64(48), list[0].InputTokens)
		assert.True(t, list[0].LastActivityAt.IsZero())
		assert.False(t, list[0].ReadWhileWorking)
	})
	t.Run("when the database is the last one that kept tasks and notes outside the machine, keeps every row of every table, adds the notes file, the note comments and the started sessions, and reads the directions and items it kept", func(t *testing.T) {
		ctx := context.Background()
		db := openLegacyDB(t)
		tables := []string{"directions", "direction_sessions", "messages", "grades", "decision_items", "decision_summaries", "transcript_cursors", "classify_cursors", "unassigned_task_list"}
		countMap := xslices.ToMap(tables, func(table string) (string, int64) { return table, countRows(t, db, table) })

		require.NoError(t, dal.Migrate(db))

		for _, table := range tables {
			assert.Equal(t, countMap[table], countRows(t, db, table), table)
			assert.Equal(t, int64(1), countRows(t, db, table), table)
		}
		assert.Contains(t, columnNames(t, db, "directions"), "notes_file")
		assert.Subset(t, columnNames(t, db, "directions"), []string{"notes_doc_url", "task_list_id"})
		assert.Subset(t, columnNames(t, db, "decision_items"), []string{"task_id", "task_source_link"})
		assert.True(t, db.Migrator().HasTable("note_comments"))
		assert.True(t, db.Migrator().HasTable("started_sessions"))
		direction, err := (&dal.DirectionDao{}).GetDirectionByName(ctx, db, "dirA")
		require.NoError(t, err)
		assert.Equal(t, "", direction.NotesFile)
		assert.Equal(t, "m1", direction.NotesCoveredMessageID)
		items, err := (&dal.DecisionItemDao{}).ListItemsByStatus(ctx, db, "pending")
		require.NoError(t, err)
		require.Len(t, items, 1)
		assert.Equal(t, []string{"https://example.com/m1", "https://example.com/s1"}, []string{items[0].MessageLink, items[0].SessionLink})
		assert.True(t, items[0].Urgent)
		var taskID string
		require.NoError(t, db.Raw("SELECT task_id FROM decision_items WHERE message_id = 'm1'").Scan(&taskID).Error)
		assert.Equal(t, "task1", taskID)
	})
	t.Run("when the messages keep their message ids in lark_message_id, renames the column to external_message_id and keeps every id", func(t *testing.T) {
		db := openLegacyDB(t)

		require.NoError(t, dal.Migrate(db))

		assert.Contains(t, columnNames(t, db, "messages"), "external_message_id")
		assert.NotContains(t, columnNames(t, db, "messages"), "lark_message_id")
		var id string
		require.NoError(t, db.Raw("SELECT external_message_id FROM messages WHERE message_id = 'm1'").Scan(&id).Error)
		assert.Equal(t, "om_1", id)
	})
	t.Run("when an older kow added lark_message_id back next to external_message_id, copies the ids that external_message_id lacks", func(t *testing.T) {
		db := openLegacyDB(t)
		require.NoError(t, dal.Migrate(db))
		require.NoError(t, db.Exec("ALTER TABLE messages ADD COLUMN lark_message_id text").Error)
		require.NoError(t, db.Exec("INSERT INTO messages (session_id, message_id, sender, sent_at, text, sender_open_id, mention_open_ids, mention_back, response_kind, content_file, lark_message_id) "+
			"VALUES ('s1', 'm2', 'session', '2026-11-02 00:00:00', 'later', '', '[]', 0, 'final', '', 'om_2')").Error)
		require.NoError(t, db.Exec("UPDATE messages SET lark_message_id = 'om_stale' WHERE message_id = 'm1'").Error)

		require.NoError(t, dal.Migrate(db))

		var ids []string
		require.NoError(t, db.Raw("SELECT external_message_id FROM messages ORDER BY message_id").Scan(&ids).Error)
		assert.Equal(t, []string{"om_1", "om_2"}, ids)
	})
	t.Run("when the database stores levels, renames the level columns", func(t *testing.T) {
		db := newLevelDB(t)

		require.NoError(t, dal.Migrate(db))

		for _, table := range []string{"grades", "decision_items"} {
			assert.Contains(t, columnNames(t, db, table), "needs")
			assert.NotContains(t, columnNames(t, db, table), "level")
		}
	})
	t.Run("when grades and decision items store levels, turns P0 into decide with the item marked urgent, P2 into info, and P1 into review or decide as the message declared, else decide", func(t *testing.T) {
		db := newLevelDB(t)

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, map[string]string{
			"urgent":          "decide",
			"declared-review": "review",
			"declared-decide": "decide",
			"declared-info":   "decide",
			"declared-none":   "decide",
			"progress":        "info",
			"no-message":      "decide",
		}, gradeNeedsMap(t, db))
		assert.Equal(t, map[string]string{"urgent": "decide", "declared-review": "review", "declared-none": "decide"}, itemNeedsMap(t, db))
		assert.Equal(t, []string{"urgent"}, urgentItemIDs(t, db))
	})
	t.Run("when grades and decision items store the needs urgent, turns them into decide and marks the items urgent", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)
		require.NoError(t, dal.Migrate(db))
		require.NoError(t, db.Exec("INSERT INTO grades (session_id, message_id, needs, rule, reason) VALUES ('s1', 'a', 'urgent', 'r', ''), ('s1', 'b', 'review', 'r', '')").Error)
		require.NoError(t, db.Exec("INSERT INTO decision_items (session_id, message_id, needs, message_at, status) "+
			"VALUES ('s1', 'a', 'urgent', '2026-11-01 00:00:00', 'pending'), ('s1', 'b', 'review', '2026-11-01 00:00:00', 'pending')").Error)

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, map[string]string{"a": "decide", "b": "review"}, gradeNeedsMap(t, db))
		assert.Equal(t, map[string]string{"a": "decide", "b": "review"}, itemNeedsMap(t, db))
		assert.Equal(t, []string{"a"}, urgentItemIDs(t, db))
	})
	t.Run("when decision items keep the message link and the session link in one column, keeps each old link as a session link", func(t *testing.T) {
		db := openDB(t, sharedLinkItemTableSQLs)
		insertSharedLinkItem(t, db, "pending", "pending", "https://example.com/chat/s1")
		insertSharedLinkItem(t, db, "handled", "handled", "https://example.com/m3")

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, map[string]itemLinks{
			"pending": {SessionLink: "https://example.com/chat/s1"},
			"handled": {SessionLink: "https://example.com/m3"},
		}, itemLinksMap(t, db))
	})
	t.Run("when run again after the message link of an item was set, keeps it", func(t *testing.T) {
		db := openDB(t, sharedLinkItemTableSQLs)
		insertSharedLinkItem(t, db, "pending", "pending", "https://example.com/chat/s1")
		require.NoError(t, dal.Migrate(db))
		require.NoError(t, db.Model(&dal.DecisionItem{}).Where("message_id = ?", "pending").Update("message_link", "https://example.com/m1").Error)

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, map[string]itemLinks{
			"pending": {MessageLink: "https://example.com/m1", SessionLink: "https://example.com/chat/s1"},
		}, itemLinksMap(t, db))
	})
	t.Run("when the messages table has no needs column yet, turns P1 into decide", func(t *testing.T) {
		db := openLevelDB(t, messagesWithoutNeedsSQL)
		require.NoError(t, db.Exec("INSERT INTO messages (session_id, message_id, sender, sent_at, text, sender_open_id, mention_open_ids, mention_back, response_kind, content_file) "+
			"VALUES ('s1', 'm1', 'session', '2026-11-01 00:00:00', 't', '', '[]', 0, 'final', '')").Error)
		insertGrade(t, db, "m1", "P1")
		insertDecisionItem(t, db, "m1", "P1")

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, map[string]string{"m1": "decide"}, gradeNeedsMap(t, db))
		assert.Equal(t, map[string]string{"m1": "decide"}, itemNeedsMap(t, db))
	})
	t.Run("when the database has the index on the grade level, drops it and indexes the grade needs", func(t *testing.T) {
		db := newLevelDB(t)

		require.NoError(t, dal.Migrate(db))

		assert.False(t, db.Migrator().HasIndex("grades", "idx_grades_level"))
		assert.True(t, db.Migrator().HasIndex("grades", "idx_grades_needs"))
	})
	t.Run("when the note comments keep no words around their quotes, adds empty quote_prefix and quote_suffix and keeps every comment", func(t *testing.T) {
		db := openDB(t, unanchoredCommentSQLs)

		require.NoError(t, dal.Migrate(db))

		assert.Subset(t, columnNames(t, db, "note_comments"), []string{"quote_prefix", "quote_suffix"})
		comments, err := (&dal.NoteCommentDao{}).List(context.Background(), db, 1, "")
		require.NoError(t, err)
		require.Len(t, comments, 2)
		assert.Equal(t, []string{"值守", "", "", "删掉", "open"}, []string{comments[0].Quote, comments[0].QuotePrefix, comments[0].QuoteSuffix, comments[0].Body, comments[0].Status})
		assert.Equal(t, []string{"", "", "", "短一点", "resolved", "改好了"}, []string{comments[1].Quote, comments[1].QuotePrefix, comments[1].QuoteSuffix, comments[1].Body, comments[1].Status, comments[1].Reply})
	})
	t.Run("when run a second time, changes nothing", func(t *testing.T) {
		db := newLevelDB(t)
		require.NoError(t, dal.Migrate(db))
		grades, items := gradeNeedsMap(t, db), itemNeedsMap(t, db)
		columnMap := xslices.ToMap([]string{"grades", "decision_items", "directions", "unassigned_task_list", "note_comments"}, func(table string) (string, []string) {
			return table, columnNames(t, db, table)
		})

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, grades, gradeNeedsMap(t, db))
		assert.Equal(t, items, itemNeedsMap(t, db))
		assert.Equal(t, []string{"urgent"}, urgentItemIDs(t, db))
		for table, columns := range columnMap {
			assert.Equal(t, columns, columnNames(t, db, table), table)
		}
		assert.False(t, db.Migrator().HasIndex("grades", "idx_grades_level"))
	})
	t.Run("when several processes migrate a new database at once, all of them succeed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "kowalski.db")
		var migrations sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			db, err := dal.Open(path)
			require.NoError(t, err)
			migrations.Go(func() { errs[i] = dal.Migrate(db) })
		}
		migrations.Wait()

		for _, err := range errs {
			assert.NoError(t, err)
		}
	})
}

// TestMigrateWorklog covers:
// - when the database is new, creates the triage and route events indexed by when they were recorded, and the external ref of the directions and the tasks
// - when the database is the last one before the worklog, keeps every direction with no external ref and adds the event tables empty
func TestMigrateWorklog(t *testing.T) {
	t.Run("when the database is new, creates the triage and route events indexed by when they were recorded, and the external ref of the directions and the tasks", func(t *testing.T) {
		db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
		require.NoError(t, err)

		require.NoError(t, dal.Migrate(db))

		assert.Subset(t, columnNames(t, db, "triage_events"), []string{
			"id", "thread_id", "session_id", "direction_id", "message_id", "decision", "user_action", "urgent", "forced", "created_at",
		})
		assert.Subset(t, columnNames(t, db, "route_events"), []string{"id", "direction_id", "action", "task_id", "bot_name", "cache_warm", "created_at"})
		assert.True(t, db.Migrator().HasIndex("triage_events", "idx_triage_events_created_at"))
		assert.True(t, db.Migrator().HasIndex("route_events", "idx_route_events_created_at"))
		assert.Contains(t, columnNames(t, db, "directions"), "external_ref")
		assert.Contains(t, columnNames(t, db, "managed_threads"), "external_ref")
	})
	t.Run("when the database is the last one before the worklog, keeps every direction with no external ref and adds the event tables empty", func(t *testing.T) {
		ctx := context.Background()
		db := openLegacyDB(t)
		directions := countRows(t, db, "directions")

		require.NoError(t, dal.Migrate(db))

		assert.Equal(t, directions, countRows(t, db, "directions"))
		direction, err := (&dal.DirectionDao{}).GetDirectionByName(ctx, db, "dirA")
		require.NoError(t, err)
		assert.Empty(t, direction.ExternalRef)
		for _, table := range []string{"triage_events", "route_events"} {
			assert.True(t, db.Migrator().HasTable(table), table)
			assert.Zero(t, countRows(t, db, table), table)
		}
	})
}
