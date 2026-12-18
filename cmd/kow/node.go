package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/app"
	"github.com/DianaMorpho/kowalski/internal/component/hubclient"
	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	nodeHubFlag       = "hub"
	nodeNameFlag      = "node"
	nodeTokenFileFlag = "token-file"
	nodeIntervalFlag  = "interval"
	nodeStateDirFlag  = "state-dir"
	nodeRotateFlag    = "rotate"
	nodeJSONFlag      = "json"
	nodeListenFlag    = "node-listen"
)

var errNonPositiveNodeInterval = errors.New("the interval must be positive")

var nodeCmd = &cobra.Command{
	Use:   "node",
	Short: "Report the botmux sessions of another machine to the kow run of this one, the hub, which counts them as its own",
	Long: `A kow node runs on another machine, such as a dev box, and reaches the hub over the network: every interval it
reports the sessions its botmux runs, their new messages and their tokens to the node API of the hub's kow run, and
runs the hub's commands to close or resume them. The hub serves the node API on node_listen and takes only the token
kow node token prints there; the node never reaches the dashboard. The node opens no database: it keeps its cursors in
cursors.json in its state folder and moves them only once the hub took a report.`,
}

var nodeTokenCmd = &cobra.Command{
	Use:   "token",
	Short: "On the hub, print the token of the node API, making one when there is none; copy it into the token file of each node",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := app.Home()
		if err != nil {
			return err
		}
		store := app.NodeTokenStore(home)
		read := store.Token
		if rotate, _ := cmd.Flags().GetBool(nodeRotateFlag); rotate {
			read = store.Rotate
		}
		token, err := read()
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), token)
		fmt.Fprintf(cmd.ErrOrStderr(), "kept in %s\n", store.TokenPath())
		return nil
	},
}

var nodeLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "On the hub, list the nodes that reported to it, when each last did, whether it is online and how many sessions it reported",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		views, err := a.NodeFacade.ListNodes(cmd.Context())
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool(nodeJSONFlag); asJSON {
			return printJSON(cmd, views)
		}
		printNodes(cmd.OutOrStdout(), views)
		return nil
	},
}

var nodeRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Until interrupted, report this machine's botmux sessions to the hub every interval and run its commands",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		interval, err := cmd.Flags().GetDuration(nodeIntervalFlag)
		if err != nil {
			return err
		}
		if interval <= 0 {
			return errNonPositiveNodeInterval
		}
		agent, err := newNodeAgent(cmd)
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		// A refused token stays refused, so the node stops; a hub away for a while is tried again every round.
		if err := agent.CheckHub(ctx); errors.Is(err, hubclient.ErrUnauthorized) {
			return err
		} else if err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), err)
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			printNodeRound(cmd, runNodeRound(ctx, agent))
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
			}
		}
	},
}

var nodeOnceCmd = &cobra.Command{
	Use:   "once",
	Short: "Report this machine's botmux sessions to the hub once and run its commands, then exit",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		agent, err := newNodeAgent(cmd)
		if err != nil {
			return err
		}
		view, err := agent.RunRound(cmd.Context())
		if view != nil {
			if asJSON, _ := cmd.Flags().GetBool(nodeJSONFlag); asJSON {
				if printErr := printJSON(cmd, view); printErr != nil {
					return printErr
				}
			} else {
				printNodeRound(cmd, &nodeRoundOutcome{view: view})
			}
		}
		return err
	},
}

type nodeRoundOutcome struct {
	view *facade.NodeRoundView
	err  error
}

// runNodeRound runs a round and keeps its failure for the log, so kow node run goes on when the hub is away a while.
func runNodeRound(ctx context.Context, agent *facade.NodeAgentFacade) *nodeRoundOutcome {
	view, err := agent.RunRound(ctx)
	return &nodeRoundOutcome{view: view, err: err}
}

func printNodeRound(cmd *cobra.Command, outcome *nodeRoundOutcome) {
	if view := outcome.view; view != nil {
		for _, line := range view.Errors {
			fmt.Fprintln(cmd.ErrOrStderr(), line)
		}
		for _, command := range view.Commands {
			fmt.Fprintf(cmd.OutOrStdout(), "command %d: %s %s: %s, acted %t%s\n", command.ID, command.Kind, command.SessionID, command.Status, command.Acted, prefixedText(command.Error))
		}
		fmt.Fprintln(cmd.OutOrStdout(), view.Summary)
	}
	if outcome.err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), outcome.err)
	}
}

func prefixedText(text string) string {
	if text == "" {
		return ""
	}
	return ": " + text
}

func newNodeAgent(cmd *cobra.Command) (*facade.NodeAgentFacade, error) {
	return app.NewNodeAgent(app.NodeOptions{
		HubURL:    stringFlag(cmd, nodeHubFlag),
		NodeID:    stringFlag(cmd, nodeNameFlag),
		TokenFile: stringFlag(cmd, nodeTokenFileFlag),
		StateDir:  stringFlag(cmd, nodeStateDirFlag),
	})
}

func printNodes(out io.Writer, views []*facade.NodeView) {
	if len(views) == 0 {
		fmt.Fprintln(out, "no node reported yet")
		return
	}
	writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "NODE\tHOST\tSTATE\tLAST SEEN\tSESSIONS\tBOTS\tLAST ERROR")
	for _, view := range views {
		state := "offline"
		if view.Online {
			state = "online"
		}
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", view.NodeID, view.Hostname, state, view.LastSeenAt.Local().Format(time.DateTime),
			view.SessionCount, strings.Join(view.BotNames, ", "), view.LastError)
	}
	writer.Flush()
}

func addNodeAgentFlags(cmd *cobra.Command) {
	cmd.Flags().String(nodeHubFlag, "", "URL of the hub's node API, such as http://<hub>:<port> for its node_listen")
	cmd.Flags().String(nodeNameFlag, "", "name this machine reports under: letters, digits, dots, underscores or dashes, at most 64")
	cmd.Flags().String(nodeTokenFileFlag, "", "file holding the token kow node token printed on the hub; keep it readable only by you")
	cmd.Flags().String(nodeStateDirFlag, "", "folder of the node's cursors.json (default ~/.kowalski-node)")
	for _, name := range []string{nodeHubFlag, nodeNameFlag, nodeTokenFileFlag} {
		_ = cmd.MarkFlagRequired(name)
	}
}

func init() {
	nodeTokenCmd.Flags().Bool(nodeRotateFlag, false, "make a new token, which refuses the nodes with the old one from their next report")
	nodeLsCmd.Flags().Bool(nodeJSONFlag, false, "print the nodes as JSON")
	addNodeAgentFlags(nodeRunCmd)
	nodeRunCmd.Flags().Duration(nodeIntervalFlag, 10*time.Second, "time between reports")
	addNodeAgentFlags(nodeOnceCmd)
	nodeOnceCmd.Flags().Bool(nodeJSONFlag, false, "print what the round did as JSON")
	nodeCmd.AddCommand(nodeTokenCmd, nodeLsCmd, nodeRunCmd, nodeOnceCmd)
	rootCmd.AddCommand(nodeCmd)
}
