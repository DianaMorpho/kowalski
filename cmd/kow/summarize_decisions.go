package main

import (
	"github.com/spf13/cobra"
)

var summarizeDecisionsCmd = &cobra.Command{
	Use:   "summarize-decisions",
	Short: "Summarize the pending decision items that have no summary yet, newest first, and store the summaries",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		messageID, err := cmd.Flags().GetString("message")
		if err != nil {
			return err
		}
		limit, err := cmd.Flags().GetInt("limit")
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		if cmd.Flags().Changed("message") {
			summary, err := a.DecisionSummaryFacade.Summarize(cmd.Context(), messageID)
			if err != nil {
				return err
			}
			return printJSON(cmd, summary)
		}
		summaries, err := a.DecisionSummaryFacade.SummarizeNeeded(cmd.Context(), limit)
		if err != nil {
			return err
		}
		return printJSON(cmd, summaries)
	},
}

func init() {
	summarizeDecisionsCmd.Flags().Int("limit", 5, "most messages to summarize")
	summarizeDecisionsCmd.Flags().String("message", "", "summarize only the decision item of the session message with this id")
	addLLMFlags(summarizeDecisionsCmd)
	rootCmd.AddCommand(summarizeDecisionsCmd)
}
