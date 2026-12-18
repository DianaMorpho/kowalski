package model

import (
	"cmp"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const topSessionsLimit = 15

// UsageRole is whose usage it is.
type UsageRole string

const (
	// UsageRoleDaemon is Kowalski's own LLM calls.
	UsageRoleDaemon UsageRole = "daemon"
	// UsageRoleKowalskiBot is the sessions of the Kowalski bot, the deputy that works for the user in the chat app.
	UsageRoleKowalskiBot UsageRole = "kowalski_bot"
	// UsageRoleWorker is the sessions of the other bots, which do the work.
	UsageRoleWorker UsageRole = "worker"
)

func UsageRoles() []UsageRole {
	return []UsageRole{UsageRoleDaemon, UsageRoleKowalskiBot, UsageRoleWorker}
}

// IsKowalski says whether the usage is Kowalski's own: its LLM calls and its bot's sessions.
func (r UsageRole) IsKowalski() bool {
	return r == UsageRoleDaemon || r == UsageRoleKowalskiBot
}

// SessionUsageRow is what one model of one session used on one day, as stored.
type SessionUsageRow struct {
	Day       string
	SessionID string
	Model     string
	BotAppID  string
	BotName   string
	CLI       string
	// DirectionID is the session's direction when the usage was recorded.
	DirectionID   int64
	IsKowalskiBot bool
	IsManagedTask bool
	IsBaseline    bool
	Tokens        TokenCounts
	Turns         int64
}

// LLMCallUsageRow is what Kowalski's own LLM calls of one purpose and model used on one day, as stored.
type LLMCallUsageRow struct {
	Day             string
	Purpose         LLMPurpose
	CLI             string
	Model           string
	DirectionID     int64
	SessionID       string
	Estimated       bool
	Calls           int64
	FailedCalls     int64
	Duration        time.Duration
	Tokens          TokenCounts
	ReportedCostUSD float64
}

// UsageInput is what a usage report is made of.
type UsageInput struct {
	Window UsageWindow
	Now    time.Time
	// SessionRows and CallRows are the usage from the window's QueryFirstDay on.
	SessionRows      []*SessionUsageRow
	CallRows         []*LLMCallUsageRow
	Prices           *PriceTable
	MonthlyBudgetUSD float64
	// SessionDirectionIDs are the directions the sessions are in now, which win over the ones recorded with the usage.
	SessionDirectionIDs map[string]int64
	DirectionNames      map[int64]string
	SessionTitles       map[string]string
	// CountingSince is when Kowalski first counted any usage; zero before.
	CountingSince time.Time
}

// UsageTotals add up usage and what it cost.
type UsageTotals struct {
	Tokens  TokenCounts
	CostUSD float64
	// UnpricedTokens are the tokens of models without a price, which CostUSD leaves out.
	UnpricedTokens int64
	// EstimatedTokens are the tokens Kowalski estimated from the text, because the LLM reported none.
	EstimatedTokens int64
}

func (t *UsageTotals) add(item *usageItem) {
	t.Tokens = t.Tokens.Add(item.tokens)
	t.CostUSD += item.costUSD
	if !item.priced {
		t.UnpricedTokens += item.tokens.Total()
	}
	if item.estimated {
		t.EstimatedTokens += item.tokens.Total()
	}
}

type UsageSummary struct {
	UsageTotals
	MonthlyBudgetUSD float64
	// MonthCostUSD is what this calendar month cost so far, whatever the window, for the budget.
	MonthCostUSD    float64
	KowalskiCostUSD float64
	KowalskiTokens  int64
	// UnpricedModels are the models of the window without a price.
	UnpricedModels []string
	// UnnamedModelCLIs are the CLIs whose usage in the window named no model, so it has no price: agy reports none, and
	// Kowalski's own calls name one only when llm_model sets it.
	UnnamedModelCLIs []string
	// BaselineTokens are what the sessions used before Kowalski started counting; only the all window includes them.
	BaselineTokens int64
	CountingSince  time.Time
}

// BudgetRatio is the share of the monthly budget this month used, 0 without a budget.
func (s *UsageSummary) BudgetRatio() float64 {
	if s.MonthlyBudgetUSD <= 0 {
		return 0
	}
	return s.MonthCostUSD / s.MonthlyBudgetUSD
}

// KowalskiShare is Kowalski's own share of the window's cost, or of its tokens when nothing in it has a price.
func (s *UsageSummary) KowalskiShare() float64 {
	if s.CostUSD > 0 {
		return s.KowalskiCostUSD / s.CostUSD
	}
	if total := s.Tokens.Total(); total > 0 {
		return float64(s.KowalskiTokens) / float64(total)
	}
	return 0
}

type RoleUsage struct {
	Role     UsageRole
	Sessions int
	UsageTotals
}

type PurposeUsage struct {
	Purpose     LLMPurpose
	Calls       int64
	FailedCalls int64
	Duration    time.Duration
	UsageTotals
}

// BotUsage is one bot's sessions, or, for UsageRoleDaemon, Kowalski's own LLM calls.
type BotUsage struct {
	Role     UsageRole
	BotAppID string
	BotName  string
	Sessions int
	UsageTotals
}

type ModelUsage struct {
	Model string
	// CLI is set only on the usage that named no model, which shows apart for each CLI.
	CLI string
	// Price is nil for a model without a price.
	Price *ModelPrice
	UsageTotals
}

// DirectionUsage is a direction's usage; DirectionID 0 is the usage of no direction.
type DirectionUsage struct {
	DirectionID int64
	Name        string
	UsageTotals
}

// DailyUsage is one day's usage by role; baselines count for no day.
type DailyUsage struct {
	Day   string
	Roles map[UsageRole]*UsageTotals
}

type SessionUsage struct {
	SessionID     string
	Title         string
	BotAppID      string
	BotName       string
	CLI           string
	Models        []string
	DirectionID   int64
	DirectionName string
	IsKowalskiBot bool
	IsManagedTask bool
	UsageTotals
}

type UsageReport struct {
	Window UsageWindow
	// FirstDay and LastDay are the window's days; FirstDay of the all window is the first day with usage.
	FirstDay        string
	LastDay         string
	Summary         *UsageSummary
	ByRole          []*RoleUsage
	ByDaemonPurpose []*PurposeUsage
	ByBot           []*BotUsage
	ByModel         []*ModelUsage
	ByDirection     []*DirectionUsage
	Daily           []*DailyUsage
	TopSessions     []*SessionUsage
}

// usageItem is one row of usage, priced and placed.
type usageItem struct {
	day         string
	role        UsageRole
	sessionID   string
	botAppID    string
	botName     string
	cli         string
	model       string
	directionID int64
	managedTask bool
	baseline    bool
	tokens      TokenCounts
	costUSD     float64
	priced      bool
	estimated   bool
	call        *LLMCallUsageRow
}

// BuildUsageReport adds up the usage of the window. Each model costs its price; one of Kowalski's own calls to a model
// without a price costs what the CLI reported, if it did. Usage counts for the direction its session is in now, else
// the one recorded with it. Only the all window counts the sessions' baselines, and no day does.
func BuildUsageReport(input *UsageInput) *UsageReport {
	report := &UsageReport{Window: input.Window, FirstDay: input.Window.FirstDay(input.Now), LastDay: UsageDay(input.Now)}
	items := input.items()
	monthFirstDay := monthFirstDay(input.Now)
	summary := &UsageSummary{MonthlyBudgetUSD: input.MonthlyBudgetUSD, CountingSince: input.CountingSince}
	var window []*usageItem
	for _, item := range items {
		if item.day >= monthFirstDay && item.day <= report.LastDay && !item.baseline {
			summary.MonthCostUSD += item.costUSD
		}
		if report.inWindow(item) {
			window = append(window, item)
		}
	}
	for _, item := range window {
		summary.add(item)
		if item.role.IsKowalski() {
			summary.KowalskiCostUSD += item.costUSD
			summary.KowalskiTokens += item.tokens.Total()
		}
		if item.baseline {
			summary.BaselineTokens += item.tokens.Total()
		}
	}
	unpriced := xslices.Filter(window, func(item *usageItem) bool { return !item.priced && !item.tokens.IsZero() })
	named, unnamed := xslices.Partition(unpriced, func(item *usageItem) bool { return item.model != "" })
	summary.UnpricedModels = slices.Sorted(slices.Values(xslices.Uniq(xslices.Map(named, func(item *usageItem) string { return item.model }))))
	summary.UnnamedModelCLIs = slices.Sorted(slices.Values(xslices.Uniq(xslices.Map(unnamed, func(item *usageItem) string { return item.cli }))))
	if report.FirstDay == "" {
		report.FirstDay = report.LastDay
		for _, item := range window {
			if !item.baseline {
				report.FirstDay = min(report.FirstDay, item.day)
			}
		}
	}
	report.Summary = summary
	report.ByRole = byRole(window)
	report.ByDaemonPurpose = byDaemonPurpose(window)
	report.ByBot = byBot(window)
	report.ByModel = byModel(window, input.Prices)
	report.ByDirection = byDirection(window, input.DirectionNames)
	report.Daily = daily(window, report.FirstDay, report.LastDay)
	report.TopSessions = topSessions(window, input)
	return report
}

func (r *UsageReport) inWindow(item *usageItem) bool {
	if item.day > r.LastDay {
		return false
	}
	if r.Window == UsageWindowAll {
		return true
	}
	return !item.baseline && item.day >= r.FirstDay
}

func (input *UsageInput) items() []*usageItem {
	prices := input.Prices
	if prices == nil {
		prices = NewPriceTable(nil)
	}
	items := make([]*usageItem, 0, len(input.SessionRows)+len(input.CallRows))
	for _, row := range input.SessionRows {
		role := UsageRoleWorker
		if row.IsKowalskiBot {
			role = UsageRoleKowalskiBot
		}
		directionID, found := input.SessionDirectionIDs[row.SessionID]
		if !found {
			directionID = row.DirectionID
		}
		item := &usageItem{
			day: row.Day, role: role, sessionID: row.SessionID, botAppID: row.BotAppID, botName: row.BotName, cli: row.CLI,
			model: row.Model, directionID: directionID, managedTask: row.IsManagedTask, baseline: row.IsBaseline, tokens: row.Tokens,
		}
		item.price(prices, 0)
		items = append(items, item)
	}
	for _, row := range input.CallRows {
		directionID := row.DirectionID
		if directionID == 0 {
			directionID = input.SessionDirectionIDs[row.SessionID]
		}
		item := &usageItem{
			day: row.Day, role: UsageRoleDaemon, cli: row.CLI, model: row.Model, directionID: directionID,
			tokens: row.Tokens, estimated: row.Estimated, call: row,
		}
		item.price(prices, row.ReportedCostUSD)
		items = append(items, item)
	}
	for _, item := range items {
		if _, named := input.DirectionNames[item.directionID]; !named {
			item.directionID = 0
		}
	}
	return items
}

func (item *usageItem) price(prices *PriceTable, reportedCostUSD float64) {
	if price, found := prices.Match(item.model); found {
		item.costUSD, item.priced = price.Cost(item.tokens), true
		return
	}
	if reportedCostUSD > 0 {
		item.costUSD, item.priced = reportedCostUSD, true
	}
}

func byRole(items []*usageItem) []*RoleUsage {
	return xslices.Map(UsageRoles(), func(role UsageRole) *RoleUsage {
		usage := &RoleUsage{Role: role}
		mine := xslices.Filter(items, func(item *usageItem) bool { return item.role == role })
		for _, item := range mine {
			usage.add(item)
		}
		usage.Sessions = len(xslices.Uniq(xslices.FilterMap(mine, sessionIDOf)))
		return usage
	})
}

func byDaemonPurpose(items []*usageItem) []*PurposeUsage {
	return xslices.Map(LLMPurposes(), func(purpose LLMPurpose) *PurposeUsage {
		usage := &PurposeUsage{Purpose: purpose}
		for _, item := range items {
			if item.call == nil || item.call.Purpose != purpose {
				continue
			}
			usage.add(item)
			usage.Calls += item.call.Calls
			usage.FailedCalls += item.call.FailedCalls
			usage.Duration += item.call.Duration
		}
		return usage
	})
}

func byBot(items []*usageItem) []*BotUsage {
	type botKey struct {
		daemon bool
		appID  string
	}
	groups := xslices.GroupBy(items, func(item *usageItem) botKey {
		if item.role == UsageRoleDaemon {
			return botKey{daemon: true}
		}
		return botKey{appID: item.botAppID}
	})
	list := make([]*BotUsage, 0, len(groups))
	for _, group := range groups {
		first := group[0]
		usage := &BotUsage{Role: first.role, BotAppID: first.botAppID, BotName: first.botName}
		if first.role == UsageRoleDaemon {
			usage.BotAppID, usage.BotName = "", ""
		}
		for _, item := range group {
			usage.add(item)
		}
		usage.Sessions = len(xslices.Uniq(xslices.FilterMap(group, sessionIDOf)))
		list = append(list, usage)
	}
	return sortByCost(list, func(usage *BotUsage) *UsageTotals { return &usage.UsageTotals }, func(usage *BotUsage) string { return usage.BotName })
}

func byModel(items []*usageItem, prices *PriceTable) []*ModelUsage {
	groups := xslices.GroupBy(items, func(item *usageItem) ModelUsage {
		if item.model == "" {
			return ModelUsage{CLI: item.cli}
		}
		return ModelUsage{Model: item.model}
	})
	list := make([]*ModelUsage, 0, len(groups))
	for key, group := range groups {
		usage := &ModelUsage{Model: key.Model, CLI: key.CLI}
		if prices != nil {
			if price, found := prices.Match(key.Model); found {
				usage.Price = price
			}
		}
		for _, item := range group {
			usage.add(item)
		}
		list = append(list, usage)
	}
	return sortByCost(list, func(usage *ModelUsage) *UsageTotals { return &usage.UsageTotals }, func(usage *ModelUsage) string { return cmp.Or(usage.Model, usage.CLI) })
}

func byDirection(items []*usageItem, names map[int64]string) []*DirectionUsage {
	groups := xslices.GroupBy(items, func(item *usageItem) int64 { return item.directionID })
	list := make([]*DirectionUsage, 0, len(groups))
	for directionID, group := range groups {
		usage := &DirectionUsage{DirectionID: directionID, Name: names[directionID]}
		for _, item := range group {
			usage.add(item)
		}
		list = append(list, usage)
	}
	return sortByCost(list, func(usage *DirectionUsage) *UsageTotals { return &usage.UsageTotals }, func(usage *DirectionUsage) string { return usage.Name })
}

func daily(items []*usageItem, firstDay, lastDay string) []*DailyUsage {
	dayMap := map[string]*DailyUsage{}
	list := xslices.Map(daysBetween(firstDay, lastDay), func(day string) *DailyUsage {
		usage := &DailyUsage{Day: day, Roles: map[UsageRole]*UsageTotals{}}
		for _, role := range UsageRoles() {
			usage.Roles[role] = &UsageTotals{}
		}
		dayMap[day] = usage
		return usage
	})
	for _, item := range items {
		if usage, found := dayMap[item.day]; found && !item.baseline {
			usage.Roles[item.role].add(item)
		}
	}
	return list
}

func topSessions(items []*usageItem, input *UsageInput) []*SessionUsage {
	groups := xslices.GroupBy(xslices.Filter(items, func(item *usageItem) bool { return item.sessionID != "" }), func(item *usageItem) string { return item.sessionID })
	list := make([]*SessionUsage, 0, len(groups))
	for sessionID, group := range groups {
		last := group[len(group)-1]
		usage := &SessionUsage{
			SessionID:     sessionID,
			Title:         input.SessionTitles[sessionID],
			BotAppID:      last.botAppID,
			BotName:       last.botName,
			CLI:           last.cli,
			Models:        slices.Sorted(slices.Values(xslices.Uniq(xslices.Map(group, func(item *usageItem) string { return item.model })))),
			DirectionID:   last.directionID,
			DirectionName: input.DirectionNames[last.directionID],
			IsKowalskiBot: last.role == UsageRoleKowalskiBot,
		}
		for _, item := range group {
			usage.add(item)
			usage.IsManagedTask = usage.IsManagedTask || item.managedTask
		}
		list = append(list, usage)
	}
	return xslices.Take(sortByCost(list, func(usage *SessionUsage) *UsageTotals { return &usage.UsageTotals }, func(usage *SessionUsage) string { return usage.SessionID }), topSessionsLimit)
}

func sessionIDOf(item *usageItem) (string, bool) {
	return item.sessionID, item.sessionID != ""
}

// sortByCost puts the most costly first, then the most tokens, then by name, so a report always lists alike.
func sortByCost[T any](list []T, totals func(T) *UsageTotals, name func(T) string) []T {
	slices.SortFunc(list, func(a, b T) int {
		return cmp.Or(
			cmp.Compare(totals(b).CostUSD, totals(a).CostUSD),
			cmp.Compare(totals(b).Tokens.Total(), totals(a).Tokens.Total()),
			cmp.Compare(name(a), name(b)),
		)
	})
	return list
}
