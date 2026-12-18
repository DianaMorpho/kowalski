package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/DianaMorpho/kowalski/internal/component/localnotes"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const stagingDatabaseSuffix = ".migrating"

// NewMigrateFacade builds kow migrate, which copies the Kowalski home fromHome into home.
func NewMigrateFacade(home, fromHome string) (*facade.MigrateFacade, error) {
	home, err := absolutePath(home)
	if err != nil {
		return nil, err
	}
	if fromHome, err = absolutePath(fromHome); err != nil {
		return nil, err
	}
	database := newDatabaseFile(home)
	return &facade.MigrateFacade{MigrateService: &service_impl.MigrateServiceImpl{
		FromHome:       fromHome,
		Home:           home,
		FromDatabase:   newDatabaseFile(fromHome),
		Database:       database,
		FromConfigRepo: &repo_impl.ConfigRepoImpl{ConfigDao: &dal.ConfigDao{Path: filepath.Join(fromHome, configFileName)}},
		ConfigRepo:     &repo_impl.ConfigRepoImpl{ConfigDao: &dal.ConfigDao{Path: filepath.Join(home, configFileName)}},
		FromInbox:      &dal.InboxDao{Dir: filepath.Join(fromHome, inboxDirName)},
		InboxDir:       filepath.Join(home, inboxDirName),
		NewNotesStore: func(config *model.Config) service_impl.NotesStore {
			return localnotes.NewStore(config.NotesPath(home))
		},
		NewStaging: func(dryRun bool) (string, func(), error) {
			if !dryRun {
				staging := &dal.DatabaseFile{Path: database.Path + stagingDatabaseSuffix}
				return staging.Path, func() { staging.Remove() }, staging.Remove()
			}
			dir, err := os.MkdirTemp("", "kow-migrate-")
			if err != nil {
				return "", nil, fmt.Errorf("create a temporary dir: %w", err)
			}
			return filepath.Join(dir, databaseFileName), func() { os.RemoveAll(dir) }, nil
		},
		OpenCountRepo: openCountRepo,
		RunListening:  func() (bool, error) { return wakesignal.Listening(WakeSocketPath(home)) },
		HomePurger:    &dal.HomeDir{Path: home, Markers: []string{databaseFileName, configFileName}},
	}}, nil
}

func openCountRepo(path string) (repo.CountRepo, func() error, error) {
	db, err := dal.Open(path)
	if err != nil {
		return nil, nil, err
	}
	return &repo_impl.CountRepoImpl{DB: db, CountDao: &dal.CountDao{}}, func() error { return closeDB(db) }, nil
}

// absolutePath makes path absolute and resolves its symlinks when it exists, so two names of one directory compare equal.
func absolutePath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", path, err)
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	return path, nil
}
