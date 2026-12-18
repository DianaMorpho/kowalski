package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

const runtimeFlag = "runtime"

func addRuntimeFlag(cmd *cobra.Command) {
	cmd.Flags().String(runtimeFlag, facade.RuntimeClaude, "CLI that runs this hook: claude, codex, antigravity or cursor")
}

func readHookInput(cmd *cobra.Command) (string, []byte, error) {
	runtime, err := cmd.Flags().GetString(runtimeFlag)
	if err != nil {
		return "", nil, err
	}
	input, err := io.ReadAll(cmd.InOrStdin())
	if err != nil {
		return "", nil, fmt.Errorf("read hook input: %w", err)
	}
	return runtime, input, nil
}

func writeHookOutput(cmd *cobra.Command, output *facade.HookOutput) {
	fmt.Fprint(cmd.OutOrStdout(), output.Stdout)
	fmt.Fprint(cmd.ErrOrStderr(), output.Stderr)
	if output.ExitCode != 0 {
		os.Exit(output.ExitCode)
	}
}
