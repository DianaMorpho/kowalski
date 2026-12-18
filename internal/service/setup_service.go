package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type SetupService interface {
	// Plan checks, without changing anything, each thing kow setup install sets up, and says what install would do.
	Plan(ctx context.Context, request *model.SetupRequest) *model.SetupReport

	// Install does what Plan finds pending, step by step, and stops before a step when an item of an earlier step is
	// blocked; running it again does only what is still pending.
	Install(ctx context.Context, request *model.SetupRequest) (*model.SetupReport, error)

	// Inspect checks, without changing anything, that kow run is running and its last round went well, that the hooks
	// are in place and that the notes vault exists.
	Inspect(ctx context.Context, request *model.SetupRequest) *model.SetupReport

	// Reset stops and removes the service and removes the hooks of this Kowalski home, keeping config.json and the
	// database unless purge is set, which deletes the home.
	Reset(ctx context.Context, purge bool) (*model.SetupReport, error)
}
