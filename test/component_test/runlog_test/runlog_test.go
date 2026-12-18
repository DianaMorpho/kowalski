package runlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/runlog"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	firstRound  = "14:38:34 newMessages=1 graded=1 newItems=1 pendingItems=9 urgentSent=0 summarized=1 tasksCreated=1 took=31s"
	secondRound = "14:39:07 newMessages=0 graded=failed newItems=skipped took=3.9s"
)

func writeLog(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.log")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

// TestReaderRead covers:
// - when run.log does not exist, returns nil
// - when run.log is empty, returns no round
// - when the newest round printed step errors, returns its line and the errors printed before it
// - when lines follow the newest round, returns them as trailing
// - when run.log is longer than what Read reads, reads only its end and drops the cut line
func TestReaderRead(t *testing.T) {
	t.Run("when run.log does not exist, returns nil", func(t *testing.T) {
		log, err := runlog.Reader{Path: filepath.Join(t.TempDir(), "run.log")}.Read()

		require.NoError(t, err)
		assert.Nil(t, log)
	})
	t.Run("when run.log is empty, returns no round", func(t *testing.T) {
		path := writeLog(t, "")

		log, err := runlog.Reader{Path: path}.Read()

		require.NoError(t, err)
		assert.Equal(t, &model.RunLog{Path: path}, log)
		assert.False(t, log.Healthy())
	})
	t.Run("when the newest round printed step errors, returns its line and the errors printed before it", func(t *testing.T) {
		path := writeLog(t, "sync: old error\n"+firstRound+"\ngrade: llm call timed out after 5m0s\n"+secondRound+"\n")

		log, err := runlog.Reader{Path: path}.Read()

		require.NoError(t, err)
		assert.Equal(t, &model.RunLog{
			Path:            path,
			LastRound:       secondRound,
			LastRoundErrors: []string{"grade: llm call timed out after 5m0s"},
		}, log)
	})
	t.Run("when lines follow the newest round, returns them as trailing", func(t *testing.T) {
		path := writeLog(t, firstRound+"\n\nError: database not found\n")

		log, err := runlog.Reader{Path: path}.Read()

		require.NoError(t, err)
		assert.Equal(t, &model.RunLog{Path: path, LastRound: firstRound, Trailing: []string{"Error: database not found"}}, log)
	})
	t.Run("when run.log is longer than what Read reads, reads only its end and drops the cut line", func(t *testing.T) {
		long := strings.Repeat("x", 70<<10)
		path := writeLog(t, firstRound+"\n"+long+"\n"+secondRound+"\n")

		log, err := runlog.Reader{Path: path}.Read()

		require.NoError(t, err)
		assert.Equal(t, secondRound, log.LastRound)
		assert.Empty(t, log.LastRoundErrors)
	})
}
