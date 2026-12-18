package model

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// ManagedThreadStatus is where a task Kowalski handed to a bot stands.
type ManagedThreadStatus string

const (
	// ManagedThreadActive is a task the bot works on.
	ManagedThreadActive ManagedThreadStatus = "active"
	// ManagedThreadWaitingUser is a task that waits for the user, whom only Kowalski asks.
	ManagedThreadWaitingUser ManagedThreadStatus = "waiting_user"
	// ManagedThreadCompleted is a delivered task whose session lives on until Kowalski recycles it.
	ManagedThreadCompleted ManagedThreadStatus = "completed"
	// ManagedThreadClosed is a task whose session Kowalski closed; nothing is sent to it any more.
	ManagedThreadClosed ManagedThreadStatus = "closed"

	taskStatusAll = "all"
)

// OpenManagedThreadStatuses are the statuses of the tasks that are not closed.
func OpenManagedThreadStatuses() []ManagedThreadStatus {
	return []ManagedThreadStatus{ManagedThreadActive, ManagedThreadWaitingUser, ManagedThreadCompleted}
}

func AllManagedThreadStatuses() []ManagedThreadStatus {
	return append(OpenManagedThreadStatuses(), ManagedThreadClosed)
}

// ParseManagedThreadStatuses reads the status filter of a task list: empty means the open tasks, all means every task.
func ParseManagedThreadStatuses(text string) ([]ManagedThreadStatus, error) {
	switch text = strings.TrimSpace(text); text {
	case "":
		return OpenManagedThreadStatuses(), nil
	case taskStatusAll:
		return AllManagedThreadStatuses(), nil
	}
	status := ManagedThreadStatus(text)
	if !slices.Contains(AllManagedThreadStatuses(), status) {
		return nil, fmt.Errorf("%w: %q", ErrUnknownTaskStatus, text)
	}
	return []ManagedThreadStatus{status}, nil
}

func (s ManagedThreadStatus) IsOpen() bool {
	return s != ManagedThreadClosed
}

// ManagedThread is a task Kowalski handed to a bot in a thread of the work chat: the user, Kowalski and the bot all
// see the thread, and the bot reports only there.
type ManagedThread struct {
	ID           int64
	DirectionID  int64
	ChatID       string
	ThreadRootID string
	ThreadID     string
	ThreadLink   string
	// SessionID is the bot's botmux session in the thread, empty until Kowalski sees the session.
	SessionID      string
	WorkerBotAppID string
	WorkerBotName  string
	TaskTitle      string
	TaskGoal       string
	// ExternalRef ties the task to an item outside Kowalski, such as an issue in a tracker; empty ties it to nothing.
	ExternalRef ExternalRef
	Status      ManagedThreadStatus
	// AutoRoundCount counts the rounds Kowalski answered or pushed back without the user since the user last replied.
	AutoRoundCount int
	// LastTriageMessageID is the last message of the bot Kowalski took up, so a message is taken up once.
	LastTriageMessageID string
	// CompletedAt is when the bot last delivered the task; a task taken back to work keeps it.
	CompletedAt time.Time
	ClosedAt    time.Time
	CloseReason string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NewManagedThread is the task once its thread is open in the chat.
func NewManagedThread(direction *Direction, start *TaskStart, worker *BotProfile, chatID string, thread *ThreadStart) *ManagedThread {
	now := time.Now()
	return &ManagedThread{
		DirectionID:    direction.ID,
		ChatID:         chatID,
		ThreadRootID:   thread.RootMessageID,
		ThreadID:       thread.ThreadID,
		ThreadLink:     thread.Link,
		WorkerBotAppID: worker.BotAppID,
		WorkerBotName:  worker.DisplayName(),
		TaskTitle:      start.Title,
		TaskGoal:       start.Goal,
		ExternalRef:    start.ExternalRef,
		Status:         ManagedThreadActive,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
}

func (t *ManagedThread) IsOpen() bool {
	return t.Status.IsOpen()
}

// IsWorkerSession says whether the session is the worker bot's in the task's thread: botmux runs one session per bot
// and thread, rooted at the thread's first message.
func (t *ManagedThread) IsWorkerSession(session *Session) bool {
	return session.RootMessageID == t.ThreadRootID && session.BotAppID == t.WorkerBotAppID
}

// Claim binds the worker's session to an open task that has none yet, taking the open session over a closed one and
// the newest of each, and returns it; it returns false when no session is the worker's.
func (t *ManagedThread) Claim(sessions []*Session) (*Session, bool) {
	if t.SessionID != "" || !t.IsOpen() {
		return nil, false
	}
	var best *Session
	for _, session := range sessions {
		if t.IsWorkerSession(session) && (best == nil || claimsBefore(session, best)) {
			best = session
		}
	}
	if best == nil {
		return nil, false
	}
	t.SessionID = best.ID
	if best.ThreadID != "" {
		t.ThreadID = best.ThreadID
	}
	if best.Link != "" {
		t.ThreadLink = best.Link
	}
	t.UpdatedAt = time.Now()
	return best, true
}

func claimsBefore(a, b *Session) bool {
	if a.Closed != b.Closed {
		return !a.Closed
	}
	return a.LastActivityAt.After(b.LastActivityAt)
}

// RecordSend takes a message Kowalski sends to the bot: a reply of the user ends the rounds Kowalski answered alone and
// takes a task waiting for the user back to active, and any message takes a delivered task back to work. A closed task
// takes nothing.
func (t *ManagedThread) RecordSend(kind SendKind) error {
	if !t.IsOpen() {
		return fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	if kind == SendUserReply {
		t.AutoRoundCount = 0
		if t.Status == ManagedThreadWaitingUser {
			t.Status = ManagedThreadActive
		}
	}
	t.resume()
	t.UpdatedAt = time.Now()
	return nil
}

// TakeHumanReply takes up a message of the bot the user already answered in the thread: Kowalski leaves it, the rounds
// Kowalski answered alone end, and the task is back at work.
func (t *ManagedThread) TakeHumanReply(messageID string) error {
	if !t.IsOpen() {
		return fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	t.LastTriageMessageID, t.AutoRoundCount = messageID, 0
	if t.Status == ManagedThreadWaitingUser {
		t.Status = ManagedThreadActive
	}
	t.resume()
	t.UpdatedAt = time.Now()
	return nil
}

// TakeUserWrote takes that the user wrote in the thread: the rounds Kowalski answered alone end and the task no longer
// waits for the user. It returns false when it changed nothing.
func (t *ManagedThread) TakeUserWrote() bool {
	if t.AutoRoundCount == 0 && t.Status != ManagedThreadWaitingUser {
		return false
	}
	t.AutoRoundCount = 0
	if t.Status == ManagedThreadWaitingUser {
		t.Status = ManagedThreadActive
	}
	t.UpdatedAt = time.Now()
	return true
}

// SameState says whether the task's status, rounds and the message Kowalski last took up are those of the other copy.
func (t *ManagedThread) SameState(other *ManagedThread) bool {
	return t.Status == other.Status && t.AutoRoundCount == other.AutoRoundCount && t.LastTriageMessageID == other.LastTriageMessageID
}

// Refer ties the task to the item outside Kowalski, or to none with an empty ref; a closed task takes a ref as well,
// since the ref says what the work was, not where the task stands.
func (t *ManagedThread) Refer(ref ExternalRef) {
	t.ExternalRef = ref
	t.UpdatedAt = time.Now()
}

// MarkTriaged records that Kowalski took up the bot's message and needs to do nothing about it.
func (t *ManagedThread) MarkTriaged(messageID string) error {
	if !t.IsOpen() {
		return fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	t.LastTriageMessageID = messageID
	t.UpdatedAt = time.Now()
	return nil
}

// Resume takes a delivered task back to work, as when the bot or the user wrote after the delivery, and returns false
// for a task that was not delivered.
func (t *ManagedThread) Resume() (bool, error) {
	if !t.IsOpen() {
		return false, fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	if !t.resume() {
		return false, nil
	}
	t.UpdatedAt = time.Now()
	return true, nil
}

// resume keeps CompletedAt, which then says when the bot last delivered the task.
func (t *ManagedThread) resume() bool {
	if t.Status != ManagedThreadCompleted {
		return false
	}
	t.Status = ManagedThreadActive
	return true
}

// HasMessageSince says whether the session wrote or received a message after the task was delivered.
func (t *ManagedThread) HasMessageSince(newest *Message) bool {
	return t.Status == ManagedThreadCompleted && newest != nil && newest.At.After(t.CompletedAt)
}

// RecordAutoRound counts a round Kowalski took up without the user, once per message of the bot, and returns false for
// a message it already took up.
func (t *ManagedThread) RecordAutoRound(messageID string) (bool, error) {
	if !t.IsOpen() {
		return false, fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	if messageID != "" && messageID == t.LastTriageMessageID {
		return false, nil
	}
	t.LastTriageMessageID = messageID
	t.AutoRoundCount++
	t.UpdatedAt = time.Now()
	return true, nil
}

// WaitForUser marks the task as waiting for the user about the bot's message, which Kowalski took up; an empty message
// id keeps the one taken up before.
func (t *ManagedThread) WaitForUser(messageID string) error {
	if !t.IsOpen() {
		return fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	t.Status = ManagedThreadWaitingUser
	t.LastTriageMessageID = cmp.Or(messageID, t.LastTriageMessageID)
	t.UpdatedAt = time.Now()
	return nil
}

// Complete marks the task delivered with the bot's message, which Kowalski took up; its session lives on until
// RecycleAt. An empty message id keeps the one taken up before.
func (t *ManagedThread) Complete(messageID string, now time.Time) error {
	if !t.IsOpen() {
		return fmt.Errorf("task %d: %w", t.ID, ErrTaskClosed)
	}
	if t.Status != ManagedThreadCompleted {
		t.Status, t.CompletedAt = ManagedThreadCompleted, now
	}
	t.LastTriageMessageID = cmp.Or(messageID, t.LastTriageMessageID)
	t.UpdatedAt = now
	return nil
}

// Reopen takes a delivered or closed task back to work, as when the user hands its session new work: the task forgets
// its delivery and its closing, so neither the recycling nor the triage takes the old delivery for the new work, and
// the rounds Kowalski answered alone start over. It returns false for a task at work, which it leaves as it is.
func (t *ManagedThread) Reopen(now time.Time) bool {
	if t.Status != ManagedThreadCompleted && t.Status != ManagedThreadClosed {
		return false
	}
	t.Status, t.AutoRoundCount = ManagedThreadActive, 0
	t.CompletedAt, t.ClosedAt, t.CloseReason = time.Time{}, time.Time{}, ""
	t.UpdatedAt = now
	return true
}

// WorkerOf is the profile of the task's bot among the profiles; a bot that left them keeps the app id and the name the
// task stored.
func (t *ManagedThread) WorkerOf(profiles []*BotProfile) *BotProfile {
	if profile, found := xslices.Find(profiles, func(p *BotProfile) bool { return p.BotAppID == t.WorkerBotAppID }); found {
		return profile
	}
	return &BotProfile{BotAppID: t.WorkerBotAppID, Name: t.WorkerBotName}
}

// RecycleAt is when Kowalski closes a delivered task, zero for a task not delivered.
func (t *ManagedThread) RecycleAt(delay time.Duration) time.Time {
	if t.Status != ManagedThreadCompleted || t.CompletedAt.IsZero() {
		return time.Time{}
	}
	return t.CompletedAt.Add(delay)
}

// Close closes the task for the reason, and returns false for a task already closed, which keeps its first reason.
func (t *ManagedThread) Close(reason string, now time.Time) bool {
	if !t.IsOpen() {
		return false
	}
	t.Status, t.ClosedAt, t.CloseReason, t.UpdatedAt = ManagedThreadClosed, now, strings.TrimSpace(reason), now
	return true
}

// ManagedThreadQuery selects tasks; a zero DirectionID means every direction, and Unclaimed only the tasks without a
// session.
type ManagedThreadQuery struct {
	DirectionID int64
	Statuses    []ManagedThreadStatus
	Unclaimed   bool
}

// TaskClosure is what closing a task did.
type TaskClosure struct {
	Thread *ManagedThread
	// AlreadyClosed is a task that was closed before, which closing leaves as it was.
	AlreadyClosed bool
	// SessionClosed says whether botmux closed the bot's session; false when the task had no session or botmux had
	// already closed it.
	SessionClosed bool
	// ClosedItems counts the decision items of the session that were pending.
	ClosedItems int
}

// TaskStarted is a task whose thread is open, with the route when Kowalski picked the bot.
type TaskStarted struct {
	Thread *ManagedThread
	Route  *BotRoute
}

// RecycleReport is what one pass over the delivered tasks did.
type RecycleReport struct {
	// Closed are the tasks closed since no one wrote for the recycle delay after the delivery.
	Closed []*TaskClosure
	// Resumed are the tasks taken back to work since someone wrote after the delivery.
	Resumed []*ManagedThread
}

// AutoRecycleReason is why Kowalski closes a delivered task no one wrote in for the recycle delay.
const AutoRecycleReason = "交付完成无追问，自动回收"

// TaskReopening is what reopening a task did.
type TaskReopening struct {
	Thread *ManagedThread
	// From is the status the task had; a task that was at work keeps it.
	From ManagedThreadStatus
	// SessionResumed says whether botmux resumed the task's closed session; false when the task was not closed, had no
	// session, or botmux had no closed session with its id.
	SessionResumed bool
}

// Reopened says whether the task went back to work, which only a delivered or a closed task does.
func (r *TaskReopening) Reopened() bool {
	return r.From != r.Thread.Status
}

// TaskSend is a message Kowalski posts to the bot of a task.
type TaskSend struct {
	Kind SendKind
	Text string
	// Reopen takes a delivered or closed task back to work before the message goes out, resuming a closed session;
	// without it a closed task takes no message.
	Reopen bool
}

// TaskSent is a message Kowalski posted to the bot of a task.
type TaskSent struct {
	Thread    *ManagedThread
	Kind      SendKind
	MessageID string
	// Reopening is what the send reopened first, nil when it was not asked to.
	Reopening *TaskReopening
	// HandledItems counts the decision items of the session that were pending when the user's reply went out.
	HandledItems int
}
