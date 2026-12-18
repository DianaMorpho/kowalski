package hookfile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/hookfile"
)

const (
	testHome        = "/data/kow"
	testOtherHome   = "/data/kow-preview"
	testDefaultHome = "/users/test/.kowalski"
	testKowPath     = "/opt/bin/kow"
	testOldKowPath  = "/old/bin/kow"
)

func newCommand() hookfile.KowCommand {
	return hookfile.KowCommand{KowPath: testKowPath, Home: testHome, DefaultHome: testDefaultHome}
}

// oldCommand is the command an older kow of this home wrote, before kow moved.
func oldCommand() hookfile.KowCommand {
	return hookfile.KowCommand{KowPath: testOldKowPath, Home: testHome, DefaultHome: testDefaultHome}
}

func otherHomeCommand() hookfile.KowCommand {
	return hookfile.KowCommand{KowPath: testKowPath, Home: testOtherHome, DefaultHome: testDefaultHome}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}
