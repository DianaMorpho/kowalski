package main

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/dashboard"
)

var errDashboardNotStarted = errors.New("kow run has not started the dashboard of this Kowalski home yet; start kow run, or kow setup install")

var dashboardCmd = &cobra.Command{
	Use:   "dashboard",
	Short: "Print the link that logs a browser in to the local dashboard kow run serves; the same as kow dashboard current",
	Args:  cobra.NoArgs,
	RunE:  runDashboardCurrent,
}

var dashboardCurrentCmd = &cobra.Command{
	Use:   "current",
	Short: "Print the link that logs a browser in to the local dashboard, making a token when there is none but keeping the one there is",
	Args:  cobra.NoArgs,
	RunE:  runDashboardCurrent,
}

var dashboardRotateCmd = &cobra.Command{
	Use:   "rotate",
	Short: "Replace the dashboard's login token, which logs out every browser, tell the running kow run, and print the new link",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		store, err := dashboardStore()
		if err != nil {
			return err
		}
		token, err := store.Rotate()
		if err != nil {
			return err
		}
		port, err := store.Port()
		if errors.Is(err, dashboardauth.ErrNoPort) {
			fmt.Fprintln(cmd.ErrOrStderr(), "the dashboard has not started yet; it takes the new token when kow run starts")
			return nil
		}
		if err != nil {
			return err
		}
		if err := dashboard.NotifyTokenRotated(cmd.Context(), port, token); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "kow run did not take the new token (%v); it takes it when it starts again\n", err)
		}
		fmt.Fprintln(cmd.OutOrStdout(), dashboard.LoginURL(port, token))
		return nil
	},
}

func runDashboardCurrent(cmd *cobra.Command, args []string) error {
	store, err := dashboardStore()
	if err != nil {
		return err
	}
	token, err := store.Token()
	if err != nil {
		return err
	}
	port, err := store.Port()
	if errors.Is(err, dashboardauth.ErrNoPort) {
		return errDashboardNotStarted
	}
	if err != nil {
		return err
	}
	if err := dashboard.Ping(cmd.Context(), port, token); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "the dashboard does not answer on port %d now (%v); is kow run running?\n", port, err)
	}
	link := dashboard.LoginURL(port, token)
	fmt.Fprintln(cmd.OutOrStdout(), link)
	open, err := cmd.Flags().GetBool("open")
	if err != nil || !open {
		return err
	}
	return openInBrowser(link)
}

func dashboardStore() (dashboardauth.Store, error) {
	home, err := app.Home()
	if err != nil {
		return dashboardauth.Store{}, err
	}
	return dashboardauth.Store{Dir: home}, nil
}

func openInBrowser(link string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	if err := exec.Command(opener, link).Run(); err != nil {
		return fmt.Errorf("open the dashboard in a browser: %w", err)
	}
	return nil
}

func init() {
	dashboardCmd.Flags().Bool("open", false, "also open the link in the default browser")
	dashboardCurrentCmd.Flags().Bool("open", false, "also open the link in the default browser")
	dashboardCmd.AddCommand(dashboardCurrentCmd, dashboardRotateCmd)
	rootCmd.AddCommand(dashboardCmd)
}
