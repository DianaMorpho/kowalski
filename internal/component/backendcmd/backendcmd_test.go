package backendcmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func TestRunnerStatusAndSwitch(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "switch.sh")
	body := `#!/bin/sh
input=$(cat)
case "$input" in
  *'"action":"status"'*)
    printf '%s\n' '{"active":"alpha","daemon":"cli-a","deputy":"cli-b","note":"ready","profiles":[{"id":"alpha","label":"Alpha","description":"First"},{"id":"beta","label":"Beta","description":"Second"}]}'
    ;;
  *'"action":"switch"'*'"profile":"beta"'*)
    printf '%s\n' '{"ok":true,"active":"beta","restarting":true,"message":"switched to beta"}'
    ;;
  *)
    echo "unexpected input: $input" >&2
    exit 1
    ;;
esac
`
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	runner := New(script)
	status, err := runner.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.Active != "alpha" || status.Daemon != "cli-a" || status.Deputy != "cli-b" || len(status.Profiles) != 2 {
		t.Fatalf("unexpected status: %+v", status)
	}
	result, err := runner.Switch(context.Background(), "beta")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !result.OK || result.Active != "beta" || !result.Restarting || result.Message != "switched to beta" {
		t.Fatalf("unexpected switch result: %+v", result)
	}
	if _, err := runner.Switch(context.Background(), "unknown"); !errors.Is(err, model.ErrBackendSwitchFailed) {
		t.Fatalf("expected ErrBackendSwitchFailed, got %v", err)
	}
}
