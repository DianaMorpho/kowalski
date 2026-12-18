package botmux

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const sessionVariablePrefix = "BOTMUX_"

// newCommand runs botmux without the BOTMUX_ variables of the session kow was started from, because botmux takes them as the
// caller's session, and kow run outlives that session.
func newCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "botmux", args...)
	cmd.Env = xslices.Reject(os.Environ(), func(variable string) bool { return strings.HasPrefix(variable, sessionVariablePrefix) })
	return cmd
}
