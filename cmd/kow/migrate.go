package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	fromFlag   = "from"
	dryRunFlag = "dry-run"
	forceFlag  = "force"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate --from <old KOWALSKI_HOME>",
	Short: "Copy another Kowalski home into this one without changing it: its database brought up to date, its inbox, its config.json without the keys kow no longer reads, and a new notes vault",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := app.Home()
		if err != nil {
			return err
		}
		from, err := cmd.Flags().GetString(fromFlag)
		if err != nil {
			return err
		}
		f, err := app.NewMigrateFacade(home, from)
		if err != nil {
			return err
		}
		input, err := readMigrateInput(cmd)
		if err != nil {
			return err
		}
		view, err := f.Migrate(cmd.Context(), input)
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool(jsonFlag); asJSON {
			return printJSON(cmd, view)
		}
		return printMigrationReport(cmd, view)
	},
}

func readMigrateInput(cmd *cobra.Command) (*facade.MigrateInput, error) {
	input := &facade.MigrateInput{}
	var err error
	if input.DryRun, err = cmd.Flags().GetBool(dryRunFlag); err != nil {
		return nil, err
	}
	if input.Force, err = cmd.Flags().GetBool(forceFlag); err != nil {
		return nil, err
	}
	if input.NotesDir, err = cmd.Flags().GetString(notesDirFlag); err != nil {
		return nil, err
	}
	if input.ObsidianVault, err = cmd.Flags().GetString(obsidianVaultFlag); err != nil {
		return nil, err
	}
	if input.DashboardPort, err = cmd.Flags().GetInt(dashboardPortFlag); err != nil {
		return nil, err
	}
	return input, nil
}

func printMigrationReport(cmd *cobra.Command, view *facade.MigrationReportView) error {
	out := cmd.OutOrStdout()
	if view.DryRun {
		fmt.Fprintf(out, "Dry run, nothing changed: %s would go into %s\n\n", view.FromHome, view.Home)
	} else {
		fmt.Fprintf(out, "Migrated %s into %s; %s is unchanged\n\n", view.FromHome, view.Home, view.FromHome)
	}
	counts := view.Counts
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(table, "directions\t%d\t(%d without a notes file yet)\n", counts.Directions, counts.DirectionsWithoutNotes)
	fmt.Fprintf(table, "sessions\t%d\t\n", counts.Sessions)
	fmt.Fprintf(table, "messages\t%d\t\n", counts.Messages)
	fmt.Fprintf(table, "pending decision items\t%d\t\n", counts.PendingItems)
	fmt.Fprintf(table, "handled or closed items\t%d\t\n", counts.DoneItems)
	table.Flush()
	config, err := json.MarshalIndent(view.Config, "  ", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	fmt.Fprintf(out, "\nconfig.json:\n  %s\n", config)
	verb := "Did"
	if view.DryRun {
		verb = "Would"
	}
	fmt.Fprintf(out, "\n%s:\n  - %s\n", verb, strings.Join(view.Steps, "\n  - "))
	if view.DryRun {
		fmt.Fprintln(out, "\nRun it without --dry-run to migrate.")
		return nil
	}
	kow := "kow"
	if os.Getenv("KOWALSKI_HOME") != "" {
		kow = fmt.Sprintf("KOWALSKI_HOME=%q kow", view.Home)
	}
	fmt.Fprintf(out, "\nNext:\n")
	fmt.Fprintf(out, "  1. Start kow run here; kow setup install runs it as a service and adds the hooks:\n       %s run\n", kow)
	fmt.Fprintf(out, "  2. Open the dashboard once kow run is up:\n       %s dashboard current --open\n", kow)
	fmt.Fprintf(out, "  3. In Obsidian, open the folder %s as a vault (vault name %q).\n", view.NotesDir, view.ObsidianVault)
	if counts.DirectionsWithoutNotes > 0 {
		fmt.Fprintf(out, "  4. Carry over notes kept elsewhere; otherwise each direction's notes start with its new messages:\n       %s dir import-note <direction> <notes.md>\n", kow)
	}
	return nil
}

func init() {
	migrateCmd.Flags().String(fromFlag, "", "the Kowalski home to copy from; kow only reads it")
	migrateCmd.MarkFlagRequired(fromFlag)
	migrateCmd.Flags().Bool(dryRunFlag, false, "check and count, and say what would be done, without changing anything")
	migrateCmd.Flags().Bool(forceFlag, false, "delete this Kowalski home first when it already has kowalski.db or config.json")
	migrateCmd.Flags().String(notesDirFlag, "", "notes vault of this home (default: notes in this home; the vault of the old home is not reused)")
	migrateCmd.Flags().String(obsidianVaultFlag, "", "name Obsidian knows the notes vault by (default: the folder name)")
	migrateCmd.Flags().Int(dashboardPortFlag, 0, "local port of the dashboard (default: dashboard_port of the old config.json, then any free port)")
	migrateCmd.Flags().Bool(jsonFlag, false, "print the report as JSON")
	rootCmd.AddCommand(migrateCmd)
}
