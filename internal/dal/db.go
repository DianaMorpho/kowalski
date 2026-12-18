package dal

import (
	"fmt"
	"net/url"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	gradeLevelIndex = "idx_grades_level"

	levelToNeedsSQL = `UPDATE %[1]s SET needs = CASE needs
	WHEN 'P0' THEN 'urgent'
	WHEN 'P2' THEN 'info'
	ELSE COALESCE((SELECT messages.needs FROM messages
		WHERE messages.session_id = %[1]s.session_id AND messages.message_id = %[1]s.message_id AND messages.needs IN ('decide', 'review')), 'decide')
	END
WHERE needs IN ('P0', 'P1', 'P2')`

	urgentGradeToDecideSQL = `UPDATE grades SET needs = 'decide' WHERE needs = 'urgent'`
	urgentItemToDecideSQL  = `UPDATE decision_items SET needs = 'decide', urgent = TRUE WHERE needs = 'urgent'`
	sessionLinkColumn      = "session_link"
	sessionLinkSQL         = `UPDATE decision_items SET session_link = COALESCE(message_link, ''), message_link = ''`
	oldMessageIDColumn     = "lark_message_id"
	oldMessageIDSQL        = `UPDATE messages SET external_message_id = lark_message_id
WHERE COALESCE(external_message_id, '') = '' AND COALESCE(lark_message_id, '') != ''`
)

type columnRename struct {
	table string
	from  string
	to    string
}

var columnRenames = []columnRename{
	{Grade{}.TableName(), "level", "needs"},
	{DecisionItem{}.TableName(), "level", "needs"},
	{Message{}.TableName(), oldMessageIDColumn, "external_message_id"},
}

func Models() []any {
	return []any{
		&Direction{},
		&DirectionSession{},
		&Message{},
		&Grade{},
		&DecisionItem{},
		&DecisionSummary{},
		&TranscriptCursor{},
		&ClassifyCursor{},
		&NoteComment{},
		&StartedSession{},
		&ManagedThread{},
		&SessionTokenSnapshot{},
		&SessionTokenDelta{},
		&KowalskiLLMCall{},
		&RemoteNode{},
		&RemoteSession{},
		&RemoteNodeCommand{},
		&TriageEvent{},
		&RouteEvent{},
	}
}

func Open(path string) (*gorm.DB, error) {
	query := url.Values{"_pragma": {"foreign_keys(1)", "journal_mode(WAL)", "busy_timeout(5000)"}, "_txlock": {"immediate"}}
	dsn := (&url.URL{Scheme: "file", Opaque: path, RawQuery: query.Encode()}).String()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return db, nil
}

// OpenReadOnly opens the database so that no statement can write to it.
func OpenReadOnly(path string) (*gorm.DB, error) {
	query := url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}
	dsn := (&url.URL{Scheme: "file", Opaque: path, RawQuery: query.Encode()}).String()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, fmt.Errorf("open database %s read-only: %w", path, err)
	}
	return db, nil
}

func closeDB(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get database handle: %w", err)
	}
	return sqlDB.Close()
}

// Migrate creates the tables, and upgrades a database whose grades and decision items still store levels P0, P1 and P2,
// or the needs urgent, which is now the urgent flag of a decision item on top of the needs decide.
// The message ids an older kow kept in lark_message_id move to external_message_id.
// Decision items that kept the message link and the session link in one column keep that link as a session link,
// because it cannot tell which it was.
// Tables and columns only an older kow used stay as they are, unread, so no stored row is lost.
// It runs in one transaction, so a failed upgrade leaves the database as it was.
func Migrate(db *gorm.DB) error {
	return db.Transaction(migrate)
}

func migrate(db *gorm.DB) error {
	if err := renameColumns(db); err != nil {
		return fmt.Errorf("rename columns: %w", err)
	}
	knowsSessionLink := db.Migrator().HasColumn(DecisionItem{}.TableName(), sessionLinkColumn)
	if err := db.AutoMigrate(Models()...); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	for _, table := range []string{Grade{}.TableName(), DecisionItem{}.TableName()} {
		if err := db.Exec(fmt.Sprintf(levelToNeedsSQL, table)).Error; err != nil {
			return fmt.Errorf("turn levels of %s into needs: %w", table, err)
		}
	}
	for _, statement := range []string{urgentGradeToDecideSQL, urgentItemToDecideSQL} {
		if err := db.Exec(statement).Error; err != nil {
			return fmt.Errorf("turn needs urgent into decide: %w", err)
		}
	}
	if db.Migrator().HasColumn(Message{}.TableName(), oldMessageIDColumn) {
		if err := db.Exec(oldMessageIDSQL).Error; err != nil {
			return fmt.Errorf("copy message ids an older kow wrote: %w", err)
		}
	}
	if !knowsSessionLink {
		if err := db.Exec(sessionLinkSQL).Error; err != nil {
			return fmt.Errorf("keep session links apart from message links: %w", err)
		}
	}
	return nil
}

func renameColumns(db *gorm.DB) error {
	migrator := db.Migrator()
	for _, rename := range columnRenames {
		if !migrator.HasColumn(rename.table, rename.from) || migrator.HasColumn(rename.table, rename.to) {
			continue
		}
		if err := migrator.RenameColumn(rename.table, rename.from, rename.to); err != nil {
			return err
		}
	}
	if !migrator.HasIndex(Grade{}.TableName(), gradeLevelIndex) {
		return nil
	}
	return migrator.DropIndex(Grade{}.TableName(), gradeLevelIndex)
}
