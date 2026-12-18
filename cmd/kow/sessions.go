package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

var sessionsCmd = &cobra.Command{
	Use:   "sessions",
	Short: "List sessions run by botmux",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		all, err := cmd.Flags().GetBool("all")
		if err != nil {
			return err
		}
		lister, err := botmux.NewSessionLister()
		if err != nil {
			return err
		}
		sessions, failedAppIDs, err := lister.List(cmd.Context())
		if err != nil {
			return err
		}
		if len(failedAppIDs) > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "botmux daemons not read: %s\n", strings.Join(failedAppIDs, ", "))
		}
		if !all {
			sessions = slices.DeleteFunc(sessions, func(s *model.Session) bool { return s.Closed })
		}
		out, err := json.MarshalIndent(sessions, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(out))
		return nil
	},
}

func init() {
	sessionsCmd.Flags().Bool("all", false, "include closed sessions")
	rootCmd.AddCommand(sessionsCmd)
}
