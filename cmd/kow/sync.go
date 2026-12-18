package main

import (
	"github.com/spf13/cobra"
)

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Copy the new messages in open sessions' transcripts into the local store",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		excludedBotAppIDs, err := cmd.Flags().GetStringArray("exclude-bot")
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		report, err := a.MessageFacade.Sync(cmd.Context(), excludedBotAppIDs)
		if err != nil {
			return err
		}
		return printJSON(cmd, report)
	},
}

func init() {
	syncCmd.Flags().StringArray("exclude-bot", nil, "bot app id whose sessions are not synced")
	rootCmd.AddCommand(syncCmd)
}
