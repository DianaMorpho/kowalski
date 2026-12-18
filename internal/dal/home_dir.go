package dal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrNotKowalskiHome = errors.New("directory is not a Kowalski home")

// HomeDir is $KOWALSKI_HOME, which holds config.json, kowalski.db and what kow run writes.
type HomeDir struct {
	Path string
	// Markers are the files of which a Kowalski home has at least one.
	Markers []string
}

// Purge deletes the home with everything in it; it refuses a directory that has none of the markers, so a mistyped
// KOWALSKI_HOME cannot delete another directory.
func (d *HomeDir) Purge() error {
	if _, err := os.Stat(d.Path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	hasMarker := false
	for _, marker := range d.Markers {
		if _, err := os.Stat(filepath.Join(d.Path, marker)); err == nil {
			hasMarker = true
		}
	}
	if !hasMarker {
		return fmt.Errorf("%w: %s has none of %v", ErrNotKowalskiHome, d.Path, d.Markers)
	}
	if err := os.RemoveAll(d.Path); err != nil {
		return fmt.Errorf("remove %s: %w", d.Path, err)
	}
	return nil
}
