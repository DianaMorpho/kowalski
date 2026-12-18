// Package localnotes keeps the direction notes as Markdown files in a local Obsidian vault that is a git repository,
// so every write Kowalski makes, and every edit the user makes by hand, stays in the history.
package localnotes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/renameio/v2"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	DirectionsDir = "directions"
	KnowledgeDir  = "knowledge"
	ArchiveDir    = "archive"
	IndexFile     = "INDEX.md"

	kowalskiName   = "Kowalski"
	kowalskiEmail  = "kowalski@localhost"
	manualName     = "Manual edit"
	manualEmail    = "manual-edit@localhost"
	gitignoreFile  = ".gitignore"
	gitignoreText  = ".obsidian/workspace*.json\n.obsidian/cache\n.trash/\n.DS_Store\n"
	logFieldSep    = "\x1f"
	initialMessage = "Set up the Kowalski notes vault"
	indexMessage   = "Update INDEX.md"
)

var (
	ErrGitFailed = errors.New("git failed")
	commitRegexp = regexp.MustCompile(`^[0-9a-f]{4,64}$`)
)

// RunGitFunc runs git with the args in dir and returns its stdout.
type RunGitFunc func(ctx context.Context, dir string, args ...string) ([]byte, error)

type Store struct {
	Dir    string
	RunGit RunGitFunc
	Now    func() time.Time
}

func NewStore(dir string) *Store {
	return &Store{Dir: dir, RunGit: runGit, Now: time.Now}
}

func (s *Store) Initialized() bool {
	for _, path := range []string{filepath.Join(s.Dir, ".git"), filepath.Join(s.Dir, DirectionsDir), filepath.Join(s.Dir, IndexFile)} {
		if _, err := os.Stat(path); err != nil {
			return false
		}
	}
	return true
}

// Init makes the folder a vault with directions/, knowledge/, archive/, INDEX.md and a git repository, keeping what is
// already there; running it again changes nothing.
func (s *Store) Init(ctx context.Context) error {
	for _, dir := range []string{DirectionsDir, KnowledgeDir, ArchiveDir} {
		if err := os.MkdirAll(filepath.Join(s.Dir, dir), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Join(s.Dir, dir), err)
		}
	}
	created := map[string]string{
		IndexFile:     model.RenderNotesIndex(nil, s.Now()),
		gitignoreFile: gitignoreText,
	}
	for name, text := range created {
		path := filepath.Join(s.Dir, name)
		if _, err := os.Stat(path); err == nil {
			delete(created, name)
			continue
		}
		if err := renameio.WriteFile(path, []byte(text), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		if _, err := s.git(ctx, "init", "--quiet"); err != nil {
			return err
		}
	}
	if len(created) == 0 {
		return nil
	}
	return s.commitAs(ctx, kowalskiName, kowalskiEmail, initialMessage, IndexFile, gitignoreFile)
}

func (s *Store) Root() string {
	return s.Dir
}

func (s *Store) Path(slug string) string {
	return filepath.Join(s.Dir, s.relPath(slug))
}

func (s *Store) relPath(slug string) string {
	return filepath.Join(DirectionsDir, slug+".md")
}

func (s *Store) Exists(slug string) bool {
	_, err := os.Stat(s.Path(slug))
	return err == nil
}

// Read returns model.ErrNotFound when the direction has no notes file.
func (s *Store) Read(ctx context.Context, slug string) (*model.NoteFile, error) {
	data, err := os.ReadFile(s.Path(slug))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("notes file %s: %w", s.Path(slug), model.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.Path(slug), err)
	}
	return model.ParseNoteFile(string(data)), nil
}

// Write returns model.ErrNoteChanged when the file is no longer as it was read at file.Revision. Otherwise it commits
// the user's own changes to the file first, so the history keeps them apart, then writes the file and commits it as
// Kowalski.
func (s *Store) Write(ctx context.Context, slug string, file *model.NoteFile, message string) error {
	if err := s.Init(ctx); err != nil {
		return err
	}
	path := s.Path(slug)
	current, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if file.Revision != "" {
			return fmt.Errorf("notes file %s was removed: %w", path, model.ErrNoteChanged)
		}
	case err != nil:
		return fmt.Errorf("read %s: %w", path, err)
	case model.NoteRevision(string(current)) != file.Revision:
		return fmt.Errorf("notes file %s: %w", path, model.ErrNoteChanged)
	}
	if err := s.commitManualEdits(ctx, slug); err != nil {
		return err
	}
	if err := renameio.WriteFile(path, []byte(file.Text()), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return s.commitAs(ctx, kowalskiName, kowalskiEmail, message, s.relPath(slug))
}

func (s *Store) commitManualEdits(ctx context.Context, slug string) error {
	status, err := s.git(ctx, "status", "--porcelain", "--", s.relPath(slug))
	if err != nil || len(bytes.TrimSpace(status)) == 0 {
		return err
	}
	return s.commitAs(ctx, manualName, manualEmail, "Manual edit of "+slug, s.relPath(slug))
}

// Archive moves the notes file of a removed direction to archive/, so its history stays and its link stops showing.
func (s *Store) Archive(ctx context.Context, slug string) error {
	if !s.Exists(slug) {
		return nil
	}
	if err := s.commitManualEdits(ctx, slug); err != nil {
		return err
	}
	archived := filepath.Join(ArchiveDir, slug+".md")
	if err := os.Rename(s.Path(slug), filepath.Join(s.Dir, archived)); err != nil {
		return fmt.Errorf("archive %s: %w", s.Path(slug), err)
	}
	return s.commitAs(ctx, kowalskiName, kowalskiEmail, "Archive "+slug, s.relPath(slug), archived)
}

// WriteIndex writes INDEX.md and commits it when it changed.
func (s *Store) WriteIndex(ctx context.Context, text string) error {
	if err := s.Init(ctx); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, IndexFile)
	if err := renameio.WriteFile(path, []byte(text), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return s.commitAs(ctx, kowalskiName, kowalskiEmail, indexMessage, IndexFile)
}

// ManualDiff returns the changes the user made to the notes file since Kowalski last wrote it, both the ones committed
// since and the ones not committed yet; it is empty when there are none or Kowalski never wrote the file.
func (s *Store) ManualDiff(ctx context.Context, slug string) (string, error) {
	last, err := s.git(ctx, "log", "-1", "--format=%H", "--author="+kowalskiEmail, "--", s.relPath(slug))
	if err != nil || len(bytes.TrimSpace(last)) == 0 {
		return "", err
	}
	diff, err := s.git(ctx, "diff", "--no-color", "--no-ext-diff", strings.TrimSpace(string(last)), "--", s.relPath(slug))
	return string(diff), err
}

// ListHistory returns the newest commits that changed the notes file, newest first.
func (s *Store) ListHistory(ctx context.Context, slug string, limit int) ([]*model.NoteCommit, error) {
	format := strings.Join([]string{"%H", "%an", "%ae", "%aI", "%s"}, logFieldSep)
	output, err := s.git(ctx, "log", fmt.Sprintf("-n%d", max(limit, 1)), "--format="+format, "--", s.relPath(slug))
	if err != nil {
		return nil, err
	}
	lines := xslices.Filter(strings.Split(string(output), "\n"), func(line string) bool { return line != "" })
	return xslices.FilterMap(lines, func(line string) (*model.NoteCommit, bool) {
		fields := strings.Split(line, logFieldSep)
		if len(fields) != 5 {
			return nil, false
		}
		at, _ := time.Parse(time.RFC3339, fields[3])
		return &model.NoteCommit{Hash: fields[0], Author: fields[1], At: at, Subject: fields[4], ByKowalski: fields[2] == kowalskiEmail}, true
	}), nil
}

// ShowDiff returns what the commit changed in the notes file.
func (s *Store) ShowDiff(ctx context.Context, slug, hash string) (string, error) {
	if !commitRegexp.MatchString(hash) {
		return "", fmt.Errorf("commit %q: %w", hash, model.ErrNotFound)
	}
	output, err := s.git(ctx, "show", "--no-color", "--no-ext-diff", "--format=%H %an %aI%n%s%n", hash, "--", s.relPath(slug))
	return string(output), err
}

func (s *Store) commitAs(ctx context.Context, name, email, message string, paths ...string) error {
	if _, err := s.git(ctx, append([]string{"add", "--all", "--"}, paths...)...); err != nil {
		return err
	}
	staged, err := s.git(ctx, append([]string{"diff", "--cached", "--name-only", "--"}, paths...)...)
	if err != nil || len(bytes.TrimSpace(staged)) == 0 {
		return err
	}
	_, err = s.git(ctx, append([]string{
		"-c", "user.name=" + name, "-c", "user.email=" + email,
		"commit", "--quiet", "--no-verify", "-m", message, "--",
	}, paths...)...)
	return err
}

func (s *Store) git(ctx context.Context, args ...string) ([]byte, error) {
	run := s.RunGit
	if run == nil {
		run = runGit
	}
	base := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "core.quotepath=false"}
	return run(ctx, s.Dir, append(base, args...)...)
}

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: git %s: %v: %s", ErrGitFailed, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}
