package main

import (
	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Create the Kowalski home directory, the database and its tables, and the notes vault with its git repository",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := app.Home()
		if err != nil {
			return err
		}
		config, err := resolveConfig(cmd, home)
		if err != nil {
			return err
		}
		databasePath, notesDir, err := app.Init(cmd.Context(), home, config)
		if err != nil {
			return err
		}
		return printJSON(cmd, map[string]string{"database": databasePath, "notes": notesDir})
	},
}

func init() {
	initCmd.Flags().String(notesDirFlag, "", notesDirUsage)
	rootCmd.AddCommand(initCmd)
}
