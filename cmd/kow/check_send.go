package main

import (
	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
)

var checkSendCmd = &cobra.Command{
	Use:   "check-send",
	Short: "Run as a CLI's PreToolUse hook: in a session that Kowalski manages, block each botmux send that does not start with USER_ACTION=decide|review|operate|track|info, telling the session what the values mean, and in the session of a task Kowalski handed to its bot, block each send that mentions you while you are away from the task's thread or asks you to act without --response-kind final",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		runtime, input, err := readHookInput(cmd)
		if err != nil {
			return err
		}
		// Without a home, every session sends as one the user runs.
		home, _ := app.Home()
		check, closeCheck := app.NewSendCheckFacade(cmd.Context(), home)
		defer closeCheck()
		output, err := check.CheckToolCall(cmd.Context(), runtime, input)
		if err != nil {
			return err
		}
		writeHookOutput(cmd, output)
		return nil
	},
}

func init() {
	addRuntimeFlag(checkSendCmd)
	rootCmd.AddCommand(checkSendCmd)
}
