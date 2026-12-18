package model

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	// TaskBriefMaxBytes keeps the first message of a task, with the mention in front of it, within the 8192 bytes one
	// botmux post takes; the full notes stay in their file, which the bot reads.
	TaskBriefMaxBytes = 6000

	taskTitleMaxBytes       = 300
	taskGoalMaxBytes        = 2000
	directionDescMaxBytes   = 600
	extraContextMaxBytes    = 1500
	notesExcerptMaxBytes    = 1500
	notesExcerptMinBytes    = 200
	truncatedMark           = "…（已截断）"
	markOpen                = "【"
	taskTitleFromGoalLetter = 40
	// handoffMaxBytes keeps the brief of a handed off session's work within what is left of the first message after the
	// task, before the notes excerpt, which is cut first.
	handoffMaxBytes = 3600
)

// SendKind says what a message Kowalski sends to the bot of a task is.
type SendKind string

const (
	// SendContext is background the bot needs.
	SendContext SendKind = "context"
	// SendAnswer is Kowalski answering the bot in the user's place.
	SendAnswer SendKind = "answer"
	// SendPushback is Kowalski sending the bot's work back.
	SendPushback SendKind = "pushback"
	// SendUserReply is the user's own reply, which Kowalski passes on.
	SendUserReply SendKind = "user_reply"
)

var sendKindLabelMap = map[SendKind]string{
	SendContext:   "补充背景",
	SendAnswer:    "Kowalski 代答",
	SendPushback:  "打回修改",
	SendUserReply: "用户回复",
}

// ParseSendKind reads a send kind; empty means context.
func ParseSendKind(text string) (SendKind, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return SendContext, nil
	}
	kind := SendKind(text)
	if _, known := sendKindLabelMap[kind]; !known {
		return "", fmt.Errorf("%w: %q", ErrUnknownSendKind, text)
	}
	return kind, nil
}

// Message is what the bot reads: the kind, so it knows who speaks, then the text.
func (k SendKind) Message(text string) string {
	return k.Mark() + "\n" + strings.TrimSpace(text)
}

// Mark is what starts each message of the kind Message writes; botmux stores it after the lead it delivers the message
// with, such as "[来自 Kowalski 的 @mention]\n@<bot> ".
func (k SendKind) Mark() string {
	return markOpen + sendKindLabelMap[k] + "】"
}

func SendKinds() []SendKind {
	return []SendKind{SendContext, SendAnswer, SendPushback, SendUserReply}
}

// SendKindOf reads the kind back from a message Message wrote, as stored after the lead botmux delivered it with, and
// returns false for any other text. The mark must be the first bracket of the message, so a mark the message only quotes
// does not count.
func SendKindOf(text string) (SendKind, bool) {
	_, rest, found := strings.Cut(text, markOpen)
	if !found {
		return "", false
	}
	for _, kind := range SendKinds() {
		if strings.HasPrefix(markOpen+rest, kind.Mark()) {
			return kind, true
		}
	}
	return "", false
}

// TaskStart is a task the user hands to a bot in a direction.
type TaskStart struct {
	Direction string
	Title     string
	Goal      string
	// BotRef names the bot by app id or name; empty lets Kowalski pick one.
	BotRef string
	// WorkingDir is where the bot should work; empty means the bot's default.
	WorkingDir   string
	ExtraContext string
	// ExternalRef ties the task to an item outside Kowalski; empty ties it to nothing.
	ExternalRef ExternalRef
	// Handoff is the brief of the work the task takes over from another session, empty for a task of its own.
	Handoff string
}

// NewTaskStart names the task after the first line of the goal when the title is empty.
func NewTaskStart(direction, title, goal, botRef, workingDir, extraContext string) (*TaskStart, error) {
	start := &TaskStart{
		Direction:    strings.TrimSpace(direction),
		Title:        strings.TrimSpace(title),
		Goal:         strings.TrimSpace(goal),
		BotRef:       strings.TrimSpace(botRef),
		WorkingDir:   strings.TrimSpace(workingDir),
		ExtraContext: strings.TrimSpace(extraContext),
	}
	switch {
	case start.Direction == "":
		return nil, ErrEmptyName
	case start.Goal == "":
		return nil, ErrEmptyTaskGoal
	case start.WorkingDir != "" && !filepath.IsAbs(start.WorkingDir):
		return nil, fmt.Errorf("%w: %q", ErrRelativeWorkingDir, start.WorkingDir)
	}
	start.Title = taskTitle(start.Title, start.Goal)
	return start, nil
}

// taskTitle is the title, else the start of the goal's first line.
func taskTitle(title, goal string) string {
	if title != "" {
		return title
	}
	return AbbreviateText(firstLine(goal), taskTitleFromGoalLetter)
}

// RouteText is what Kowalski picks a bot by.
func (s *TaskStart) RouteText() string {
	return s.Title + "\n" + s.Goal
}

// DirectionNotesRef is where the bot finds the direction's notes, with the start of them to read first.
type DirectionNotesRef struct {
	// Path is the notes file, empty while Kowalski has not written the direction's notes.
	Path    string
	Excerpt string
}

// Brief is the first message of the task: the task, its direction and where the notes are, then the rule that only
// Kowalski mentions the user. It stays within TaskBriefMaxBytes by cutting the long parts, the notes excerpt first.
func (s *TaskStart) Brief(direction *Direction, notes DirectionNotesRef, workingDir string) string {
	var head strings.Builder
	fmt.Fprintf(&head, "【Kowalski 托管任务】%s\n\n", truncateBytes(s.Title, taskTitleMaxBytes))
	fmt.Fprintf(&head, "任务目标：\n%s\n\n", truncateBytes(s.Goal, taskGoalMaxBytes))
	fmt.Fprintf(&head, "方向：%s\n", direction.Name)
	if description := strings.TrimSpace(direction.Description); description != "" {
		fmt.Fprintf(&head, "方向描述：%s\n", truncateBytes(description, directionDescMaxBytes))
	}
	if notes.Path != "" {
		fmt.Fprintf(&head, "方向笔记：%s\n开始前先读这篇笔记的全文，了解方向的背景、进展和规则；笔记由 Kowalski 维护，不要修改。\n", notes.Path)
	} else {
		head.WriteString("这个方向还没有笔记。\n")
	}
	if workingDir != "" {
		fmt.Fprintf(&head, "工作目录：%s（当前目录不是它时，先切过去再干活）\n", workingDir)
	}
	if s.ExtraContext != "" {
		fmt.Fprintf(&head, "\n补充上下文：\n%s\n", truncateBytes(s.ExtraContext, extraContextMaxBytes))
	}
	tail := "\n" + taskContract
	if s.Handoff != "" {
		room := TaskBriefMaxBytes - head.Len() - len(tail) - len("\n\n")
		fmt.Fprintf(&head, "\n%s\n", truncateBytes(strings.TrimSpace(s.Handoff), min(handoffMaxBytes, room)))
	}
	room := TaskBriefMaxBytes - head.Len() - len(tail)
	if excerpt := strings.TrimSpace(notes.Excerpt); excerpt != "" && room >= notesExcerptMinBytes {
		const excerptHeading = "\n方向笔记开头（摘录，全文见上面的路径）：\n"
		fmt.Fprintf(&head, "%s%s\n", excerptHeading, truncateBytes(excerpt, min(notesExcerptMaxBytes, room-len(excerptHeading)-1)))
	}
	return truncateBytes(head.String()+tail, TaskBriefMaxBytes)
}

const taskContract = `协作约定：
- 本任务由 Kowalski 副手托管。只有 Kowalski 能 @用户，你不要 @用户本人：不要用 --mention 点名用户，也不要用 --mention-back。
- 需要补充背景、澄清问题、请用户拍板、请用户审阅，或者交付完成时，直接在本话题里回复说明：botmux send --no-mention，照常声明 USER_ACTION。Kowalski 会代答、把关，必要时转达用户。
- 要用户处理的消息（USER_ACTION 是 decide、review、operate 或 track）必须加 --response-kind final，Kowalski 只接手每轮的最终答复；阶段进度用 USER_ACTION=info。
- 交付时写清楚产出在哪里、怎么验证的。`

// truncateBytes cuts text to at most limit bytes on a character boundary, marking the cut.
func truncateBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit - len(truncatedMark)
	if cut <= 0 {
		return ""
	}
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + truncatedMark
}

// ThreadStart is the thread botmux opened for a task: the root message is the first message of the thread.
type ThreadStart struct {
	RootMessageID string
	// ThreadID and Link are empty until botmux runs the bot's session in the thread.
	ThreadID string
	Link     string
}

// ThreadPost is a message the Kowalski bot posts in the work chat to the worker bot, which a mention wakes; an empty
// RootMessageID opens a new thread.
type ThreadPost struct {
	SenderBotAppID string
	ChatID         string
	RootMessageID  string
	Worker         *BotProfile
	Text           string
}
