package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
)

var taskRoleCmd = &cobra.Command{
	Use:   "role",
	Short: "Print the instructions that make a botmux bot Kowalski's deputy, which hands your tasks to other bots with kow task and alone mentions you about them; kow session-rules gives them to the session of kowalski_bot_app_id, with the Kowalski home and the kow it runs, wherever the session starts (see docs/kowalski-bot-role.md)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Fprint(cmd.OutOrStdout(), app.DeputyRole())
		return nil
	},
}

func init() {
	taskCmd.AddCommand(taskRoleCmd)
}
