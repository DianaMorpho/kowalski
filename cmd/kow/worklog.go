package main

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	worklogWindowFlag = "window"
	worklogFromFlag   = "from"
	worklogToFlag     = "to"
	worklogApplyFlag  = "apply"
)

var worklogCmd = &cobra.Command{
	Use:   "worklog",
	Short: "Show what you and the agents spent on the sessions Kowalski observes, and what Kowalski did in your place",
	Long: `Show what you and the agents spent on the sessions Kowalski observes, on this machine and on the kow nodes, by day
and by direction, with what Kowalski did in your place: answers and push backs, messages kept off the queue, decisions,
notes and reused sessions.

Kowalski reckons the effort from the messages it stored: five minutes for the first prompt of a session, up to ten
minutes for each later prompt after an answer and up to two before one, and the agent's time from each message it got
to its last answer, each step at most thirty minutes. worklog_source_cmd in config.json names a command whose measures
take the place of the estimates; when it fails, the estimates stay and the report says why.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.WorklogFacade.Worklog(cmd.Context(), worklogInput(cmd))
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool(jsonFlag); asJSON {
			return printJSON(cmd, view)
		}
		printWorklog(cmd.OutOrStdout(), view)
		return nil
	},
}

var worklogSyncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Hand the worklog to worklog_sync_cmd, which says what it would record outside Kowalski unless --apply is set",
	Long: `Hand the worklog of the days to the command worklog_sync_cmd in config.json names, such as one that logs the time on
the issues the directions' and tasks' external refs name. Without --apply the command runs in preview mode and only
says what it would change.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		apply, _ := cmd.Flags().GetBool(worklogApplyFlag)
		view, err := a.WorklogFacade.Sync(cmd.Context(), &facade.WorklogSyncInput{WorklogInput: *worklogInput(cmd), Apply: apply})
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool(jsonFlag); asJSON {
			return printJSON(cmd, view)
		}
		printWorklogSync(cmd.OutOrStdout(), view)
		return nil
	},
}

func worklogInput(cmd *cobra.Command) *facade.WorklogInput {
	return &facade.WorklogInput{
		Window: stringFlag(cmd, worklogWindowFlag),
		From:   stringFlag(cmd, worklogFromFlag),
		To:     stringFlag(cmd, worklogToFlag),
	}
}

func init() {
	for _, cmd := range []*cobra.Command{worklogCmd, worklogSyncCmd} {
		cmd.Flags().String(worklogWindowFlag, "", "days to add up: today, 7d, month, 30d or all (default today)")
		cmd.Flags().String(worklogFromFlag, "", "first day, YYYY-MM-DD, in place of --window (default --to)")
		cmd.Flags().String(worklogToFlag, "", "last day, YYYY-MM-DD, in place of --window (default today)")
		cmd.Flags().Bool(jsonFlag, false, "print the answer as JSON")
	}
	worklogSyncCmd.Flags().Bool(worklogApplyFlag, false, "record the worklog outside Kowalski instead of only showing what would change")
	worklogCmd.AddCommand(worklogSyncCmd)
	rootCmd.AddCommand(worklogCmd)
}

func printWorklog(out io.Writer, view *facade.WorklogView) {
	totals := view.Totals
	fmt.Fprintf(out, "Worklog %s, %s to %s\n", view.Window, orText(view.From, "the first day"), view.To)
	fmt.Fprintf(out, "  you       %s over %d prompts\n", formatEffortMs(totals.UserDurationMs), totals.Interactions)
	fmt.Fprintf(out, "  agents    %s\n", formatEffortMs(totals.AgentDurationMs))
	fmt.Fprintf(out, "  sessions  %d in %d directions, %d measured, %d estimated\n", totals.ActiveSessions, totals.ActiveDirections, totals.ExternalSessions, totals.EstimatedSessions)
	fmt.Fprintf(out, "  usage     %s tokens, %s\n", formatTokens(totals.TotalTokens), formatUSD(totals.EstimatedCostUSD))
	if impact := view.Impact; impact != nil {
		fmt.Fprintln(out, "Impact")
		fmt.Fprintf(out, "  leverage  %s: agents ran %s for your %s, %d directions and %d sessions at once\n",
			formatLeverage(impact.Leverage.Ratio), formatEffortMs(impact.Leverage.AgentDurationMs), formatEffortMs(impact.Leverage.UserDurationMs),
			impact.Leverage.ActiveDirections, impact.Leverage.ActiveSessions)
		fmt.Fprintf(out, "  filtered  %s: %d of %d graded messages kept off the queue\n",
			formatPercent(impact.NoiseFilter.FilterRate), impact.NoiseFilter.FilteredInfo, impact.NoiseFilter.TotalGraded)
		fmt.Fprintf(out, "  deputy    %d turns without you: %d answered, %d pushed back, %d delivered%s\n",
			impact.Deputy.TotalInterceptions, impact.Deputy.AutoAnswered, impact.Deputy.PushedBack, impact.Deputy.CompletedQuietly,
			historicalMark(impact.Deputy.HistoricalFallbackUsed))
		fmt.Fprintf(out, "  decisions %d items, %d handled, %s quiet; median reply %s, %s after 30m away\n",
			impact.Decision.TotalItems, impact.Decision.HandledItems, formatPercent(impact.Decision.QuietDMRate),
			formatEffortMs(impact.Decision.MedianReplyDelayMs), formatEffortMs(impact.Decision.AwayOver30mMedianDelayMs))
		fmt.Fprintf(out, "  memory    cache hit %s, %s of %d routes reused; %d notes writes, %d comments taken in\n",
			formatPercent(impact.MemoryAndCache.PromptCacheHitRate), formatPercent(impact.MemoryAndCache.RouteReuseRate),
			impact.MemoryAndCache.TotalRoutes, impact.MemoryAndCache.NotesUpdates, impact.MemoryAndCache.ResolvedComments)
	}
	for _, warning := range view.Warnings {
		fmt.Fprintf(out, "  warning   %s\n", warning)
	}
	if len(view.ByDirection) == 0 {
		return
	}
	fmt.Fprintln(out)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "DIRECTION\tREF\tYOU\tAGENTS\tLEVERAGE\tSESSIONS\tTOKENS\tCOST")
	for _, direction := range view.ByDirection {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", direction.DirectionName, orText(direction.ExternalRef, "-"),
			formatEffortMs(direction.UserDurationMs), formatEffortMs(direction.AgentDurationMs), formatLeverage(direction.LeverageRatio),
			direction.SessionCount, formatTokens(direction.TotalTokens), formatUSD(direction.EstimatedCostUSD))
	}
	_ = table.Flush()
}

func printWorklogSync(out io.Writer, view *facade.WorklogSyncView) {
	status := "ok"
	if !view.OK {
		status = "not ok"
	}
	fmt.Fprintf(out, "worklog sync %s: %s\n", view.Mode, status)
	if view.Summary != "" {
		fmt.Fprintln(out, view.Summary)
	}
	if len(view.Items) == 0 {
		return
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "DIRECTION\tREF\tACTION\tSTATUS\tDETAIL")
	for _, item := range view.Items {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", item.Direction, orText(item.ExternalRef, "-"), item.Action, item.Status, orText(item.Error, item.Detail))
	}
	_ = table.Flush()
}

// formatEffortMs shows a duration in hours and minutes, rounded to the minute.
func formatEffortMs(ms int64) string {
	duration := (time.Duration(ms) * time.Millisecond).Round(time.Minute)
	if duration < time.Hour {
		return fmt.Sprintf("%dm", int(duration.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(duration.Hours()), int(duration.Minutes())%60)
}

func formatLeverage(ratio float64) string {
	if ratio == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1fx", ratio)
}

func historicalMark(used bool) string {
	if used {
		return " (earlier days counted from the messages Kowalski posted)"
	}
	return ""
}

func orText(text, fallback string) string {
	if text == "" {
		return fallback
	}
	return text
}
