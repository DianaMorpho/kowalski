package repo

import "github.com/DianaMorpho/kowalski/internal/model"

// RoundRepo keeps the newest round report of each kind for as long as kow run runs.
type RoundRepo interface {
	Save(report *model.RoundReport)

	// Latest returns the newest report of the kind, or nil when no round of the kind finished yet.
	Latest(kind model.RoundKind) *model.RoundReport
}
