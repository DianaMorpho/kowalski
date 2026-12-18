package main

import (
	"github.com/spf13/cobra"
)

var updateDecisionItemsCmd = &cobra.Command{
	Use:   "update-decision-items",
	Short: "Create a decision item for each new message that needs you to decide, review, operate or track, marked urgent when its session raised its hand, mark pending items handled when you replied or closed when their session closed, and link each pending item to its session",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		report, err := a.DecisionItemFacade.Update(cmd.Context())
		if err != nil {
			return err
		}
		warnUnreachableBots(cmd, report.UnreachableBotAppIDs)
		return printJSON(cmd, report)
	},
}

func init() {
	rootCmd.AddCommand(updateDecisionItemsCmd)
}
