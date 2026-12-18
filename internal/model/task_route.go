package model

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// RouteAction is where a task goes: to a new thread, or to an earlier task of its direction whose session takes it on.
type RouteAction string

const (
	// RouteNewTask opens a new thread for the task.
	RouteNewTask RouteAction = "new_task"
	// RouteReuseActive hands the task to an open task, whose session lives on.
	RouteReuseActive RouteAction = "reuse_active"
	// RouteReopenClosed reopens a closed task and resumes its session for the task.
	RouteReopenClosed RouteAction = "reopen_closed"

	// routeClosedWindow is how long after it closed a task may still take a new task on.
	routeClosedWindow = 24 * time.Hour
	// routeCandidateLimit is how many tasks Kowalski weighs at most, the ones active last.
	routeCandidateLimit = 10
	// promptCacheWarmWindow is how long a session idles before its prompt cache, which lives an hour, may be gone.
	promptCacheWarmWindow = 55 * time.Minute
)

func RouteActions() []RouteAction {
	return []RouteAction{RouteNewTask, RouteReuseActive, RouteReopenClosed}
}

// RouteActionFor is how the task takes a new task on: an open task as it is, a closed one reopened.
func RouteActionFor(thread *ManagedThread) RouteAction {
	if thread.IsOpen() {
		return RouteReuseActive
	}
	return RouteReopenClosed
}

// BotRoute is where Kowalski sends a task, and why.
type BotRoute struct {
	Action RouteAction
	// Task is the task whose session takes the new task on, nil for a new task.
	Task *ManagedThread
	// Bot is the bot of the new task, or the bot of Task.
	Bot    *BotProfile
	Reason string
	// ByLLM says whether the LLM chose, which it skips when only one bot and no earlier task can take the task.
	ByLLM bool
	// Candidates are the earlier tasks Kowalski weighed, most recently active first; none without a direction.
	Candidates []*RouteCandidate
}

// SingleBotRoute is the route when only one bot and no earlier task can take the task.
func SingleBotRoute(bot *BotProfile, reason string) *BotRoute {
	return &BotRoute{Action: RouteNewTask, Bot: bot, Reason: reason}
}

// RouteCandidate is an earlier task of the direction whose session may take a new task on, with what decides it besides
// how close its work is: how warm the session's prompt cache is and how long its context has grown.
type RouteCandidate struct {
	Task *ManagedThread
	// LastActivityAt is when the session last worked: its newest message, or the activity Kowalski last read its usage
	// at.
	LastActivityAt time.Time
	Idle           time.Duration
	// Turns and Tokens are what the session used since it began; zero when Kowalski counted nothing.
	Turns  int64
	Tokens TokenCounts
	// Model is the model the session runs, empty when Kowalski counted nothing.
	Model string
}

// IsRouteCandidate says whether the task may take a new task of its direction on: an open task, or a task closed within
// a day whose session botmux can resume.
func IsRouteCandidate(thread *ManagedThread, now time.Time) bool {
	if thread.IsOpen() {
		return true
	}
	return thread.SessionID != "" && now.Sub(cmp.Or(thread.ClosedAt, thread.UpdatedAt)) <= routeClosedWindow
}

// NewRouteCandidate weighs the task from the newest message of its session, nil for none, and the usage Kowalski stored
// of the session; a session with neither counts as last active when the task last changed.
func NewRouteCandidate(thread *ManagedThread, newest *Message, snapshots []*SessionTokenSnapshot, now time.Time) *RouteCandidate {
	usage := readSessionUsage(newest, snapshots)
	candidate := &RouteCandidate{Task: thread, LastActivityAt: usage.lastActivityAt, Turns: usage.turns, Tokens: usage.tokens, Model: usage.model}
	if candidate.LastActivityAt.IsZero() {
		candidate.LastActivityAt = thread.UpdatedAt
	}
	candidate.Idle = max(0, now.Sub(candidate.LastActivityAt))
	return candidate
}

// sessionUsage is what Kowalski stored of a session's work: when it last worked, what it used since it began, and the
// read of its tokens Kowalski last stored.
type sessionUsage struct {
	lastActivityAt time.Time
	turns          int64
	tokens         TokenCounts
	// model is the model the session runs, empty when Kowalski counted nothing.
	model    string
	lastRead TokenRead
	botName  string
	title    string
}

// readSessionUsage reads the session's work from its newest message, nil for none, and the usage Kowalski stored of it.
// The usage counts with the session's activity it was read at, not with when it was stored, which is any time kow reads
// the session anew.
func readSessionUsage(newest *Message, snapshots []*SessionTokenSnapshot) sessionUsage {
	usage := sessionUsage{}
	if newest != nil {
		usage.lastActivityAt = newest.At
	}
	var current *SessionTokenSnapshot
	for _, snapshot := range snapshots {
		usage.turns += snapshot.Turns
		usage.tokens = usage.tokens.Add(snapshot.Tokens)
		if snapshot.LastRead.ActivityAt.After(usage.lastActivityAt) {
			usage.lastActivityAt = snapshot.LastRead.ActivityAt
		}
		// The snapshot of the model the session runs now keeps the session's turns.
		if current == nil || snapshot.Turns > current.Turns {
			current = snapshot
		}
	}
	if current != nil {
		usage.model, usage.lastRead, usage.botName, usage.title = current.Model, current.LastRead, current.BotName, current.Title
	}
	return usage
}

// CacheWarm says whether the session's prompt cache is likely still warm, so its next turn reads the context from the
// cache instead of writing it anew.
func (c *RouteCandidate) CacheWarm() bool {
	return c.Idle <= promptCacheWarmWindow
}

func (c *RouteCandidate) IdleMinutes() int {
	return int(c.Idle / time.Minute)
}

// RankRouteCandidates keeps the candidates active last, most recently active first.
func RankRouteCandidates(candidates []*RouteCandidate) []*RouteCandidate {
	ranked := slices.SortedStableFunc(slices.Values(candidates), func(a, b *RouteCandidate) int {
		return b.LastActivityAt.Compare(a.LastActivityAt)
	})
	return ranked[:min(len(ranked), routeCandidateLimit)]
}

// RouteChoice is what the LLM chose for a task: an action, and the candidate or the bot by its number from 1.
type RouteChoice struct {
	Action     string
	TaskNumber int
	BotNumber  int
	Reason     string
}

// Route maps the choice to the candidate or the bot it numbers, so it can not name one that is not there. A candidate
// is reused when it is open and reopened when it is closed, whatever action the LLM named, and with no candidates the
// task is a new one.
func (c *RouteChoice) Route(candidates []*RouteCandidate, profiles []*BotProfile) (*BotRoute, error) {
	action := RouteAction(cmp.Or(strings.TrimSpace(c.Action), string(RouteNewTask)))
	if !slices.Contains(RouteActions(), action) {
		return nil, fmt.Errorf("%w: unknown action %q", ErrBadRoute, c.Action)
	}
	route := &BotRoute{Action: RouteNewTask, Reason: strings.TrimSpace(c.Reason), ByLLM: true, Candidates: candidates}
	if action == RouteNewTask || len(candidates) == 0 {
		if c.BotNumber < 1 || c.BotNumber > len(profiles) {
			return nil, fmt.Errorf("%w: the LLM picked bot %d, which is not one of the %d bots", ErrBadRoute, c.BotNumber, len(profiles))
		}
		route.Bot = profiles[c.BotNumber-1]
		return route, nil
	}
	if c.TaskNumber < 1 || c.TaskNumber > len(candidates) {
		return nil, fmt.Errorf("%w: the LLM picked task %d, which is not one of the %d candidates", ErrBadRoute, c.TaskNumber, len(candidates))
	}
	task := candidates[c.TaskNumber-1].Task
	route.Action, route.Task, route.Bot = RouteActionFor(task), task, task.WorkerOf(profiles)
	return route, nil
}
