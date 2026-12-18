package runlog

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const tailBytes = 64 << 10

// roundRegexp matches the line kow run prints at the end of each round: the time it started, the counts of each step,
// and how long it took.
var roundRegexp = regexp.MustCompile(`^\d{2}:\d{2}:\d{2} .*\btook=\S+$`)

// Reader reads run.log, where the service writes what kow run prints.
type Reader struct {
	Path string
}

// Read reads the end of run.log; it returns nil when kow run has not written it yet.
func (r Reader) Read() (*model.RunLog, error) {
	file, err := os.Open(r.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", r.Path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", r.Path, err)
	}
	offset := max(0, info.Size()-tailBytes)
	data, err := io.ReadAll(io.NewSectionReader(file, offset, info.Size()-offset))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", r.Path, err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if offset > 0 {
		lines = lines[1:]
	}
	return parse(r.Path, lines), nil
}

// parse takes the lines before a round's summary line as that round's step errors, which kow run prints first.
func parse(path string, lines []string) *model.RunLog {
	log := &model.RunLog{Path: path}
	var pending []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if roundRegexp.MatchString(line) {
			log.LastRound, log.LastRoundErrors, pending = line, pending, nil
			continue
		}
		pending = append(pending, line)
	}
	log.Trailing = pending
	return log
}
