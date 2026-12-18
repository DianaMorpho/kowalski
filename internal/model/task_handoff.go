package model

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// HandoffTailReadLimit is how many of the source session's newest messages Kowalski reads to pick the tail from,
	// and HandoffFinalReadLimit how many of its newest final answers.
	HandoffTailReadLimit  = 40
	HandoffFinalReadLimit = 4

	handoffTailMessages      = 16
	handoffTailMaxLetters    = 16000
	handoffFinalMaxLetters   = 4000
	handoffHumanMaxLetters   = 2000
	handoffMessageMaxLetters = 1500
	handoffMessageMinLetters = 200
	// handoffFallbackFinals is how many final answers the brief built without the LLM quotes, each cut to
	// handoffFallbackExcerptLetters.
	handoffFallbackFinals         = 2
	handoffFallbackExcerptLetters = 600
	handoffTimeLayout             = "2006-01-02 15:04"

	handoffSenderUser   = "user"
	handoffSenderWorker = "worker"
	handoffSenderBot    = "bot"

	// DefaultCollisionGuard is what keeps the new task from repeating what the source session did or still does.
	DefaultCollisionGuard = "接手后先只读核查源会话在途的单据、发布、变更和任务的当前状态，确认没有重复再动手；严禁重复建单或重复修改。"
	emptyBriefPart        = "（无）"
)

// TaskHandoff hands the work of a session, whether a task of Kowalski runs it or not, to a new task that starts with a
// brief of the work, so the work goes on without waking a long, cold or stuck session.
type TaskHandoff struct {
	// From is the source: a task's id, the root message id of its thread, or a session id.
	From string
	Goal string
	// Direction is the new task's direction; empty takes the source's.
	Direction    string
	Title        string
	BotRef       string
	WorkingDir   string
	ExtraContext string
	// ExternalRef ties the new task to an item outside Kowalski; empty takes the source task's.
	ExternalRef ExternalRef
	// CloseSource closes the source task once the new task is open.
	CloseSource bool
	// DryRun reads the source, distills the brief and picks the bot, but opens no thread and closes nothing.
	DryRun bool
}

func NewTaskHandoff(from, goal, direction, title, botRef, workingDir, extraContext string) (*TaskHandoff, error) {
	handoff := &TaskHandoff{
		From:         strings.TrimSpace(from),
		Goal:         strings.TrimSpace(goal),
		Direction:    strings.TrimSpace(direction),
		Title:        strings.TrimSpace(title),
		BotRef:       strings.TrimSpace(botRef),
		WorkingDir:   strings.TrimSpace(workingDir),
		ExtraContext: strings.TrimSpace(extraContext),
	}
	switch {
	case handoff.From == "":
		return nil, ErrEmptyHandoffSource
	case handoff.Goal == "":
		return nil, ErrEmptyTaskGoal
	case handoff.WorkingDir != "" && !filepath.IsAbs(handoff.WorkingDir):
		return nil, fmt.Errorf("%w: %q", ErrRelativeWorkingDir, handoff.WorkingDir)
	}
	return handoff, nil
}

// RouteText is what Kowalski picks the new task's bot by, as a task start gives it.
func (h *TaskHandoff) RouteText() string {
	return taskTitle(h.Title, h.Goal) + "\n" + h.Goal
}

// TaskStart is the new task the handoff opens in the direction, with the brief of the source's work; the source task's
// external ref goes on unless the handoff names another.
func (h *TaskHandoff) TaskStart(direction *Direction, source *SessionHealth, brief *HandoffBrief, botRef string) (*TaskStart, error) {
	start, err := NewTaskStart(direction.Name, h.Title, h.Goal, botRef, h.WorkingDir, h.ExtraContext)
	if err != nil {
		return nil, err
	}
	start.Handoff = brief.Section(source)
	start.ExternalRef = h.ExternalRef
	if start.ExternalRef == "" && source.Task != nil {
		start.ExternalRef = source.Task.ExternalRef
	}
	return start, nil
}

// HandoffBrief is what a new task needs to take a session's work over, in five parts; a part the LLM left empty reads
// as none, except the collision guard, which is never empty.
type HandoffBrief struct {
	// CurrentState is where the work stands: the items in flight with their ids, links, versions and review state.
	CurrentState string
	// Resources are the exact coordinates: config paths, namespaces, tables, and the commands and queries that worked.
	Resources string
	// Boundaries are the red lines and the open limits, such as regions, environments, rollbacks and sign-offs.
	Boundaries string
	// CollisionGuard keeps the new task from repeating what the source session did or still does.
	CollisionGuard string
	NextSteps      string
	// ByLLM says the LLM distilled the brief from the source's messages; false for the one Kowalski built from the
	// source's newest final answers alone.
	ByLLM bool
}

func NewHandoffBrief(currentState, resources, boundaries, collisionGuard, nextSteps string) *HandoffBrief {
	return &HandoffBrief{
		CurrentState:   strings.TrimSpace(currentState),
		Resources:      strings.TrimSpace(resources),
		Boundaries:     strings.TrimSpace(boundaries),
		CollisionGuard: cmp.Or(strings.TrimSpace(collisionGuard), DefaultCollisionGuard),
		NextSteps:      strings.TrimSpace(nextSteps),
		ByLLM:          true,
	}
}

// FallbackHandoffBrief is the brief Kowalski builds without the LLM: the source's state with its newest final answers,
// the collision guard, and the goal as the next step.
func FallbackHandoffBrief(source *SessionHealth, finals []*SessionMessage, goal string) *HandoffBrief {
	var state strings.Builder
	fmt.Fprintf(&state, "源会话 %s（%s）。", source.SessionID, source.Summary())
	recent := finals[max(0, len(finals)-handoffFallbackFinals):]
	if len(recent) == 0 {
		state.WriteString("源会话没有可用的交付消息。")
	} else {
		state.WriteString("最近的交付摘录：")
	}
	for _, final := range recent {
		fmt.Fprintf(&state, "\n- [%s] %s", final.At.Local().Format(handoffTimeLayout), AbbreviateText(strings.TrimSpace(final.Text), handoffFallbackExcerptLetters))
	}
	return &HandoffBrief{
		CurrentState:   state.String(),
		Resources:      "自动提炼没有完成，没有整理出资源坐标：先读方向笔记，缺的细节在本话题里问 Kowalski。",
		Boundaries:     "以方向笔记里的规则和红线为准；拿不准的边界先在本话题里问，不要自行扩大范围。",
		CollisionGuard: DefaultCollisionGuard,
		NextSteps:      strings.TrimSpace(goal),
	}
}

// Text is the brief in its five numbered parts.
func (b *HandoffBrief) Text() string {
	parts := []struct{ heading, text string }{
		{"当前精确状态与在途单据", b.CurrentState},
		{"精确资源坐标与关键命令/表名", b.Resources},
		{"关键红线与未决边界", b.Boundaries},
		{"防撞车护栏", b.CollisionGuard},
		{"接力后的精确下一步", b.NextSteps},
	}
	var text strings.Builder
	for i, part := range parts {
		if i > 0 {
			text.WriteString("\n")
		}
		fmt.Fprintf(&text, "%d. %s：\n%s\n", i+1, part.heading, cmp.Or(part.text, emptyBriefPart))
	}
	return text.String()
}

// Section is the brief as the new task's first message carries it, after where the work comes from.
func (b *HandoffBrief) Section(source *SessionHealth) string {
	return fmt.Sprintf("接力交接：这个任务接手会话 %s 的工作（%s）。下面是 Kowalski 从源会话最近的消息提炼的交接，动手前先读完：\n%s",
		source.SessionID, source.Summary(), b.Text())
}

// HandoffMessage is a message of the source session the LLM distills the brief from, cut to its share of the budget.
type HandoffMessage struct {
	Sender string
	At     time.Time
	Final  bool
	Text   string
}

// SelectHandoffTail picks the messages of the source session the LLM reads, from its newest messages, oldest first, and
// the ids of its newest final answers: up to 16 messages within 16000 letters, the final answers and the user's messages
// first, then the newest of the rest, each cut to its share, and returns them oldest first.
func SelectHandoffTail(newest []*Message, finalIDs []string) []*HandoffMessage {
	isFinal := func(message *Message) bool {
		return message.Sender == SenderSession && slices.Contains(finalIDs, message.ID)
	}
	newestFirst := slices.Clone(newest)
	slices.Reverse(newestFirst)
	priority, rest := make([]*Message, 0, len(newestFirst)), make([]*Message, 0, len(newestFirst))
	for _, message := range newestFirst {
		if isFinal(message) || message.Sender == SenderHuman {
			priority = append(priority, message)
		} else {
			rest = append(rest, message)
		}
	}
	type picked struct {
		message *Message
		text    string
	}
	var chosen []picked
	budget := handoffTailMaxLetters
	for _, message := range append(priority, rest...) {
		if len(chosen) >= handoffTailMessages || budget < handoffMessageMinLetters {
			break
		}
		limit := handoffMessageMaxLetters
		switch {
		case isFinal(message):
			limit = handoffFinalMaxLetters
		case message.Sender == SenderHuman:
			limit = handoffHumanMaxLetters
		}
		text := TruncateText(strings.TrimSpace(message.Text), min(limit, budget))
		if text == "" {
			continue
		}
		budget -= len([]rune(text))
		chosen = append(chosen, picked{message: message, text: text})
	}
	slices.SortStableFunc(chosen, func(a, b picked) int { return a.message.Position().Compare(b.message.Position()) })
	tail := make([]*HandoffMessage, 0, len(chosen))
	for _, c := range chosen {
		tail = append(tail, &HandoffMessage{Sender: handoffSender(c.message.Sender), At: c.message.At, Final: isFinal(c.message), Text: c.text})
	}
	return tail
}

func handoffSender(sender string) string {
	switch sender {
	case SenderHuman:
		return handoffSenderUser
	case SenderSession:
		return handoffSenderWorker
	}
	return handoffSenderBot
}

// TaskHandedOff is what a handoff did, or on a dry run would do.
type TaskHandedOff struct {
	Source    *SessionHealth
	Direction *Direction
	Brief     *HandoffBrief
	Bot       *BotProfile
	// Route is why Kowalski picked the bot, nil when the handoff named it.
	Route *BotRoute
	// Started is the new task, nil on a dry run.
	Started *TaskStarted
	// SourceClosure is the closing of the source task, nil when the handoff closed none.
	SourceClosure *TaskClosure
	// Warnings say what went wrong without stopping the handoff, such as an LLM that could not distill the brief.
	Warnings []string
}

// HandoffCloseReason is why the handoff closes the source task.
func HandoffCloseReason(newTaskID int64) string {
	return fmt.Sprintf("已交接给新任务 #%d", newTaskID)
}
