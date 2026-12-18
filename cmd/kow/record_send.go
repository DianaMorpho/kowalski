package main

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
)

var recordSendCmd = &cobra.Command{
	Use:   "record-send",
	Short: "Run as a CLI's PostToolUse hook: in a session that Kowalski manages, add the messages a shell call sent with botmux send to Kowalski's inbox, with their USER_ACTION, mentions and --attention, and wake kow run",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		runtime, input, err := readHookInput(cmd)
		if err != nil {
			return err
		}
		home, err := app.Home()
		if err != nil {
			return err
		}
		recorded, err := app.NewInboxFacade(home).RecordSent(cmd.Context(), runtime, input)
		if err != nil || recorded == 0 {
			return err
		}
		if err := wakesignal.Notify(app.WakeSocketPath(home)); err != nil && !errors.Is(err, wakesignal.ErrNotListening) {
			return err
		}
		return nil
	},
}

func init() {
	addRuntimeFlag(recordSendCmd)
	rootCmd.AddCommand(recordSendCmd)
}
