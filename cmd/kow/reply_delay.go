package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var replyDelayCmd = &cobra.Command{
	Use:   "reply-delay",
	Short: "Print how long the human took to reply after a session's final message, grouped by how long they had been away, as JSON",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		since, err := cmd.Flags().GetDuration("since")
		if err != nil {
			return err
		}
		excludedBotAppIDs, err := cmd.Flags().GetStringArray("exclude-bot")
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.ReplyDelayFacade.Summarize(cmd.Context(), since, excludedBotAppIDs)
		if err != nil {
			return err
		}
		warnUnreachableBots(cmd, view.UnreachableBotAppIDs)
		if len(view.UnreadableSessionIDs) > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "sessions skipped, transcript cannot be opened: %s\n", strings.Join(view.UnreadableSessionIDs, ", "))
		}
		return printJSON(cmd, view)
	},
}

func init() {
	replyDelayCmd.Flags().Duration("since", 168*time.Hour, "only count handovers within this long before now")
	replyDelayCmd.Flags().StringArray("exclude-bot", nil, "skip sessions of this bot app id (repeatable)")
	rootCmd.AddCommand(replyDelayCmd)
}
