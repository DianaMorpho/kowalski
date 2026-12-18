package main

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
)

var wakeCmd = &cobra.Command{
	Use:   "wake",
	Short: "Tell the running kow run to start a round now; a botmux hook calls this when a session or you send a message. Does nothing when kow run is not running",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := app.Home()
		if err != nil {
			return err
		}
		err = wakesignal.Notify(app.WakeSocketPath(home))
		if errors.Is(err, wakesignal.ErrNotListening) {
			return nil
		}
		return err
	},
}

func init() {
	rootCmd.AddCommand(wakeCmd)
}
