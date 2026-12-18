package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type MigrateService interface {
	// Migrate copies another Kowalski home into this one and changes nothing in the other home: a copy of its database
	// with the tables brought up to date, its inbox, its config.json without the keys this kow no longer reads, and a
	// notes vault for this home. It replaces a home that already has data only with Force, and with DryRun it only
	// checks, counts and says what it would do.
	Migrate(ctx context.Context, request *model.MigrationRequest) (*model.MigrationReport, error)
}
