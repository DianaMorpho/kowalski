package main

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
)

var recordReceivedCmd = &cobra.Command{
	Use:   "record-received",
	Short: "Read a botmux topic.new or thread.reply hook event from stdin and add the message to Kowalski's inbox, where kow sync picks it up for sessions that are not Claude Code; a botmux hook calls this",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		input, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return fmt.Errorf("read hook event: %w", err)
		}
		home, err := app.Home()
		if err != nil {
			return err
		}
		return app.NewInboxFacade(home).RecordReceived(cmd.Context(), input)
	},
}

func init() {
	rootCmd.AddCommand(recordReceivedCmd)
}
