package dal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

var inboxKeyRegexp = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type InboxDao struct {
	Dir string
}

// Append writes the messages as lines in one write, so a reader never sees part of them.
func (d *InboxDao) Append(key string, list ...*InboxMessage) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	var lines []byte
	for _, data := range list {
		line, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("encode inbox message: %w", err)
		}
		lines = append(append(lines, line...), '\n')
	}
	if err := os.MkdirAll(d.Dir, 0o700); err != nil {
		return fmt.Errorf("create inbox dir: %w", err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open inbox file: %w", err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock inbox file: %w", err)
	}
	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	if _, err := file.Write(lines); err != nil {
		return fmt.Errorf("append to inbox file: %w", err)
	}
	return nil
}

// ReadFrom returns the messages on the complete lines after offset and the offset after the last of them.
func (d *InboxDao) ReadFrom(key string, offset int64) ([]*InboxMessage, int64, error) {
	path, err := d.path(key)
	if err != nil {
		return nil, offset, err
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []*InboxMessage{}, offset, nil
	}
	if err != nil {
		return nil, offset, fmt.Errorf("open inbox file: %w", err)
	}
	defer file.Close()
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, fmt.Errorf("seek inbox file: %w", err)
	}
	list := []*InboxMessage{}
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return list, offset, nil
		}
		if err != nil {
			return nil, offset, fmt.Errorf("read inbox file: %w", err)
		}
		offset += int64(len(line))
		var data InboxMessage
		if json.Unmarshal(bytes.TrimSpace(line), &data) == nil {
			list = append(list, &data)
		}
	}
}

// CopyTo copies the complete lines of each inbox file to the same file in dir, so the offsets kept in a copy of the
// database read the copy as they read the original, and returns how many files it copied.
func (d *InboxDao) CopyTo(dir string) (int, error) {
	paths, err := filepath.Glob(filepath.Join(d.Dir, "*.jsonl"))
	if err != nil {
		return 0, fmt.Errorf("list inbox files: %w", err)
	}
	if len(paths) == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, fmt.Errorf("create inbox dir: %w", err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("read inbox file: %w", err)
		}
		lines := data[:bytes.LastIndexByte(data, '\n')+1]
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(path)), lines, 0o600); err != nil {
			return 0, fmt.Errorf("write inbox file: %w", err)
		}
	}
	return len(paths), nil
}

func (d *InboxDao) path(key string) (string, error) {
	if !inboxKeyRegexp.MatchString(key) {
		return "", fmt.Errorf("inbox key %q is not a session or message id", key)
	}
	return filepath.Join(d.Dir, key+".jsonl"), nil
}
