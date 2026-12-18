package hostcli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// Finder finds a command the way the user's shell finds it outside any botmux session: in the directories of PATH other
// than the one a botmux session puts first, then in the directories installers put commands in without adding to PATH.
type Finder struct {
	Dirs []string
}

func NewFinder(pathList, sessionBinDir string, fallbackDirs ...string) Finder {
	dirs := xslices.Reject(filepath.SplitList(pathList), func(dir string) bool { return dir == "" || dir == sessionBinDir })
	return Finder{Dirs: xslices.Uniq(append(dirs, fallbackDirs...))}
}

// Find looks a name up in the directories, and takes a path, such as an executable the user configured, as it is.
func (f Finder) Find(name string) (string, bool) {
	if strings.ContainsRune(name, filepath.Separator) {
		if isExecutable(name) {
			return name, true
		}
		return "", false
	}
	for _, dir := range f.Dirs {
		if path := filepath.Join(dir, name); isExecutable(path) {
			return path, true
		}
	}
	return "", false
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// PathList is the PATH under which a process finds the same commands.
func (f Finder) PathList() string {
	return strings.Join(f.Dirs, string(os.PathListSeparator))
}
