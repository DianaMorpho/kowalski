package main

import (
	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
)

var sessionRulesCmd = &cobra.Command{
	Use:   "session-rules",
	Short: "Run as a CLI's SessionStart hook, or Antigravity's PreInvocation hook: give a session that Kowalski manages the rules Kowalski asks of it, also after the session is compacted or resumed, with the rule that only Kowalski mentions the user on top for a session that runs a task Kowalski handed to its bot, give the Kowalski bot's session, wherever it starts, the deputy's instructions instead, and print nothing for any other session",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		runtime, input, err := readHookInput(cmd)
		if err != nil {
			return err
		}
		// Without a home, the session gets the rules of a session the user runs.
		home, _ := app.Home()
		rules, closeRules := app.NewSessionRulesFacade(cmd.Context(), home)
		defer closeRules()
		output, err := rules.GiveRules(cmd.Context(), runtime, input)
		if err != nil {
			return err
		}
		writeHookOutput(cmd, output)
		return nil
	},
}

func init() {
	addRuntimeFlag(sessionRulesCmd)
	rootCmd.AddCommand(sessionRulesCmd)
}
