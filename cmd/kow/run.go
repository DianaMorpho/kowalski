package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
	"github.com/DianaMorpho/kowalski/internal/dashboard"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/nodeserver"
)

var errNonPositiveInterval = errors.New("intervals must be positive and the wake delay must not be negative")

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Until interrupted, run sync, grade, update-decision-items, send-urgent-decisions, triage-tasks (answer, push back, escalate or complete what the bots of the tasks Kowalski handed out said), recycle-tasks (close the delivered tasks no one wrote in for the recycle delay) and summarize-decisions one after another, shortly after kow wake is called or every interval, and apart from them, every notes interval, put the unassigned sessions that clearly fit a direction in it and update all direction notes; meanwhile serve the local dashboard, whose login link kow dashboard prints",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		llmLimit, err := cmd.Flags().GetInt("llm-limit")
		if err != nil {
			return err
		}
		summaryLimit, err := cmd.Flags().GetInt("summary-limit")
		if err != nil {
			return err
		}
		triageLimit, err := cmd.Flags().GetInt("triage-limit")
		if err != nil {
			return err
		}
		interval, err := cmd.Flags().GetDuration("interval")
		if err != nil {
			return err
		}
		wakeDelay, err := cmd.Flags().GetDuration("wake-delay")
		if err != nil {
			return err
		}
		if interval <= 0 || wakeDelay < 0 {
			return errNonPositiveInterval
		}
		noDashboard, err := cmd.Flags().GetBool("no-dashboard")
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		home, err := app.Home()
		if err != nil {
			return err
		}
		a, config, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		if config.NotesInterval <= 0 {
			return errNonPositiveInterval
		}
		wakeListener, err := wakesignal.Listen(app.WakeSocketPath(home))
		if err != nil {
			return err
		}
		defer wakeListener.Close()
		options := model.RoundOptions{UserOpenID: config.UserOpenID, LLMLimit: llmLimit, SummaryLimit: summaryLimit, TriageLimit: triageLimit}
		ctx, cancel := context.WithCancel(ctx)
		var notesRounds sync.WaitGroup
		defer notesRounds.Wait()
		defer cancel()
		printer := &roundPrinter{cmd: cmd}
		if !noDashboard {
			stopDashboard := startDashboard(printer, a, home, config.DashboardPort)
			defer stopDashboard()
		}
		if config.NodeListen != "" {
			stopNodeServer := startNodeServer(printer, a, home, config.NodeListen)
			defer stopNodeServer()
		}
		notesRounds.Go(func() { runNotesRounds(ctx, printer, a, options, config.NotesInterval) })
		roundTicker := time.NewTicker(interval)
		defer roundTicker.Stop()
		for {
			view, err := a.RoundFacade.RunRound(ctx, options)
			if err != nil {
				return err
			}
			printer.print(view)
			if !wakeListener.WaitForRound(ctx, roundTicker.C, wakeDelay) {
				return nil
			}
		}
	},
}

func runNotesRounds(ctx context.Context, printer *roundPrinter, a *app.App, options model.RoundOptions, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		view, err := a.RoundFacade.RunNotesRound(ctx, options)
		if err != nil {
			printer.printError(err)
			return
		}
		printer.print(view)
	}
}

// startDashboard serves the dashboard until the returned function stops it. When the dashboard can not start, kow run
// goes on without it and says why.
func startDashboard(printer *roundPrinter, a *app.App, home string, port int) func() {
	store := dashboardauth.Store{Dir: home}
	server, err := dashboard.New(dashboard.Facades{
		Directions: a.DirectionFacade,
		Decisions:  a.DecisionItemFacade,
		Sessions:   a.SessionFacade,
		Health:     a.HealthFacade,
		Events:     a.EventFacade,
		Tasks:      a.TaskFacade,
		Usage:      a.UsageFacade,
		Worklog:    a.WorklogFacade,
		Backend:    a.BackendFacade,
	}, store)
	if err != nil {
		printer.printError(fmt.Errorf("dashboard: %w", err))
		return func() {}
	}
	lastPort, _ := store.Port()
	listener, err := dashboard.Listen(port, lastPort)
	if err != nil {
		printer.printError(fmt.Errorf("dashboard: %w", err))
		return func() {}
	}
	if isTerminal(os.Stderr) {
		printer.printError(fmt.Errorf("dashboard: %s, kow dashboard prints the login link", dashboard.BaseURL(listener.Addr().(*net.TCPAddr).Port)))
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		if err := server.Serve(listener); err != nil {
			printer.printError(fmt.Errorf("dashboard: %w", err))
		}
	}()
	return func() {
		if err := server.Shutdown(); err != nil {
			printer.printError(fmt.Errorf("dashboard: %w", err))
		}
		<-served
	}
}

// startNodeServer serves the node API on address until the returned function stops it, making the node token when there
// is none. When it can not start, kow run goes on without it and says why.
func startNodeServer(printer *roundPrinter, a *app.App, home, address string) func() {
	store := app.NodeTokenStore(home)
	if _, err := store.Token(); err != nil {
		printer.printError(fmt.Errorf("node API: %w", err))
		return func() {}
	}
	listener, err := nodeserver.Listen(address)
	if err != nil {
		printer.printError(fmt.Errorf("node API: %w", err))
		return func() {}
	}
	if isTerminal(os.Stderr) {
		printer.printError(fmt.Errorf("node API: %s, kow node token prints the token the nodes need", listener.Addr()))
	}
	server := nodeserver.New(a.NodeFacade, store)
	served := make(chan struct{})
	go func() {
		defer close(served)
		if err := server.Serve(listener); err != nil {
			printer.printError(fmt.Errorf("node API: %w", err))
		}
	}()
	return func() {
		if err := server.Shutdown(); err != nil {
			printer.printError(fmt.Errorf("node API: %w", err))
		}
		<-served
	}
}

// isTerminal tells whether kow run runs in a terminal, where it says where the dashboard is; run.log takes every line
// before a round's summary as that round's errors.
func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// roundPrinter keeps the lines of one round together while the rounds and the notes rounds print from two goroutines.
type roundPrinter struct {
	mu  sync.Mutex
	cmd *cobra.Command
}

func (p *roundPrinter) print(view *facade.RoundView) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, line := range view.StepErrors {
		fmt.Fprintln(p.cmd.ErrOrStderr(), line)
	}
	fmt.Fprintln(p.cmd.OutOrStdout(), view.Summary)
}

func (p *roundPrinter) printError(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintln(p.cmd.ErrOrStderr(), err)
}

func init() {
	addUserFlag(runCmd, "your open id in the app of the bot botmux runs, to tell your messages apart by open id and to message you about urgent decisions")
	addUrgentBotFlag(runCmd, botFlag, "app id of the bot botmux runs to message you about urgent decisions when urgent_botmux_notify is on")
	runCmd.Flags().Duration("interval", 5*time.Minute, "most time between rounds when kow wake is not called; a longer round is followed by the next one at once")
	runCmd.Flags().Duration("wake-delay", 2*time.Second, "time to wait after kow wake before starting a round, so the session transcript has the whole message")
	runCmd.Flags().Int("llm-limit", 20, "most messages the LLM grades in one round, newest first; 0 skips LLM grading")
	runCmd.Flags().Int("summary-limit", 5, "most decision items summarized in one round, newest first; 0 skips summaries")
	runCmd.Flags().Int("triage-limit", 10, "most messages of the bots of the tasks Kowalski handed out that the LLM takes up in one round; 0 leaves the tasks to you")
	runCmd.Flags().Bool("no-dashboard", false, "do not serve the local dashboard")
	runCmd.Flags().String(nodeListenFlag, "", "host:port where the kow nodes on other machines report their sessions, such as 0.0.0.0:18921; empty serves no node API (default: KOWALSKI_NODE_LISTEN, then node_listen in config.json)")
	runCmd.Flags().Int(dashboardPortFlag, 0, "local port of the dashboard; 0 takes the port it used last when it is free, else any free port (default: KOWALSKI_DASHBOARD_PORT, then dashboard_port in config.json, then 0)")
	runCmd.Flags().Duration(notesIntervalFlag, 0, "time between rounds that put unassigned sessions in directions and update all direction notes; the first comes one notes interval after the start (default: KOWALSKI_NOTES_INTERVAL, then notes_interval in config.json, then 1h)")
	addLLMFlags(runCmd)
	rootCmd.AddCommand(runCmd)
}
