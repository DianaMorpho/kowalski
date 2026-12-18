package hostcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/hostcli"
)

func writeExecutable(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"), mode))
	return path
}

func pathList(dirs ...string) string {
	return strings.Join(dirs, string(os.PathListSeparator))
}

// TestFinderFind covers:
// - when the command is in two PATH directories, returns the one in the first
// - when the command is only in the botmux session's directory, does not find it
// - when the command is in no PATH directory but in a fallback directory, returns that one
// - when the file is not executable or is a directory, does not find it
// - when the name is a path, such as an executable the user configured, takes it as it is, and does not find it when it is not executable
func TestFinderFind(t *testing.T) {
	t.Run("when the command is in two PATH directories, returns the one in the first", func(t *testing.T) {
		first, second := t.TempDir(), t.TempDir()
		want := writeExecutable(t, first, "botmux", 0o755)
		writeExecutable(t, second, "botmux", 0o755)

		path, ok := hostcli.NewFinder(pathList(first, second), "").Find("botmux")

		assert.True(t, ok)
		assert.Equal(t, want, path)
	})
	t.Run("when the command is only in the botmux session's directory, does not find it", func(t *testing.T) {
		session, host := t.TempDir(), t.TempDir()
		writeExecutable(t, session, "botmux", 0o755)
		want := writeExecutable(t, host, "botmux", 0o755)
		finder := hostcli.NewFinder(pathList(session, host), session)

		path, ok := finder.Find("botmux")
		_, onlyInSession := hostcli.NewFinder(pathList(session), session).Find("botmux")

		assert.True(t, ok)
		assert.Equal(t, want, path)
		assert.False(t, onlyInSession)
	})
	t.Run("when the command is in no PATH directory but in a fallback directory, returns that one", func(t *testing.T) {
		fallback := t.TempDir()
		want := writeExecutable(t, fallback, "agy", 0o755)

		path, ok := hostcli.NewFinder(pathList(t.TempDir()), "", fallback).Find("agy")

		assert.True(t, ok)
		assert.Equal(t, want, path)
	})
	t.Run("when the file is not executable or is a directory, does not find it", func(t *testing.T) {
		dir := t.TempDir()
		writeExecutable(t, dir, "botmux", 0o644)
		require.NoError(t, os.Mkdir(filepath.Join(dir, "codex"), 0o755))
		finder := hostcli.NewFinder(pathList(dir), "")

		_, foundBotmux := finder.Find("botmux")
		_, foundCodex := finder.Find("codex")

		assert.False(t, foundBotmux)
		assert.False(t, foundCodex)
	})
	t.Run("when the name is a path, such as an executable the user configured, takes it as it is, and does not find it when it is not executable", func(t *testing.T) {
		dir, onPath := t.TempDir(), t.TempDir()
		wrapper := writeExecutable(t, dir, "cursor-wrapper", 0o755)
		plain := writeExecutable(t, dir, "notes.txt", 0o644)
		writeExecutable(t, onPath, "cursor-wrapper", 0o755)
		finder := hostcli.NewFinder(pathList(onPath), "")

		path, ok := finder.Find(wrapper)
		_, foundPlain := finder.Find(plain)
		_, foundMissing := finder.Find(filepath.Join(dir, "missing"))

		assert.True(t, ok)
		assert.Equal(t, wrapper, path)
		assert.False(t, foundPlain)
		assert.False(t, foundMissing)
	})
}

// TestFinderPathList covers:
// - when PATH has the session's directory, empty entries and fallbacks it already has, leaves them out and keeps the order
func TestFinderPathList(t *testing.T) {
	t.Run("when PATH has the session's directory, empty entries and fallbacks it already has, leaves them out and keeps the order", func(t *testing.T) {
		finder := hostcli.NewFinder(pathList("/session/bin", "/opt/bin", "", "/usr/bin", "/opt/bin"), "/session/bin", "/home/.local/bin", "/usr/bin")

		assert.Equal(t, pathList("/opt/bin", "/usr/bin", "/home/.local/bin"), finder.PathList())
	})
}
