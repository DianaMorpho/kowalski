package main

import (
	"github.com/spf13/cobra"
)

var sendUrgentDecisionsCmd = &cobra.Command{
	Use:   "send-urgent-decisions",
	Short: "Tell you about each pending decision item whose session raised its hand and whose message came in the last 30 minutes, once per item: as a macOS notification, and also through botmux when urgent_botmux_notify is on",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		report, err := a.DecisionItemFacade.SendUrgentMessages(cmd.Context())
		if report != nil {
			if printErr := printJSON(cmd, report); printErr != nil {
				return printErr
			}
		}
		return err
	},
}

func init() {
	addUserFlag(sendUrgentDecisionsCmd, "your open id in the app of the bot botmux runs; needed only with urgent_botmux_notify")
	addUrgentBotFlag(sendUrgentDecisionsCmd, botFlag, "app id of the bot botmux runs to message you; needed only with urgent_botmux_notify")
	rootCmd.AddCommand(sendUrgentDecisionsCmd)
}
