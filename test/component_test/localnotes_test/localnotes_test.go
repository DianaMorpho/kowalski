package localnotes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/localnotes"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func newStore(t *testing.T) *localnotes.Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	store := localnotes.NewStore(filepath.Join(t.TempDir(), "vault"))
	require.NoError(t, store.Init(context.Background()))
	return store
}

func gitLog(t *testing.T, store *localnotes.Store) []string {
	t.Helper()
	output, err := exec.Command("git", "-C", store.Dir, "log", "--format=%an|%s").Output()
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(output)), "\n")
}

func writeNote(t *testing.T, store *localnotes.Store, slug, body string) {
	t.Helper()
	revision := ""
	if current, err := store.Read(context.Background(), slug); err == nil {
		revision = current.Revision
	}
	file := &model.NoteFile{DirectionID: 1, Direction: slug, Body: body, Revision: revision}
	require.NoError(t, store.Write(context.Background(), slug, file, "Update "+slug))
}

// TestStoreInit covers:
// - when the folder is new, makes the vault folders, INDEX.md and a git repository with one commit by Kowalski
// - when run again, changes nothing and adds no commit
// - when the folder already holds the user's files, keeps them
func TestStoreInit(t *testing.T) {
	ctx := context.Background()
	t.Run("when the folder is new, makes the vault folders, INDEX.md and a git repository with one commit by Kowalski", func(t *testing.T) {
		store := newStore(t)

		for _, dir := range []string{"directions", "knowledge", "archive", ".git"} {
			assert.DirExists(t, filepath.Join(store.Dir, dir))
		}
		assert.FileExists(t, filepath.Join(store.Dir, "INDEX.md"))
		assert.True(t, store.Initialized())
		assert.Equal(t, []string{"Kowalski|Set up the Kowalski notes vault"}, gitLog(t, store))
	})
	t.Run("when run again, changes nothing and adds no commit", func(t *testing.T) {
		store := newStore(t)

		require.NoError(t, store.Init(ctx))

		assert.Len(t, gitLog(t, store), 1)
	})
	t.Run("when the folder already holds the user's files, keeps them", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "vault")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "INDEX.md"), []byte("mine"), 0o644))
		store := localnotes.NewStore(dir)

		require.NoError(t, store.Init(ctx))

		data, err := os.ReadFile(filepath.Join(dir, "INDEX.md"))
		require.NoError(t, err)
		assert.Equal(t, "mine", string(data))
	})
}

// TestStoreWrite covers:
// - when the file is new, writes it with its frontmatter and commits it as Kowalski
// - when the file changed after it was read, returns ErrNoteChanged and keeps the file
// - when the user edited the file by hand, commits the edit apart before Kowalski's write
// - when the file is the same as before, adds no commit
func TestStoreWrite(t *testing.T) {
	ctx := context.Background()
	t.Run("when the file is new, writes it with its frontmatter and commits it as Kowalski", func(t *testing.T) {
		store := newStore(t)

		writeNote(t, store, "proj", "# proj\n\n正文")

		file, err := store.Read(ctx, "proj")
		require.NoError(t, err)
		assert.Equal(t, "proj", file.Direction)
		assert.Equal(t, "# proj\n\n正文\n", file.Body)
		assert.Equal(t, "Kowalski|Update proj", gitLog(t, store)[0])
	})
	t.Run("when the file changed after it was read, returns ErrNoteChanged and keeps the file", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj")
		stale, err := store.Read(ctx, "proj")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(store.Path("proj"), []byte("# user"), 0o644))

		err = store.Write(ctx, "proj", stale, "Update proj")

		assert.ErrorIs(t, err, model.ErrNoteChanged)
		data, _ := os.ReadFile(store.Path("proj"))
		assert.Equal(t, "# user", string(data))
	})
	t.Run("when the user edited the file by hand, commits the edit apart before Kowalski's write", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj")
		require.NoError(t, os.WriteFile(store.Path("proj"), []byte("# proj\n\n用户加的\n"), 0o644))

		writeNote(t, store, "proj", "# proj\n\n合并后")

		assert.Equal(t, []string{"Kowalski|Update proj", "Manual edit|Manual edit of proj", "Kowalski|Update proj"}, gitLog(t, store)[:3])
	})
	t.Run("when the file is the same as before, adds no commit", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj")
		before := len(gitLog(t, store))

		writeNote(t, store, "proj", "# proj")

		assert.Len(t, gitLog(t, store), before)
	})
}

// TestStoreRead covers:
// - when the direction has no notes file, returns ErrNotFound
func TestStoreRead(t *testing.T) {
	t.Run("when the direction has no notes file, returns ErrNotFound", func(t *testing.T) {
		store := newStore(t)

		_, err := store.Read(context.Background(), "missing")

		assert.ErrorIs(t, err, model.ErrNotFound)
		assert.False(t, store.Exists("missing"))
	})
}

// TestStoreManualDiff covers:
// - when Kowalski never wrote the file, returns nothing
// - when the user changed the file since Kowalski's last write, uncommitted or committed, returns the diff
// - when the user changed nothing since Kowalski's last write, returns nothing
func TestStoreManualDiff(t *testing.T) {
	ctx := context.Background()
	t.Run("when Kowalski never wrote the file, returns nothing", func(t *testing.T) {
		store := newStore(t)
		require.NoError(t, os.WriteFile(store.Path("proj"), []byte("# mine"), 0o644))

		diff, err := store.ManualDiff(ctx, "proj")

		require.NoError(t, err)
		assert.Empty(t, diff)
	})
	t.Run("when the user changed the file since Kowalski's last write, uncommitted or committed, returns the diff", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj\n\n旧行")
		file, err := store.Read(ctx, "proj")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(store.Path("proj"), []byte(strings.Replace(file.Text(), "旧行", "新行", 1)), 0o644))
		uncommitted, err := store.ManualDiff(ctx, "proj")
		require.NoError(t, err)
		require.NoError(t, exec.Command("git", "-C", store.Dir, "-c", "user.name=me", "-c", "user.email=me@x", "commit", "-qam", "mine").Run())

		committed, err := store.ManualDiff(ctx, "proj")

		require.NoError(t, err)
		for _, diff := range []string{uncommitted, committed} {
			assert.Contains(t, diff, "-旧行")
			assert.Contains(t, diff, "+新行")
		}
	})
	t.Run("when the user changed nothing since Kowalski's last write, returns nothing", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj")

		diff, err := store.ManualDiff(ctx, "proj")

		require.NoError(t, err)
		assert.Empty(t, diff)
	})
}

// TestStoreHistory covers:
// - when the file has commits, lists them newest first and tells Kowalski's apart
// - when asked for a commit, returns what it changed in the file
// - when the commit is not a hash, returns ErrNotFound without running git
func TestStoreHistory(t *testing.T) {
	ctx := context.Background()
	t.Run("when the file has commits, lists them newest first and tells Kowalski's apart", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj")
		require.NoError(t, os.WriteFile(store.Path("proj"), []byte("# hand"), 0o644))
		writeNote(t, store, "proj", "# proj 2")

		commits, err := store.ListHistory(ctx, "proj", 10)

		require.NoError(t, err)
		require.Len(t, commits, 3)
		assert.True(t, commits[0].ByKowalski)
		assert.False(t, commits[1].ByKowalski)
		assert.Equal(t, "Manual edit of proj", commits[1].Subject)
		assert.False(t, commits[0].At.IsZero())
	})
	t.Run("when asked for a commit, returns what it changed in the file", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj\n\n第一版")
		commits, err := store.ListHistory(ctx, "proj", 1)
		require.NoError(t, err)

		diff, err := store.ShowDiff(ctx, "proj", commits[0].Hash)

		require.NoError(t, err)
		assert.Contains(t, diff, "+第一版")
	})
	t.Run("when the commit is not a hash, returns ErrNotFound without running git", func(t *testing.T) {
		store := newStore(t)

		_, err := store.ShowDiff(ctx, "proj", "--output=/tmp/x")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestStoreArchiveAndIndex covers:
// - when a direction's notes are archived, moves the file to archive/ in one commit
// - when INDEX.md is written, commits it only when it changed
func TestStoreArchiveAndIndex(t *testing.T) {
	ctx := context.Background()
	t.Run("when a direction's notes are archived, moves the file to archive/ in one commit", func(t *testing.T) {
		store := newStore(t)
		writeNote(t, store, "proj", "# proj")

		require.NoError(t, store.Archive(ctx, "proj"))

		assert.False(t, store.Exists("proj"))
		assert.FileExists(t, filepath.Join(store.Dir, "archive", "proj.md"))
		assert.Equal(t, "Kowalski|Archive proj", gitLog(t, store)[0])
		status, err := exec.Command("git", "-C", store.Dir, "status", "--porcelain").Output()
		require.NoError(t, err)
		assert.Empty(t, strings.TrimSpace(string(status)))
	})
	t.Run("when INDEX.md is written, commits it only when it changed", func(t *testing.T) {
		store := newStore(t)

		require.NoError(t, store.WriteIndex(ctx, "# index\n"))
		require.NoError(t, store.WriteIndex(ctx, "# index\n"))

		assert.Equal(t, []string{"Kowalski|Update INDEX.md", "Kowalski|Set up the Kowalski notes vault"}, gitLog(t, store))
	})
}
