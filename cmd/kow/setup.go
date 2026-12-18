package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

var (
	errInstallStopped = errors.New("install stopped; do the items above, then run kow setup install again")
	errUnhealthy      = errors.New("some items are blocked")
)

const (
	jsonFlag      = "json"
	noServiceFlag = "no-service"
	yesFlag       = "yes"
	purgeFlag     = "purge"
)

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set up Kowalski on this host: check with plan, set up with install, check health with inspect, and take it off with reset",
}

var setupPlanCmd = &cobra.Command{
	Use:   "plan",
	Short: "Check, without changing anything, the CLIs kow needs, its config, the database, the notes vault, the hooks of each CLI and the kow run service, and say what install would do",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, input, err := openSetup(cmd)
		if err != nil {
			return err
		}
		view, err := f.Plan(cmd.Context(), input)
		if err != nil {
			return err
		}
		return printSetupReport(cmd, view)
	},
}

var setupInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Write config.json, create the database and the notes vault, add Kowalski's hooks to botmux and to each installed CLI next to the user's own hooks, and load the kow run service; stops before a step when an earlier one is blocked, and running it again does only what is left",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, input, err := openSetup(cmd)
		if err != nil {
			return err
		}
		view, err := f.Install(cmd.Context(), input)
		if err != nil {
			return err
		}
		if err := printSetupReport(cmd, view); err != nil {
			return err
		}
		if view.StoppedBefore != "" {
			return errInstallStopped
		}
		return nil
	},
}

var setupInspectCmd = &cobra.Command{
	Use:   "inspect",
	Short: "Check, without changing anything, that kow run is running, how its last round went, that the hooks are in place and that the notes vault exists",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, input, err := openSetup(cmd)
		if err != nil {
			return err
		}
		view, err := f.Inspect(cmd.Context(), input)
		if err != nil {
			return err
		}
		if err := printSetupReport(cmd, view); err != nil {
			return err
		}
		if slices.ContainsFunc(view.Items, func(item *facade.SetupItemView) bool { return item.Status == string(model.SetupBlocked) }) {
			return errUnhealthy
		}
		return nil
	},
}

var setupResetCmd = &cobra.Command{
	Use:   "reset",
	Short: "Stop and remove the kow run service and remove Kowalski's hooks, leaving the user's other hooks; keeps config.json and the database unless --purge is given",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		confirmed, err := cmd.Flags().GetBool(yesFlag)
		if err != nil {
			return err
		}
		purge, err := cmd.Flags().GetBool(purgeFlag)
		if err != nil {
			return err
		}
		f, err := newSetupFacade(cmd)
		if err != nil {
			return err
		}
		view, err := f.Reset(cmd.Context(), purge, confirmed)
		if view != nil {
			if printErr := printSetupReport(cmd, view); printErr != nil {
				return printErr
			}
		}
		return err
	},
}

// openSetup builds kow setup and reads the config flags and --no-service of plan, install or inspect.
func openSetup(cmd *cobra.Command) (*facade.SetupFacade, *facade.SetupInput, error) {
	f, err := newSetupFacade(cmd)
	if err != nil {
		return nil, nil, err
	}
	config, err := readConfigInput(cmd)
	if err != nil {
		return nil, nil, err
	}
	noService, err := cmd.Flags().GetBool(noServiceFlag)
	if err != nil {
		return nil, nil, err
	}
	return f, &facade.SetupInput{Config: *config, NoService: noService}, nil
}

func newSetupFacade(cmd *cobra.Command) (*facade.SetupFacade, error) {
	home, err := app.Home()
	if err != nil {
		return nil, err
	}
	host, err := app.CurrentSetupHost()
	if err != nil {
		return nil, err
	}
	return app.NewSetupFacade(cmd.Context(), home, host), nil
}

func printSetupReport(cmd *cobra.Command, view *facade.SetupReportView) error {
	if asJSON, _ := cmd.Flags().GetBool(jsonFlag); asJSON {
		return printJSON(cmd, view)
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Kowalski home: %s\n\n", view.Home)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "STEP\tITEM\tSTATUS\tDETAIL")
	for _, item := range view.Items {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", item.Step, item.Name, item.Status, item.Detail)
	}
	table.Flush()
	var fixes []string
	for _, item := range view.Items {
		if item.Fix != "" && item.Status != string(model.SetupOK) && item.Status != string(model.SetupSkipped) {
			fixes = append(fixes, fmt.Sprintf("  - %s %s: %s", item.Step, item.Name, item.Fix))
		}
	}
	if len(fixes) > 0 {
		fmt.Fprintf(out, "\nTo do first:\n%s\n", strings.Join(fixes, "\n"))
	}
	if len(view.Changes) > 0 {
		fmt.Fprintf(out, "\nChanged:\n  - %s\n", strings.Join(view.Changes, "\n  - "))
	}
	if view.StoppedBefore != "" {
		fmt.Fprintf(out, "\nStopped before the %s step.\n", view.StoppedBefore)
	}
	return nil
}

func init() {
	for _, cmd := range []*cobra.Command{setupPlanCmd, setupInstallCmd, setupInspectCmd} {
		addConfigFlags(cmd)
		cmd.Flags().Bool(noServiceFlag, false, "do not run kow run as a launchd service")
	}
	for _, cmd := range []*cobra.Command{setupPlanCmd, setupInstallCmd, setupInspectCmd, setupResetCmd} {
		cmd.Flags().Bool(jsonFlag, false, "print the report as JSON")
	}
	setupResetCmd.Flags().Bool(yesFlag, false, "confirm that the service and the hooks are removed")
	setupResetCmd.Flags().Bool(purgeFlag, false, "also delete the Kowalski home with config.json and the database")
	setupCmd.AddCommand(setupPlanCmd, setupInstallCmd, setupInspectCmd, setupResetCmd)
	rootCmd.AddCommand(setupCmd)
}
