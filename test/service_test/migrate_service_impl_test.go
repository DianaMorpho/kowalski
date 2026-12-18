package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeHomeDatabase struct {
	exists   bool
	copies   []string
	replaced []string
}

func (d *fakeHomeDatabase) Exists() bool { return d.exists }

func (d *fakeHomeDatabase) CopyTo(path string) error {
	d.copies = append(d.copies, path)
	return nil
}

func (d *fakeHomeDatabase) Replace(path string) error {
	d.replaced = append(d.replaced, path)
	d.exists = true
	return nil
}

type fakeInbox struct {
	copiedTo []string
}

func (i *fakeInbox) CopyTo(dir string) (int, error) {
	i.copiedTo = append(i.copiedTo, dir)
	return 2, nil
}

type fakeCountRepo struct {
	counts *model.HomeCounts
}

func (r *fakeCountRepo) CountHome(ctx context.Context) (*model.HomeCounts, error) {
	return r.counts, nil
}

type migrateFixture struct {
	fromDatabase   *fakeHomeDatabase
	database       *fakeHomeDatabase
	fromConfigRepo *fakeConfigRepo
	configRepo     *fakeConfigRepo
	fromInbox      *fakeInbox
	notes          *fakeNotesStore
	purger         *fakeHomePurger
	running        bool
	countedPaths   []string
	removedStaging int
	service        *service_impl.MigrateServiceImpl
}

func newMigrateFixture() *migrateFixture {
	f := &migrateFixture{
		fromDatabase:   &fakeHomeDatabase{exists: true},
		database:       &fakeHomeDatabase{},
		fromConfigRepo: &fakeConfigRepo{stored: &model.Config{LLMCLI: model.LLMCLIAgy, UserOpenID: "ou_user"}},
		configRepo:     &fakeConfigRepo{},
		fromInbox:      &fakeInbox{},
		notes:          &fakeNotesStore{missing: true},
		purger:         &fakeHomePurger{},
	}
	f.service = &service_impl.MigrateServiceImpl{
		FromHome:       "/old",
		Home:           "/new",
		FromDatabase:   f.fromDatabase,
		Database:       f.database,
		FromConfigRepo: f.fromConfigRepo,
		ConfigRepo:     f.configRepo,
		FromInbox:      f.fromInbox,
		InboxDir:       "/new/inbox",
		NewNotesStore:  func(config *model.Config) service_impl.NotesStore { return f.notes },
		NewStaging: func(dryRun bool) (string, func(), error) {
			path := "/new/kowalski.db.migrating"
			if dryRun {
				path = "/tmp/kow-migrate/kowalski.db"
			}
			return path, func() { f.removedStaging++ }, nil
		},
		OpenCountRepo: func(path string) (repo.CountRepo, func() error, error) {
			f.countedPaths = append(f.countedPaths, path)
			return &fakeCountRepo{counts: &model.HomeCounts{Directions: 3, Messages: 40, PendingItems: 2}}, func() error { return nil }, nil
		},
		RunListening: func() (bool, error) { return f.running, nil },
		HomePurger:   f.purger,
	}
	return f
}

func (f *migrateFixture) assertNothingChanged(t *testing.T) {
	t.Helper()
	assert.Empty(t, f.database.replaced)
	assert.Empty(t, f.fromInbox.copiedTo)
	assert.Empty(t, f.configRepo.saved)
	assert.Zero(t, f.notes.inits)
	assert.Zero(t, f.purger.purges)
}

// TestMigrateServiceImplMigrate covers:
// - when the home to migrate from has no database, returns ErrNoDatabase and changes nothing
// - when the home to migrate from is the home itself, returns ErrSameHome
// - when the home to migrate from is inside the home, returns ErrSourceInsideHome
// - when kow run of the home is running, returns ErrKowRunRunning and changes nothing
// - when the home already has a database or a config.json and Force is not set, returns ErrHomeHasData and changes nothing
// - when the home is new, copies the database into the home, counts the copy, moves it in place, copies the inbox, writes config.json and creates the notes vault
// - when the home has data and Force is set, deletes the home before it copies
// - when DryRun is set, copies the database only to a temporary path to count it and changes nothing in the home
// - when DryRun and Force are set on a home whose notes vault is inside it, says it would delete the home and create the notes vault again
func TestMigrateServiceImplMigrate(t *testing.T) {
	ctx := context.Background()
	t.Run("when the home to migrate from has no database, returns ErrNoDatabase and changes nothing", func(t *testing.T) {
		f := newMigrateFixture()
		f.fromDatabase.exists = false

		_, err := f.service.Migrate(ctx, &model.MigrationRequest{})

		assert.ErrorIs(t, err, model.ErrNoDatabase)
		assert.Empty(t, f.fromDatabase.copies)
		f.assertNothingChanged(t)
	})
	t.Run("when the home to migrate from is the home itself, returns ErrSameHome", func(t *testing.T) {
		f := newMigrateFixture()
		f.service.FromHome = "/new"

		_, err := f.service.Migrate(ctx, &model.MigrationRequest{Force: true})

		assert.ErrorIs(t, err, model.ErrSameHome)
	})
	t.Run("when the home to migrate from is inside the home, returns ErrSourceInsideHome", func(t *testing.T) {
		f := newMigrateFixture()
		f.service.FromHome = "/new/backup"

		_, err := f.service.Migrate(ctx, &model.MigrationRequest{Force: true})

		assert.ErrorIs(t, err, model.ErrSourceInsideHome)
		assert.Zero(t, f.purger.purges)
	})
	t.Run("when kow run of the home is running, returns ErrKowRunRunning and changes nothing", func(t *testing.T) {
		f := newMigrateFixture()
		f.running = true

		_, err := f.service.Migrate(ctx, &model.MigrationRequest{Force: true})

		assert.ErrorIs(t, err, model.ErrKowRunRunning)
		f.assertNothingChanged(t)
	})
	t.Run("when the home already has a database or a config.json and Force is not set, returns ErrHomeHasData and changes nothing", func(t *testing.T) {
		withDatabase := newMigrateFixture()
		withDatabase.database.exists = true
		withConfig := newMigrateFixture()
		withConfig.configRepo.stored = &model.Config{}

		for _, f := range []*migrateFixture{withDatabase, withConfig} {
			_, err := f.service.Migrate(ctx, &model.MigrationRequest{})

			assert.ErrorIs(t, err, model.ErrHomeHasData)
			assert.Empty(t, f.fromDatabase.copies)
			f.assertNothingChanged(t)
		}
	})
	t.Run("when the home is new, copies the database into the home, counts the copy, moves it in place, copies the inbox, writes config.json and creates the notes vault", func(t *testing.T) {
		f := newMigrateFixture()

		report, err := f.service.Migrate(ctx, &model.MigrationRequest{DashboardPort: 9000})

		require.NoError(t, err)
		assert.Equal(t, []string{"/new/kowalski.db.migrating"}, f.fromDatabase.copies)
		assert.Equal(t, []string{"/new/kowalski.db.migrating"}, f.countedPaths)
		assert.Equal(t, []string{"/new/kowalski.db.migrating"}, f.database.replaced)
		assert.Equal(t, 1, f.removedStaging)
		assert.Equal(t, []string{"/new/inbox"}, f.fromInbox.copiedTo)
		require.Len(t, f.configRepo.saved, 1)
		assert.Equal(t, &model.Config{LLMCLI: model.LLMCLIAgy, UserOpenID: "ou_user", NotesDir: "/new/notes", ObsidianVault: "notes", DashboardPort: 9000}, f.configRepo.saved[0])
		assert.Equal(t, 1, f.notes.inits)
		assert.Zero(t, f.purger.purges)
		assert.Equal(t, &model.HomeCounts{Directions: 3, Messages: 40, PendingItems: 2}, report.Counts)
		assert.Equal(t, "/new/notes", report.NotesDir)
		assert.Equal(t, "notes", report.ObsidianVault)
		assert.Equal(t, []string{
			"copy kowalski.db of /old and bring its tables up to date",
			"copy the inbox of /old",
			"write config.json",
			"create the notes vault /new/notes with its git repository",
		}, report.Steps)
	})
	t.Run("when the home has data and Force is set, deletes the home before it copies", func(t *testing.T) {
		f := newMigrateFixture()
		f.database.exists = true
		f.service.HomePurger = &orderedPurger{purge: func() {
			assert.Empty(t, f.fromDatabase.copies)
			f.purger.purges++
		}}

		report, err := f.service.Migrate(ctx, &model.MigrationRequest{Force: true})

		require.NoError(t, err)
		assert.Equal(t, 1, f.purger.purges)
		assert.Len(t, f.database.replaced, 1)
		assert.Equal(t, "delete the Kowalski home /new with everything in it", report.Steps[0])
	})
	t.Run("when DryRun is set, copies the database only to a temporary path to count it and changes nothing in the home", func(t *testing.T) {
		f := newMigrateFixture()

		report, err := f.service.Migrate(ctx, &model.MigrationRequest{DryRun: true})

		require.NoError(t, err)
		assert.Equal(t, []string{"/tmp/kow-migrate/kowalski.db"}, f.fromDatabase.copies)
		assert.Equal(t, 1, f.removedStaging)
		assert.True(t, report.DryRun)
		assert.Equal(t, int64(3), report.Counts.Directions)
		assert.Len(t, report.Steps, 4)
		f.assertNothingChanged(t)
	})
	t.Run("when DryRun and Force are set on a home whose notes vault is inside it, says it would delete the home and create the notes vault again", func(t *testing.T) {
		f := newMigrateFixture()
		f.database.exists = true
		f.notes.missing = false

		report, err := f.service.Migrate(ctx, &model.MigrationRequest{DryRun: true, Force: true})

		require.NoError(t, err)
		assert.Equal(t, "delete the Kowalski home /new with everything in it", report.Steps[0])
		assert.Equal(t, "create the notes vault /new/notes with its git repository", report.Steps[len(report.Steps)-1])
		f.assertNothingChanged(t)
	})
}

type orderedPurger struct {
	purge func()
}

func (p *orderedPurger) Purge() error {
	p.purge()
	return nil
}
