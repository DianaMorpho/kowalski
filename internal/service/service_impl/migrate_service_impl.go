package service_impl

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type MigrateServiceImpl struct {
	FromHome       string
	Home           string
	FromDatabase   HomeDatabase
	Database       HomeDatabase
	FromConfigRepo repo.ConfigRepo
	ConfigRepo     repo.ConfigRepo
	FromInbox      Inbox
	InboxDir       string
	NewNotesStore  func(config *model.Config) NotesStore
	// NewStaging gives the path where the copy of the database is brought up to date, in the home unless dryRun, and
	// a function that removes what is left there.
	NewStaging func(dryRun bool) (string, func(), error)
	// OpenCountRepo opens the database at path to count what it keeps, and returns the function that closes it.
	OpenCountRepo func(path string) (repo.CountRepo, func() error, error)
	// RunListening tells whether kow run of the home is running.
	RunListening func() (bool, error)
	HomePurger   HomePurger
}

func (impl *MigrateServiceImpl) Migrate(ctx context.Context, request *model.MigrationRequest) (*model.MigrationReport, error) {
	if err := impl.checkHomes(); err != nil {
		return nil, err
	}
	if !impl.FromDatabase.Exists() {
		return nil, fmt.Errorf("%w in %s", model.ErrNoDatabase, impl.FromHome)
	}
	running, err := impl.RunListening()
	if err != nil {
		return nil, err
	}
	if running {
		return nil, model.ErrKowRunRunning
	}
	hasData := impl.hasData(ctx)
	if hasData && !request.Force {
		return nil, fmt.Errorf("%s: %w", impl.Home, model.ErrHomeHasData)
	}
	old, err := impl.FromConfigRepo.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("config.json of %s: %w", impl.FromHome, err)
	}
	config := request.NewConfig(old, impl.Home)
	if err := config.Validate(); err != nil {
		return nil, err
	}
	report := &model.MigrationReport{
		FromHome:      impl.FromHome,
		Home:          impl.Home,
		DryRun:        request.DryRun,
		Config:        config,
		NotesDir:      config.NotesPath(impl.Home),
		ObsidianVault: config.ObsidianVaultName(impl.Home),
	}
	if hasData {
		report.Steps = append(report.Steps, "delete the Kowalski home "+impl.Home+" with everything in it")
		if !request.DryRun {
			if err := impl.HomePurger.Purge(); err != nil {
				return nil, err
			}
		}
	}
	if err := impl.copyDatabase(ctx, report); err != nil {
		return nil, err
	}
	report.Steps = append(report.Steps, "copy the inbox of "+impl.FromHome)
	report.Steps = append(report.Steps, "write config.json")
	notes := impl.NewNotesStore(config)
	notesStep := "create the notes vault " + report.NotesDir + " with its git repository"
	purgesNotes := hasData && request.DryRun && isInside(impl.Home, report.NotesDir)
	if notes.Initialized() && !purgesNotes {
		notesStep = "keep the notes vault " + report.NotesDir
	}
	report.Steps = append(report.Steps, notesStep)
	if request.DryRun {
		return report, nil
	}
	if _, err := impl.FromInbox.CopyTo(impl.InboxDir); err != nil {
		return nil, err
	}
	if err := impl.ConfigRepo.Save(ctx, config); err != nil {
		return nil, err
	}
	return report, notes.Init(ctx)
}

// copyDatabase brings a copy of the old database up to date where NewStaging says, counts it and, unless the report is
// a dry run, moves it in place of the home's database.
func (impl *MigrateServiceImpl) copyDatabase(ctx context.Context, report *model.MigrationReport) error {
	staging, removeStaging, err := impl.NewStaging(report.DryRun)
	if err != nil {
		return err
	}
	defer removeStaging()
	if err := impl.FromDatabase.CopyTo(staging); err != nil {
		return err
	}
	if report.Counts, err = impl.countHome(ctx, staging); err != nil {
		return err
	}
	report.Steps = append(report.Steps, "copy kowalski.db of "+impl.FromHome+" and bring its tables up to date")
	if report.DryRun {
		return nil
	}
	return impl.Database.Replace(staging)
}

func (impl *MigrateServiceImpl) countHome(ctx context.Context, path string) (*model.HomeCounts, error) {
	countRepo, closeRepo, err := impl.OpenCountRepo(path)
	if err != nil {
		return nil, err
	}
	defer closeRepo()
	return countRepo.CountHome(ctx)
}

func (impl *MigrateServiceImpl) checkHomes() error {
	if impl.FromHome == impl.Home {
		return fmt.Errorf("%w: %s", model.ErrSameHome, impl.Home)
	}
	if isInside(impl.Home, impl.FromHome) {
		return fmt.Errorf("%w: %s is in %s", model.ErrSourceInsideHome, impl.FromHome, impl.Home)
	}
	return nil
}

// hasData tells whether the home has a database or a config.json, readable or not.
func (impl *MigrateServiceImpl) hasData(ctx context.Context) bool {
	if impl.Database.Exists() {
		return true
	}
	stored, err := impl.ConfigRepo.Get(ctx)
	return stored != nil || err != nil
}

func isInside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
