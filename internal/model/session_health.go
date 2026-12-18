package model

import (
	"cmp"
	"fmt"
	"strings"
	"time"
)

const (
	// handoffTurnLimit and handoffCacheReadLimit are where a session's context is long enough that every turn rereads
	// a heavy history and its attention thins out.
	handoffTurnLimit      = 60
	handoffCacheReadLimit = 30_000_000
	// handoffColdTurnLimit is where a session whose prompt cache went cold costs more to wake than a new task with a
	// brief of its work.
	handoffColdTurnLimit = 30
	// handoffStuckIdle is how long a session Kowalski last read at work may stay quiet before it likely hangs.
	handoffStuckIdle = 15 * time.Minute
)

// HandoffReason is why a session's work should go on in a new task instead of in the session.
type HandoffReason string

const (
	// HandoffUnmanaged is a session no task of Kowalski runs, so Kowalski can not post to it.
	HandoffUnmanaged HandoffReason = "unmanaged"
	// HandoffBloated is a session whose context grew long.
	HandoffBloated HandoffReason = "bloated"
	// HandoffCold is a session of medium or long context whose prompt cache went cold.
	HandoffCold HandoffReason = "cold"
	// HandoffStuck is a session that was at work when Kowalski last read it and stayed quiet since.
	HandoffStuck HandoffReason = "stuck"
)

// SessionHealth is what Kowalski stored of a session: whether a task of Kowalski runs it, how long its context grew and
// how long it idled, which tell whether its work should go on in the session or in a new task.
type SessionHealth struct {
	SessionID string
	// Direction is the direction of the session's task, else the one the session is in; nil for none.
	Direction *Direction
	BotName   string
	Title     string
	// Task is the newest task bound to the session, nil when no task of Kowalski runs it.
	Task           *ManagedThread
	Turns          int64
	Tokens         TokenCounts
	LastActivityAt time.Time
	Idle           time.Duration
	// ReadWhileWorking says the session was at work when Kowalski last read its tokens.
	ReadWhileWorking bool
}

// NewSessionHealth reads the session's health from its task, nil for none, the newest message of the session, nil for
// none, and the usage Kowalski stored of it; a session with no message and no usage counts as last active when its task
// last changed.
func NewSessionHealth(sessionID string, task *ManagedThread, newest *Message, snapshots []*SessionTokenSnapshot, now time.Time) *SessionHealth {
	usage := readSessionUsage(newest, snapshots)
	health := &SessionHealth{
		SessionID:        sessionID,
		BotName:          usage.botName,
		Title:            usage.title,
		Task:             task,
		Turns:            usage.turns,
		Tokens:           usage.tokens,
		LastActivityAt:   usage.lastActivityAt,
		ReadWhileWorking: usage.lastRead.Working,
	}
	if task != nil {
		health.BotName = cmp.Or(health.BotName, task.WorkerBotName)
		health.Title = cmp.Or(task.TaskTitle, health.Title)
		if health.LastActivityAt.IsZero() {
			health.LastActivityAt = task.UpdatedAt
		}
	}
	if !health.LastActivityAt.IsZero() {
		health.Idle = max(0, now.Sub(health.LastActivityAt))
	}
	return health
}

// IsManaged says whether a task of Kowalski runs the session, so Kowalski can post to it.
func (h *SessionHealth) IsManaged() bool {
	return h.Task != nil
}

// CacheWarm says whether the session's prompt cache is likely still warm, by the window routing weighs it with.
func (h *SessionHealth) CacheWarm() bool {
	return h.Idle <= promptCacheWarmWindow
}

func (h *SessionHealth) IdleMinutes() int {
	return int(h.Idle / time.Minute)
}

// Summary says who ran the session, how long it grew and idled, and whether a task of Kowalski runs it.
func (h *SessionHealth) Summary() string {
	managed := "非托管会话"
	if h.Task != nil {
		managed = fmt.Sprintf("托管任务 #%d，%s", h.Task.ID, h.Task.Status)
	}
	return fmt.Sprintf("%s，%d 轮，闲置 %d 分钟，%s", cmp.Or(h.BotName, "未知 Bot"), h.Turns, h.IdleMinutes(), managed)
}

// HandoffReasons are why the session's work should go on in a new task, none when it can go on in the session.
func (h *SessionHealth) HandoffReasons() []HandoffReason {
	var reasons []HandoffReason
	if !h.IsManaged() {
		reasons = append(reasons, HandoffUnmanaged)
	}
	if h.Turns > handoffTurnLimit || h.Tokens.CacheRead > handoffCacheReadLimit {
		reasons = append(reasons, HandoffBloated)
	}
	if !h.CacheWarm() && h.Turns > handoffColdTurnLimit {
		reasons = append(reasons, HandoffCold)
	}
	if h.ReadWhileWorking && h.Idle >= handoffStuckIdle {
		reasons = append(reasons, HandoffStuck)
	}
	return reasons
}

func (h *SessionHealth) HandoffRecommended() bool {
	return len(h.HandoffReasons()) > 0
}

// HandoffReasonText says why the session's work should go on in a new task, for the user; empty when it should not.
func (h *SessionHealth) HandoffReasonText() string {
	var parts []string
	for _, reason := range h.HandoffReasons() {
		switch reason {
		case HandoffUnmanaged:
			parts = append(parts, "不是 Kowalski 托管的任务会话，Kowalski 不能往里发消息")
		case HandoffBloated:
			parts = append(parts, fmt.Sprintf("上下文过长（%d 轮，cache_read %s tokens）", h.Turns, formatTokenCount(h.Tokens.CacheRead)))
		case HandoffCold:
			parts = append(parts, fmt.Sprintf("缓存已冷（闲置 %d 分钟）且已有 %d 轮", h.IdleMinutes(), h.Turns))
		case HandoffStuck:
			parts = append(parts, fmt.Sprintf("上次读到时还在工作，之后 %d 分钟没有动静，可能卡住了", h.IdleMinutes()))
		}
	}
	return strings.Join(parts, "；")
}

// formatTokenCount writes a token count in millions above a million, else as it is.
func formatTokenCount(count int64) string {
	if count >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(count)/1_000_000)
	}
	return fmt.Sprintf("%d", count)
}
