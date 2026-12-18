package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeConfigRepo struct {
	stored  *model.Config
	getErr  error
	saveErr error
	saved   []*model.Config
}

func (r *fakeConfigRepo) Get(ctx context.Context) (*model.Config, error) {
	if r.getErr != nil {
		return nil, r.getErr
	}
	if r.stored == nil {
		return nil, nil
	}
	stored := *r.stored
	return &stored, nil
}

func (r *fakeConfigRepo) Save(ctx context.Context, config *model.Config) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	saved := *config
	r.saved = append(r.saved, &saved)
	r.stored = &saved
	return nil
}

type fakeEnvConfigReader struct {
	config *model.Config
	err    error
}

func (r *fakeEnvConfigReader) Read() (*model.Config, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.config == nil {
		return &model.Config{}, nil
	}
	return r.config, nil
}

type fakeBinaryFinder struct {
	paths map[string]string
}

func (f *fakeBinaryFinder) Find(name string) (string, bool) {
	path, ok := f.paths[name]
	return path, ok
}

// fakeHookFile holds the state of one CLI's hook file; Write makes it current and Remove empties it.
type fakeHookFile struct {
	target    model.HookTarget
	state     model.HookFileState
	readErr   error
	writeErr  error
	removeErr error
	writes    [][]*model.HookSpec
	removes   int
}

func (f *fakeHookFile) Target() model.HookTarget {
	return f.target
}

func (f *fakeHookFile) Read(specs []*model.HookSpec) (*model.HookFileState, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	state := f.state
	return &state, nil
}

func (f *fakeHookFile) Write(specs []*model.HookSpec) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.writes = append(f.writes, specs)
	f.state.Current, f.state.Count = true, len(specs)
	return nil
}

func (f *fakeHookFile) Remove() (int, error) {
	f.removes++
	if f.removeErr != nil {
		return 0, f.removeErr
	}
	removed := f.state.Count
	f.state.Current, f.state.Count = false, 0
	return removed, nil
}

// fakeDaemon holds the state of the kow run service; Install loads it and starts kow run, and Remove takes it away.
type fakeDaemon struct {
	status    model.DaemonStatus
	statusErr error
	installs  int
	restarts  int
	removes   int
	removeErr error
}

func (d *fakeDaemon) Status(ctx context.Context) (*model.DaemonStatus, error) {
	if d.statusErr != nil {
		return nil, d.statusErr
	}
	status := d.status
	return &status, nil
}

func (d *fakeDaemon) Install(ctx context.Context) error {
	d.installs++
	d.status.Current, d.status.Loaded, d.status.PID = true, true, 4242
	return nil
}

func (d *fakeDaemon) Restart(ctx context.Context) error {
	d.restarts++
	return nil
}

func (d *fakeDaemon) Remove(ctx context.Context) (bool, error) {
	d.removes++
	if d.removeErr != nil {
		return false, d.removeErr
	}
	had := d.status.Current || d.status.Loaded
	d.status = model.DaemonStatus{Label: d.status.Label, Path: d.status.Path}
	return had, nil
}

type fakeDatabase struct {
	exists  bool
	creates int
}

func (d *fakeDatabase) Exists() bool {
	return d.exists
}

func (d *fakeDatabase) Create() error {
	d.creates++
	d.exists = true
	return nil
}

type fakeRunLogReader struct {
	log *model.RunLog
	err error
}

func (r *fakeRunLogReader) Read() (*model.RunLog, error) {
	return r.log, r.err
}

type fakeHomePurger struct {
	purges int
	err    error
}

func (p *fakeHomePurger) Purge() error {
	p.purges++
	return p.err
}
