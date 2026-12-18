package dal

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

const countSQL = `SELECT
	(SELECT COUNT(*) FROM directions) AS directions,
	(SELECT COUNT(*) FROM directions WHERE COALESCE(notes_file, '') = '') AS directions_without_notes,
	(SELECT COUNT(*) FROM transcript_cursors) AS sessions,
	(SELECT COUNT(*) FROM messages) AS messages,
	(SELECT COUNT(*) FROM decision_items WHERE status = 'pending') AS pending_items,
	(SELECT COUNT(*) FROM decision_items WHERE status != 'pending') AS done_items`

// HomeCounts counts the rows of a Kowalski database that a person cares about.
type HomeCounts struct {
	Directions             int64
	DirectionsWithoutNotes int64
	Sessions               int64
	Messages               int64
	PendingItems           int64
	DoneItems              int64
}

type CountDao struct{}

func (d *CountDao) CountHome(ctx context.Context, db *gorm.DB) (*HomeCounts, error) {
	counts := &HomeCounts{}
	if err := db.WithContext(ctx).Raw(countSQL).Scan(counts).Error; err != nil {
		return nil, fmt.Errorf("count rows: %w", err)
	}
	return counts, nil
}
