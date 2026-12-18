package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var dirClassifyCmd = &cobra.Command{
	Use:   "classify",
	Short: "Propose how to classify the open sessions into directions (writes nothing)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		excludedBotAppIDs, err := cmd.Flags().GetStringSlice("exclude-bot")
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		classification, err := a.ClassifyFacade.Classify(cmd.Context(), excludedBotAppIDs)
		if err != nil {
			return err
		}
		warnUnreachableBots(cmd, classification.UnreachableBotAppIDs)
		return printJSON(cmd, classification)
	},
}

var dirSaveClassificationCmd = &cobra.Command{
	Use:   "save-classification <file>",
	Short: "Create the directions and assign the sessions listed in a classification file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		proposal, err := os.ReadFile(args[0])
		if err != nil {
			return fmt.Errorf("read classification file: %w", err)
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		assignments, err := a.ClassifyFacade.SaveClassification(cmd.Context(), proposal)
		if err != nil {
			return err
		}
		return printJSON(cmd, assignments)
	},
}

func init() {
	addLLMFlags(dirClassifyCmd)
	dirClassifyCmd.Flags().StringSlice("exclude-bot", nil, "skip sessions of this bot app id (repeatable)")
	dirCmd.AddCommand(dirClassifyCmd, dirSaveClassificationCmd)
}
