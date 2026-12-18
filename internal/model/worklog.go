package model

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	// WorklogWindowCustom names a worklog of the days the user gave.
	WorklogWindowCustom = "custom"
	// DefaultWorklogWindow is the window of a worklog that names none.
	DefaultWorklogWindow = UsageWindowToday

	// firstPromptEffort is what the user spends writing the first prompt of a session, the task it starts.
	firstPromptEffort = 5 * time.Minute
	// followUpEffortCap caps what the user spends on a prompt after the session answered: reading the answer and
	// writing back. A longer wait is the user away, not at work.
	followUpEffortCap = 10 * time.Minute
	// inFlightEffortCap caps what the user spends on a prompt sent before the session answered the one before.
	inFlightEffortCap = 2 * time.Minute
	// agentGapCap caps each step of a session's turn, so a machine asleep or a missed message counts no long run.
	agentGapCap = 30 * time.Minute

	// UnassignedDirectionName names the sessions of no direction in a worklog.
	UnassignedDirectionName  = "未归类"
	worklogSummaryMaxLetters = 120
)

var ErrBadWorklogRange = errors.New("worklog days must be YYYY-MM-DD, with from no later than to")

// WorklogRange is the local days a worklog covers, both included; FirstDay is empty for every day up to LastDay.
type WorklogRange struct {
	// Window is the usage window the days come from, or WorklogWindowCustom for days the user gave.
	Window   string
	FirstDay string
	LastDay  string
	Location *time.Location
}

// NewWorklogRange reads the days of a worklog ending in the location of now: from and to, when either is given, else
// the window, today when it is empty. A to alone covers that day; a from alone runs to today.
func NewWorklogRange(window, from, to string, now time.Time) (*WorklogRange, error) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	loc := now.Location()
	if from == "" && to == "" {
		parsed := DefaultWorklogWindow
		if text := strings.TrimSpace(window); text != "" {
			var err error
			if parsed, err = ParseUsageWindow(text); err != nil {
				return nil, err
			}
		}
		return &WorklogRange{Window: string(parsed), FirstDay: parsed.FirstDay(now), LastDay: UsageDay(now), Location: loc}, nil
	}
	to = cmp.Or(to, UsageDay(now))
	from = cmp.Or(from, to)
	for _, day := range []string{from, to} {
		if _, err := time.ParseInLocation(time.DateOnly, day, loc); err != nil {
			return nil, fmt.Errorf("%w: %q", ErrBadWorklogRange, day)
		}
	}
	if from > to {
		return nil, fmt.Errorf("%w: %s is after %s", ErrBadWorklogRange, from, to)
	}
	return &WorklogRange{Window: WorklogWindowCustom, FirstDay: from, LastDay: to, Location: loc}, nil
}

// Bounded says whether the range starts on a given day.
func (r *WorklogRange) Bounded() bool {
	return r.FirstDay != ""
}

// Start is the first moment of the range, zero for every day.
func (r *WorklogRange) Start() time.Time {
	if !r.Bounded() {
		return time.Time{}
	}
	return r.midnight(r.FirstDay, 0)
}

// End is the first moment after the range.
func (r *WorklogRange) End() time.Time {
	return r.midnight(r.LastDay, 1)
}

func (r *WorklogRange) midnight(day string, addDays int) time.Time {
	at, _ := time.ParseInLocation(time.DateOnly, day, r.Location)
	return time.Date(at.Year(), at.Month(), at.Day()+addDays, 0, 0, 0, 0, r.Location)
}

// Contains says whether the moment falls on a day of the range.
func (r *WorklogRange) Contains(at time.Time) bool {
	return r.ContainsDay(r.Day(at))
}

func (r *WorklogRange) ContainsDay(day string) bool {
	return day >= r.FirstDay && day <= r.LastDay
}

// Day is the local day of the moment, in the range's location.
func (r *WorklogRange) Day(at time.Time) string {
	return UsageDay(at.In(r.Location))
}

// Days lists every day of a bounded range, and nothing for every day.
func (r *WorklogRange) Days() []string {
	if !r.Bounded() {
		return nil
	}
	return daysBetween(r.FirstDay, r.LastDay)
}

// EffortSource says where the effort of a session on a day comes from.
type EffortSource string

const (
	// EffortEstimated is effort Kowalski reckoned from the messages it stored.
	EffortEstimated EffortSource = "estimated"
	// EffortExternal is effort the worklog source command measured.
	EffortExternal EffortSource = "external"
	// EffortMixed is a session some of whose days are estimated and some measured.
	EffortMixed EffortSource = "mixed"
)

// WorkMessage is what the worklog reads of a stored message: who sent it, when, whether it ends the session's turn,
// and the start of its text, enough to tell a message Kowalski passed on by its mark.
type WorkMessage struct {
	ID     string
	Sender string
	At     time.Time
	// Final marks a session message that ends its turn.
	Final bool
	Text  string
}

// EffortSession is a session's messages up to the end of a worklog, oldest first, with what tells the user's prompts
// from the automated ones.
type EffortSession struct {
	SessionID string
	// AgentSubSession is a session another agent started for its own work, whose prompts are not the user's.
	AgentSubSession bool
	// ManagedTask is a session Kowalski handed a task to, where a bot message that passes the user's reply on is the
	// user's prompt.
	ManagedTask bool
	Messages    []*WorkMessage
}

// IsUserPrompt says whether the message is the user prompting the session: the user's own message, or the user's
// reply Kowalski passed on to a task's session. Nothing in a session another agent started is the user's.
func (s *EffortSession) IsUserPrompt(message *WorkMessage) bool {
	if s.AgentSubSession {
		return false
	}
	switch message.Sender {
	case SenderHuman:
		return true
	case SenderBot:
		kind, marked := SendKindOf(message.Text)
		return s.ManagedTask && marked && kind == SendUserReply
	}
	return false
}

// SessionDayEffort is what the user and the session spent on one local day.
type SessionDayEffort struct {
	Day       string
	SessionID string
	EffortTotals
	Source EffortSource
	// WorkName is what the worklog source command calls the session's work, empty when it named none.
	WorkName string
}

// EffortTotals are what the user and the agents spent, and how often the user prompted.
type EffortTotals struct {
	User         time.Duration
	Agent        time.Duration
	Interactions int
}

func (t *EffortTotals) add(other EffortTotals) {
	t.User += other.User
	t.Agent += other.Agent
	t.Interactions += other.Interactions
}

// IsZero says whether no one spent anything.
func (t EffortTotals) IsZero() bool {
	return t == EffortTotals{}
}

// LeverageRatio is how many hours the agents ran for each hour of the user's, 0 when the user spent nothing.
func (t EffortTotals) LeverageRatio() float64 {
	if t.User <= 0 {
		return 0
	}
	return float64(t.Agent) / float64(t.User)
}

// EstimateEffort reckons the session's effort by local day in loc from its messages:
//
//   - The user's first prompt of the session costs the user five minutes, the task it starts.
//   - A later prompt after the session answered costs the time since that answer, at most ten minutes.
//   - A later prompt before the session answered costs the time since the prompt before, at most two minutes.
//   - Each prompt of the user counts one interaction; a prompt no user wrote counts neither time nor an interaction.
//   - The session runs from each message it receives to its last answer before the next one, each step at most thirty
//     minutes, counted on the day of the answer.
//
// It returns the days with effort, oldest first.
func EstimateEffort(session *EffortSession, loc *time.Location) []*SessionDayEffort {
	messages := slices.SortedStableFunc(slices.Values(session.Messages), func(a, b *WorkMessage) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID))
	})
	dayMap := map[string]*SessionDayEffort{}
	on := func(at time.Time) *EffortTotals {
		day := UsageDay(at.In(loc))
		effort, found := dayMap[day]
		if !found {
			effort = &SessionDayEffort{Day: day, SessionID: session.SessionID, Source: EffortEstimated}
			dayMap[day] = effort
		}
		return &effort.EffortTotals
	}
	var (
		prompted, answered bool
		lastPromptAt       time.Time
		lastAnswerAt       time.Time
		// stepFrom is when the turn's last step began: the message the session received, or its last answer.
		stepFrom time.Time
	)
	for _, message := range messages {
		if message.Sender == SenderSession {
			if !stepFrom.IsZero() {
				on(message.At).Agent += cappedSince(stepFrom, message.At, agentGapCap)
			}
			stepFrom, lastAnswerAt, answered = message.At, message.At, true
			continue
		}
		stepFrom = message.At
		if !session.IsUserPrompt(message) {
			continue
		}
		effort := on(message.At)
		effort.Interactions++
		switch {
		case !prompted:
			effort.User += firstPromptEffort
		case answered:
			effort.User += cappedSince(lastAnswerAt, message.At, followUpEffortCap)
		default:
			effort.User += cappedSince(lastPromptAt, message.At, inFlightEffortCap)
		}
		prompted, answered, lastPromptAt = true, false, message.At
	}
	days := slices.SortedFunc(maps.Values(dayMap), func(a, b *SessionDayEffort) int { return cmp.Compare(a.Day, b.Day) })
	return xslices.Reject(days, func(effort *SessionDayEffort) bool { return effort.IsZero() })
}

func cappedSince(from, to time.Time, limit time.Duration) time.Duration {
	return min(limit, max(0, to.Sub(from)))
}

// ExternalEffort is what the worklog source command measured of a session on a local day.
type ExternalEffort struct {
	Day       string
	SessionID string
	EffortTotals
	WorkName string
}

// EffortSessionFacts say what Kowalski knows of the sessions whose effort it merges.
type EffortSessionFacts struct {
	// Known says whether Kowalski observed the session; a measure of any other session is left out, so the worklog
	// counts the sessions Kowalski counts everywhere else.
	Known func(sessionID string) bool
	// AgentSubSession says whether another agent started the session for its own work.
	AgentSubSession func(sessionID string) bool
}

// MergeEffort takes the measure of a session's day over the estimate: the agents' time and the work's name always, and
// the user's time and interactions unless another agent started the session, whose prompts are not the user's. A
// measure of a day Kowalski estimated nothing for adds that day. It returns the days by day and session.
func MergeEffort(estimated []*SessionDayEffort, external []*ExternalEffort, facts EffortSessionFacts) []*SessionDayEffort {
	type key struct{ day, sessionID string }
	merged := xslices.ToMap(estimated, func(effort *SessionDayEffort) (key, *SessionDayEffort) {
		return key{effort.Day, effort.SessionID}, effort
	})
	for _, measure := range external {
		if !facts.Known(measure.SessionID) {
			continue
		}
		effort := &SessionDayEffort{
			Day:          measure.Day,
			SessionID:    measure.SessionID,
			EffortTotals: measure.EffortTotals,
			Source:       EffortExternal,
			WorkName:     measure.WorkName,
		}
		if facts.AgentSubSession(measure.SessionID) {
			effort.User, effort.Interactions = 0, 0
		}
		merged[key{measure.Day, measure.SessionID}] = effort
	}
	return slices.SortedFunc(maps.Values(merged), func(a, b *SessionDayEffort) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.SessionID, b.SessionID))
	})
}

// WorklogSessionInfo is what the worklog shows of a session besides its effort.
type WorklogSessionInfo struct {
	// Title is the session's own title, empty when Kowalski knows none.
	Title string
	// Task is the newest task Kowalski handed the session, nil for none.
	Task    *ManagedThread
	BotName string
	// NodeID is the kow node whose machine runs the session, empty for this machine.
	NodeID string
	// LatestSummary is the start of the session's newest answer, empty when it gave none.
	LatestSummary string
}

// WorklogInput is what a worklog adds up.
type WorklogInput struct {
	Range *WorklogRange
	// Efforts are the sessions' days, merged with the measures; days outside the range are left out.
	Efforts []*SessionDayEffort
	// Sessions are what the worklog shows of each session, by session id.
	Sessions map[string]*WorklogSessionInfo
	// SessionDirectionIDs are the directions the sessions are in now.
	SessionDirectionIDs map[string]int64
	Directions          []*Direction
	// UsageRows are the sessions' usage by day; the days outside the range and the baselines are left out.
	UsageRows                []*SessionUsageRow
	Prices                   *PriceTable
	Impact                   *MissionImpact
	SyncConfigured           bool
	ExternalSourceConfigured bool
	Warnings                 []string
}

// WorklogReport is what the user and the agents spent over a range, and what Kowalski did in the user's place.
type WorklogReport struct {
	Range                    *WorklogRange
	SyncConfigured           bool
	ExternalSourceConfigured bool
	Warnings                 []string
	Totals                   *WorklogTotals
	Impact                   *MissionImpact
	Daily                    []*DailyWorklog
	ByDirection              []*DirectionWorklog
}

type WorklogTotals struct {
	EffortTotals
	// ActiveSessions and ActiveDirections are the sessions with effort in the range and their directions.
	ActiveSessions   int
	ActiveDirections int
	// ExternalSessions are the active sessions with a measured day; EstimatedSessions are the others.
	ExternalSessions  int
	EstimatedSessions int
	Tokens            int64
	CostUSD           float64
}

type DailyWorklog struct {
	Day string
	EffortTotals
	ActiveSessions   int
	ActiveDirections int
}

// DirectionWorklog is one direction's sessions; DirectionID 0 is the sessions of no direction.
type DirectionWorklog struct {
	DirectionID int64
	Name        string
	ExternalRef ExternalRef
	EffortTotals
	Tokens  int64
	CostUSD float64
	Items   []*SessionWorklog
}

// SessionWorklog is one session's effort and usage in the range, with its task if Kowalski handed it one.
type SessionWorklog struct {
	SessionID string
	// TaskID is 0 for a session that runs no task.
	TaskID      int64
	Title       string
	ExternalRef ExternalRef
	// Status is the task's status, empty for a session that runs no task.
	Status        string
	BotName       string
	NodeID        string
	Source        EffortSource
	LatestSummary string
	EffortTotals
	Tokens  int64
	CostUSD float64

	directionID int64
	activeDays  []string
}

// BuildWorklog adds up the efforts and the usage of the range by day and by direction. A session counts for the
// direction it is in now, else for its task's; it shows when it has effort or usage in the range, and counts as active
// only with effort.
func BuildWorklog(input *WorklogInput) *WorklogReport {
	report := &WorklogReport{
		Range:                    input.Range,
		SyncConfigured:           input.SyncConfigured,
		ExternalSourceConfigured: input.ExternalSourceConfigured,
		Warnings:                 append([]string{}, input.Warnings...),
		Totals:                   &WorklogTotals{},
		Impact:                   input.Impact,
	}
	sessionMap := map[string]*SessionWorklog{}
	session := func(sessionID string) *SessionWorklog {
		if found, ok := sessionMap[sessionID]; ok {
			return found
		}
		created := input.newSessionWorklog(sessionID)
		sessionMap[sessionID] = created
		return created
	}
	sourcesMap := map[string][]EffortSource{}
	dayMap := map[string]*DailyWorklog{}
	daySessionsMap := map[string][]*SessionWorklog{}
	for _, effort := range input.Efforts {
		if !input.Range.ContainsDay(effort.Day) || effort.IsZero() {
			continue
		}
		item := session(effort.SessionID)
		item.add(effort.EffortTotals)
		item.Title = cmp.Or(item.Title, effort.WorkName)
		item.activeDays = append(item.activeDays, effort.Day)
		sourcesMap[effort.SessionID] = append(sourcesMap[effort.SessionID], effort.Source)
		day, found := dayMap[effort.Day]
		if !found {
			day = &DailyWorklog{Day: effort.Day}
			dayMap[effort.Day] = day
		}
		day.add(effort.EffortTotals)
		daySessionsMap[effort.Day] = append(daySessionsMap[effort.Day], item)
	}
	for _, row := range input.UsageRows {
		if row.IsBaseline || !input.Range.ContainsDay(row.Day) || row.Tokens.IsZero() {
			continue
		}
		item := session(row.SessionID)
		item.Tokens += row.Tokens.Total()
		if price, priced := input.Prices.Match(row.Model); priced {
			item.CostUSD += price.Cost(row.Tokens)
		}
	}
	directionIDs := xslices.Map(input.Directions, func(direction *Direction) int64 { return direction.ID })
	for sessionID, item := range sessionMap {
		item.Source = effortSourceOf(sourcesMap[sessionID])
		item.Title = cmp.Or(item.Title, shortSessionID(sessionID))
		if !slices.Contains(directionIDs, item.directionID) {
			item.directionID = 0
		}
	}
	report.Daily = input.daily(dayMap, daySessionsMap)
	report.ByDirection = input.byDirection(slices.Collect(maps.Values(sessionMap)))
	report.Totals = worklogTotals(report.ByDirection)
	if report.Impact != nil {
		report.Impact.Leverage = LeverageImpact{
			EffortTotals:     report.Totals.EffortTotals,
			ActiveSessions:   report.Totals.ActiveSessions,
			ActiveDirections: report.Totals.ActiveDirections,
		}
	}
	return report
}

func (input *WorklogInput) newSessionWorklog(sessionID string) *SessionWorklog {
	item := &SessionWorklog{SessionID: sessionID, directionID: input.SessionDirectionIDs[sessionID]}
	info := input.Sessions[sessionID]
	if info == nil {
		return item
	}
	item.Title, item.BotName, item.NodeID, item.LatestSummary = info.Title, info.BotName, info.NodeID, info.LatestSummary
	if task := info.Task; task != nil {
		item.TaskID, item.ExternalRef, item.Status = task.ID, task.ExternalRef, string(task.Status)
		item.Title = cmp.Or(task.TaskTitle, item.Title)
		item.BotName = cmp.Or(item.BotName, task.WorkerBotName)
		item.directionID = cmp.Or(item.directionID, task.DirectionID)
	}
	return item
}

func (input *WorklogInput) daily(dayMap map[string]*DailyWorklog, daySessionsMap map[string][]*SessionWorklog) []*DailyWorklog {
	days := input.Range.Days()
	if days == nil {
		days = slices.Sorted(maps.Keys(dayMap))
	}
	return xslices.Map(days, func(day string) *DailyWorklog {
		daily := cmp.Or(dayMap[day], &DailyWorklog{Day: day})
		sessions := daySessionsMap[day]
		daily.ActiveSessions = len(xslices.Uniq(xslices.Map(sessions, func(item *SessionWorklog) string { return item.SessionID })))
		daily.ActiveDirections = countDirections(sessions)
		return daily
	})
}

func (input *WorklogInput) byDirection(sessions []*SessionWorklog) []*DirectionWorklog {
	directionMap := xslices.ToMap(input.Directions, func(direction *Direction) (int64, *Direction) { return direction.ID, direction })
	groups := xslices.GroupBy(sessions, func(item *SessionWorklog) int64 { return item.directionID })
	list := make([]*DirectionWorklog, 0, len(groups))
	for directionID, items := range groups {
		worklog := &DirectionWorklog{DirectionID: directionID, Name: UnassignedDirectionName}
		if direction := directionMap[directionID]; direction != nil {
			worklog.Name, worklog.ExternalRef = direction.Name, direction.ExternalRef
		}
		for _, item := range items {
			worklog.add(item.EffortTotals)
			worklog.Tokens += item.Tokens
			worklog.CostUSD += item.CostUSD
		}
		worklog.Items = slices.SortedFunc(slices.Values(items), func(a, b *SessionWorklog) int {
			return cmp.Or(compareEffort(a.EffortTotals, b.EffortTotals), cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(a.SessionID, b.SessionID))
		})
		list = append(list, worklog)
	}
	slices.SortFunc(list, func(a, b *DirectionWorklog) int {
		return cmp.Or(compareEffort(a.EffortTotals, b.EffortTotals), cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(a.Name, b.Name))
	})
	return list
}

// compareEffort orders more effort first.
func compareEffort(a, b EffortTotals) int {
	return cmp.Compare(b.User+b.Agent, a.User+a.Agent)
}

func worklogTotals(directions []*DirectionWorklog) *WorklogTotals {
	totals := &WorklogTotals{}
	var active []*SessionWorklog
	for _, direction := range directions {
		totals.add(direction.EffortTotals)
		totals.Tokens += direction.Tokens
		totals.CostUSD += direction.CostUSD
		active = append(active, xslices.Filter(direction.Items, func(item *SessionWorklog) bool { return len(item.activeDays) > 0 })...)
	}
	totals.ActiveSessions = len(active)
	totals.ActiveDirections = countDirections(active)
	totals.EstimatedSessions = xslices.CountBy(active, func(item *SessionWorklog) bool { return item.Source == EffortEstimated })
	totals.ExternalSessions = totals.ActiveSessions - totals.EstimatedSessions
	return totals
}

// countDirections counts the directions of the sessions, the sessions of no direction left out.
func countDirections(sessions []*SessionWorklog) int {
	ids := xslices.Uniq(xslices.Map(sessions, func(item *SessionWorklog) int64 { return item.directionID }))
	return xslices.CountBy(ids, func(id int64) bool { return id != 0 })
}

func effortSourceOf(sources []EffortSource) EffortSource {
	switch uniq := xslices.Uniq(sources); {
	case len(uniq) == 1:
		return uniq[0]
	case len(uniq) > 1:
		return EffortMixed
	}
	return EffortEstimated
}

func shortSessionID(sessionID string) string {
	return "会话 " + sessionID[:min(len(sessionID), 8)]
}

// LatestSummaryOf is the start of a session's answer as the worklog shows it.
func LatestSummaryOf(text string) string {
	return AbbreviateText(strings.Join(strings.Fields(text), " "), worklogSummaryMaxLetters)
}
