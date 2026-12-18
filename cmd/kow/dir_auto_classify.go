package main

import (
	"github.com/spf13/cobra"
)

var dirAutoClassifyCmd = &cobra.Command{
	Use:   "auto-classify",
	Short: "Put each open session in no direction into the existing direction it clearly belongs to; sessions with no new messages since the last try are skipped",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		dryRun, err := cmd.Flags().GetBool("dry-run")
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		classification, err := a.ClassifyFacade.AutoClassify(cmd.Context(), dryRun)
		if err != nil {
			return err
		}
		warnUnreachableBots(cmd, classification.UnreachableBotAppIDs)
		return printJSON(cmd, classification)
	},
}

func init() {
	addLLMFlags(dirAutoClassifyCmd)
	dirAutoClassifyCmd.Flags().Bool("dry-run", false, "print where the sessions would go and write nothing")
	dirCmd.AddCommand(dirAutoClassifyCmd)
}
