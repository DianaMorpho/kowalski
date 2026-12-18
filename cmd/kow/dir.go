package main

import (
	"github.com/spf13/cobra"
)

var dirCmd = &cobra.Command{
	Use:   "dir",
	Short: "Manage directions (lines of work) and their sessions",
}

var dirAddCmd = &cobra.Command{
	Use:   "add <name>",
	Short: "Create a direction",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		description, err := cmd.Flags().GetString("desc")
		if err != nil {
			return err
		}
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction, err := a.DirectionFacade.Add(cmd.Context(), args[0], description)
		if err != nil {
			return err
		}
		return printJSON(cmd, direction)
	},
}

var dirLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List directions with their sessions",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		directions, err := a.DirectionFacade.List(cmd.Context())
		if err != nil {
			return err
		}
		return printJSON(cmd, directions)
	},
}

var dirShowCmd = &cobra.Command{
	Use:   "show <name>",
	Short: "Show one direction",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction, err := a.DirectionFacade.Get(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		return printJSON(cmd, direction)
	},
}

var dirRmCmd = &cobra.Command{
	Use:   "rm <name>",
	Short: "Remove a direction and its session memberships",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		if err := a.DirectionFacade.Remove(cmd.Context(), args[0]); err != nil {
			return err
		}
		return printJSON(cmd, map[string]string{"removed": args[0]})
	},
}

var dirRenameCmd = &cobra.Command{
	Use:   "rename <name> <new-name>",
	Short: "Rename a direction",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction, err := a.DirectionFacade.Rename(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return printJSON(cmd, direction)
	},
}

var dirDescribeCmd = &cobra.Command{
	Use:   "describe <name> <text>",
	Short: "Replace the description of a direction",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction, err := a.DirectionFacade.Describe(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return printJSON(cmd, direction)
	},
}

var dirSetRefCmd = &cobra.Command{
	Use:   "set-ref <name> <ref>",
	Short: "Tie a direction to an item outside Kowalski, such as PROJ-123 or a link to it; \"\" clears it",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction, err := a.DirectionFacade.Refer(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return printJSON(cmd, direction)
	},
}

var dirAssignCmd = &cobra.Command{
	Use:   "assign <name> <session-id>...",
	Short: "Add sessions to a direction, moving them out of the direction they were in",
	Args:  cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		assignment, err := a.DirectionFacade.Assign(cmd.Context(), args[0], args[1:])
		if err != nil {
			return err
		}
		return printJSON(cmd, assignment)
	},
}

var dirUnassignCmd = &cobra.Command{
	Use:   "unassign <name> <session-id>...",
	Short: "Remove sessions from a direction",
	Args:  cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		direction, err := a.DirectionFacade.Unassign(cmd.Context(), args[0], args[1:])
		if err != nil {
			return err
		}
		return printJSON(cmd, direction)
	},
}

func init() {
	dirAddCmd.Flags().String("desc", "", "description")
	dirCmd.AddCommand(dirAddCmd, dirLsCmd, dirShowCmd, dirRmCmd, dirRenameCmd, dirDescribeCmd, dirSetRefCmd, dirAssignCmd, dirUnassignCmd)
	rootCmd.AddCommand(dirCmd)
}
