package dal

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

var walFileSuffixes = []string{"-wal", "-shm"}

// DatabaseFile is $KOWALSKI_HOME/kowalski.db.
type DatabaseFile struct {
	Path string
}

func (f *DatabaseFile) Exists() bool {
	_, err := os.Stat(f.Path)
	return err == nil
}

// Create creates the database with its tables, or brings the tables of an existing database up to date.
func (f *DatabaseFile) Create() error {
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(f.Path), err)
	}
	db, err := Open(f.Path)
	if err != nil {
		return err
	}
	return errors.Join(Migrate(db), closeDB(db))
}

// CopyTo writes a copy of the database to path, which must not exist, and brings the copy's tables up to date. It
// reads the database over a read-only connection as one snapshot, so it changes nothing in it and a kow run that
// writes to it meanwhile is not stopped.
func (f *DatabaseFile) CopyTo(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	source, err := OpenReadOnly(f.Path)
	if err != nil {
		return err
	}
	copyErr := source.Exec("VACUUM INTO ?", path).Error
	if err := errors.Join(copyErr, closeDB(source)); err != nil {
		return fmt.Errorf("copy %s to %s: %w", f.Path, path, err)
	}
	return (&DatabaseFile{Path: path}).Create()
}

// Replace moves the database at path here, in place of this database and its WAL files.
func (f *DatabaseFile) Replace(path string) error {
	if err := f.Remove(); err != nil {
		return err
	}
	if err := os.Rename(path, f.Path); err != nil {
		return fmt.Errorf("move %s to %s: %w", path, f.Path, err)
	}
	return nil
}

// Remove deletes the database and its WAL files; a database that does not exist is no error.
func (f *DatabaseFile) Remove() error {
	for _, file := range append([]string{f.Path}, walFiles(f.Path)...) {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", file, err)
		}
	}
	return nil
}

func walFiles(path string) []string {
	files := make([]string, 0, len(walFileSuffixes))
	for _, suffix := range walFileSuffixes {
		files = append(files, path+suffix)
	}
	return files
}
