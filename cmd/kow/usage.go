package main

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/facade"
)

const (
	usageWindowFlag = "window"
	usageJSONFlag   = "json"
)

var usageRoleNames = map[string]string{
	"daemon":       "Kowalski daemon",
	"kowalski_bot": "Kowalski bot",
	"worker":       "worker bots",
}

var usageCmd = &cobra.Command{
	Use:   "usage",
	Short: "Show the tokens and the estimated cost of the sessions botmux runs on this machine and on the kow nodes, and of Kowalski itself",
	Long: `Show the tokens and the estimated cost of the sessions botmux runs on this machine and on the machines whose kow node
reports to it, counted since kow first observed them, and of Kowalski's own LLM calls. Bots on machines without kow node
are not counted.

Prices come from model_pricing.json in the Kowalski home, then from the Claude list prices kow knows; a model without
a price counts no cost. monthly_budget_usd in config.json sets the monthly budget.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		a, _, err := openApp(cmd)
		if err != nil {
			return err
		}
		defer a.Close()
		view, err := a.UsageFacade.Usage(cmd.Context(), stringFlag(cmd, usageWindowFlag))
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool(usageJSONFlag); asJSON {
			return printJSON(cmd, view)
		}
		printUsage(cmd.OutOrStdout(), view)
		return nil
	},
}

func init() {
	usageCmd.Flags().String(usageWindowFlag, "", "days to add up: today, 7d, month, 30d or all (default 7d)")
	usageCmd.Flags().Bool(usageJSONFlag, false, "print the report as JSON")
	rootCmd.AddCommand(usageCmd)
}

func printUsage(out io.Writer, view *facade.UsageView) {
	summary := view.Summary
	fmt.Fprintf(out, "Usage %s, %s to %s\n", view.Window, view.FirstDay, view.LastDay)
	fmt.Fprintf(out, "  cost      %s\n", formatUSD(summary.CostUSD))
	fmt.Fprintf(out, "  tokens    %s (input %s, cache read %s, cache write %s, output %s)\n",
		formatTokens(summary.Tokens.Total), formatTokens(summary.Tokens.Input), formatTokens(summary.Tokens.CacheRead),
		formatTokens(summary.Tokens.CacheCreate), formatTokens(summary.Tokens.Output))
	fmt.Fprintf(out, "  cache hit %s\n", formatPercent(summary.CacheHitRate))
	fmt.Fprintf(out, "  Kowalski  %s, %s of the total\n", formatUSD(summary.KowalskiCostUSD), formatPercent(summary.KowalskiShare))
	if summary.MonthlyBudgetUSD > 0 {
		fmt.Fprintf(out, "  budget    %s of %s this month (%s)\n", formatUSD(summary.MonthCostUSD), formatUSD(summary.MonthlyBudgetUSD), formatPercent(summary.BudgetRatio))
	}
	if len(summary.UnpricedModels) > 0 {
		fmt.Fprintf(out, "  no price  %s: %s tokens cost nothing here, give them a price in model_pricing.json\n",
			strings.Join(summary.UnpricedModels, ", "), formatTokens(summary.UnpricedTokens))
	}
	if len(summary.UnnamedModelCLIs) > 0 {
		fmt.Fprintf(out, "  no model  the usage of %s named no model, so it has no price; llm_model in config.json names the model of Kowalski's own calls\n",
			strings.Join(summary.UnnamedModelCLIs, ", "))
	}
	if summary.EstimatedTokens > 0 {
		fmt.Fprintf(out, "  estimated %s tokens of Kowalski's calls, whose LLM reported none\n", formatTokens(summary.EstimatedTokens))
	}
	if summary.BaselineTokens > 0 {
		fmt.Fprintf(out, "  baseline  %s tokens the sessions used before Kowalski started counting\n", formatTokens(summary.BaselineTokens))
	}

	printUsageTable(out, "By role", []string{"ROLE", "SESSIONS", "TOKENS", "CACHE HIT", "COST"}, view.ByRole, func(row *facade.UsageRoleView) []string {
		return []string{usageRoleNames[row.Role], fmt.Sprint(row.Sessions), formatTokens(row.Tokens.Total), formatPercent(row.CacheHitRate), formatUSD(row.CostUSD)}
	})
	printUsageTable(out, "Kowalski daemon by purpose", []string{"PURPOSE", "CALLS", "FAILED", "TIME", "TOKENS", "COST"}, view.ByDaemonPurpose, func(row *facade.UsagePurposeView) []string {
		return []string{row.Purpose, fmt.Sprint(row.Calls), fmt.Sprint(row.FailedCalls), (time.Duration(row.DurationMs) * time.Millisecond).Round(time.Second).String(),
			formatTokens(row.Tokens.Total) + estimatedMark(row.EstimatedTokens), formatUSD(row.CostUSD)}
	})
	printUsageTable(out, "By bot", []string{"BOT", "SESSIONS", "TOKENS", "CACHE HIT", "COST"}, view.ByBot, func(row *facade.UsageBotView) []string {
		name := cmp.Or(row.BotName, row.BotAppID, "-")
		if row.Role == "daemon" {
			name = usageRoleNames[row.Role]
		}
		return []string{name, fmt.Sprint(row.Sessions), formatTokens(row.Tokens.Total), formatPercent(row.CacheHitRate), formatUSD(row.CostUSD)}
	})
	printUsageTable(out, "By model", []string{"MODEL", "TOKENS", "CACHE HIT", "COST"}, view.ByModel, func(row *facade.UsageModelView) []string {
		cost := formatUSD(row.CostUSD)
		if row.Price == nil && row.UnpricedTokens > 0 {
			cost = "no price"
		}
		return []string{modelName(row.Model, row.CLI), formatTokens(row.Tokens.Total), formatPercent(row.CacheHitRate), cost}
	})
	printUsageTable(out, "By direction", []string{"DIRECTION", "TOKENS", "COST"}, view.ByDirection, func(row *facade.UsageDirectionView) []string {
		return []string{cmp.Or(row.Name, "(no direction)"), formatTokens(row.Tokens.Total), formatUSD(row.CostUSD)}
	})
	fmt.Fprintln(out, "\nCounts the sessions botmux runs on this machine and on the machines whose kow node reports to it, since kow first observed them, and Kowalski's own LLM calls; bots on machines without kow node are not counted.")
}

func printUsageTable[T any](out io.Writer, title string, header []string, rows []T, cells func(T) []string) {
	fmt.Fprintf(out, "\n%s\n", title)
	if len(rows) == 0 {
		fmt.Fprintln(out, "  (none)")
		return
	}
	writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "  "+strings.Join(header, "\t"))
	for _, row := range rows {
		fmt.Fprintln(writer, "  "+strings.Join(cells(row), "\t"))
	}
	writer.Flush()
}

// modelName names the model of a row, or the CLI of usage that named no model.
func modelName(model, cli string) string {
	switch {
	case model != "":
		return model
	case cli != "":
		return cli + " (model not given)"
	default:
		return "(unknown model)"
	}
}

func estimatedMark(estimatedTokens int64) string {
	if estimatedTokens > 0 {
		return " (est.)"
	}
	return ""
}

func formatUSD(usd float64) string {
	switch {
	case usd == 0:
		return "$0"
	case usd < 0.01:
		return fmt.Sprintf("$%.4f", usd)
	default:
		return fmt.Sprintf("$%.2f", usd)
	}
}

func formatPercent(ratio float64) string {
	return fmt.Sprintf("%.1f%%", ratio*100)
}

func formatTokens(tokens int64) string {
	switch {
	case tokens >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(tokens)/1_000_000_000)
	case tokens >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(tokens)/1_000_000)
	case tokens >= 1_000:
		return fmt.Sprintf("%.1fk", float64(tokens)/1_000)
	default:
		return fmt.Sprint(tokens)
	}
}
