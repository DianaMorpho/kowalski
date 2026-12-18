package main

import (
	"github.com/spf13/cobra"
)

var gradeCmd = &cobra.Command{
	Use:   "grade",
	Short: "Grade session messages by what they need from you (decide, review, operate, track or info) with the rules file, then with the LLM for what the rules left, and store the grades",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		llmLimit, err := cmd.Flags().GetInt("llm-limit")
		if err != nil {
			return err
		}
		a, config, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		report, err := a.GradeFacade.Grade(cmd.Context(), config.UserOpenID, llmLimit)
		if err != nil {
			return err
		}
		return printJSON(cmd, report)
	},
}

func init() {
	addUserFlag(gradeCmd, "open id of the user")
	gradeCmd.Flags().Int("llm-limit", 20, "most messages the LLM grades in one run, newest first; 0 skips LLM grading")
	addLLMFlags(gradeCmd)
	rootCmd.AddCommand(gradeCmd)
}
