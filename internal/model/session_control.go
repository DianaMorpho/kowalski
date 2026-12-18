package model

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ReplyMode says how the dashboard can answer a session.
type ReplyMode string

const (
	// ReplyHeadless sessions run without a chat; botmux session send gives them the reply as their next turn.
	ReplyHeadless ReplyMode = "headless"
	// ReplyOpenOnly sessions wake only on a message the user writes in their chat, so the dashboard can only open it.
	ReplyOpenOnly ReplyMode = "open_only"
	// ReplyManagedThread sessions run a task Kowalski handed to their bot; Kowalski posts the reply in the task's thread,
	// mentioning the bot, which wakes the session.
	ReplyManagedThread ReplyMode = "managed_thread"

	chatTypeP2P = "p2p"

	botWorkingDirLimit  = 8
	sessionTitleLetters = 40
	nothingToSend       = "BOTMUX_NOTHING_TO_SEND"
)

type ReplyChannel struct {
	Mode ReplyMode
	// Hint tells the user why the dashboard can or can not reply to the session.
	Hint string
}

func (c ReplyChannel) CanReply() bool {
	return c.Mode == ReplyHeadless || c.Mode == ReplyManagedThread
}

// ManagedThreadReplyChannel is how the dashboard answers the session of an open task: through Kowalski, in the task's
// thread.
func ManagedThreadReplyChannel() ReplyChannel {
	return ReplyChannel{Mode: ReplyManagedThread, Hint: "经 Kowalski 转发到工作群 Thread，并唤醒干活 AI"}
}

// ReplyChannelOf says how the dashboard can answer the session, nil when botmux did not list it. A chat session
// never takes a reply from the dashboard: botmux post writes as the bot, and a bot does not receive its own messages.
func ReplyChannelOf(session *Session) ReplyChannel {
	switch {
	case session == nil:
		return ReplyChannel{Mode: ReplyOpenOnly, Hint: "botmux 没有列出这个会话，只能打开原会话回复"}
	case session.IsAgentSubSession():
		return ReplyChannel{Mode: ReplyOpenOnly, Hint: "Agent 子会话：其他 Agent 在后台拉起它干自己的活，回复请找拉起它的那个会话"}
	case session.HeadlessID != "" && session.Closed:
		return ReplyChannel{Mode: ReplyOpenOnly, Hint: "headless 会话已关闭，botmux 不再给它开新一轮；在终端用 botmux resume 恢复后才能回复"}
	case session.HeadlessID != "":
		return ReplyChannel{Mode: ReplyHeadless, Hint: "本地 headless 会话：回复会作为它的下一轮输入直接投递"}
	case session.ChatType == chatTypeP2P:
		return ReplyChannel{Mode: ReplyOpenOnly, Hint: "单聊会话：只有你本人在单聊里发的消息能唤醒它，请打开原会话回复"}
	default:
		return ReplyChannel{Mode: ReplyOpenOnly, Hint: "群聊/话题会话：botmux post 只能以 bot 身份发言，会话收不到 bot 自己发的消息，请打开原会话回复"}
	}
}

// ReplyReceipt is botmux's answer when it queued a reply as the session's next turn, or the message Kowalski posted in
// the thread of the session's task.
type ReplyReceipt struct {
	SessionID string
	TriggerID string
	// TaskID and ThreadMessageID are set for a reply Kowalski posted in a task's thread.
	TaskID          int64
	ThreadMessageID string
}

// BuildReplyPrompt tells the session which of its messages the user answers from the dashboard.
func BuildReplyPrompt(headline, text string) string {
	return fmt.Sprintf("（用户在 Kowalski 看板上回复你的消息「%s」）\n\n%s", headline, strings.TrimSpace(text))
}

// SessionStart is a headless session the user starts in a direction.
type SessionStart struct {
	BotAppID   string
	WorkingDir string
	Title      string
	Task       string
}

// NewSessionStart names the session after the first line of the task when the title is empty.
func NewSessionStart(botAppID, workingDir, title, task string) (*SessionStart, error) {
	start := &SessionStart{
		BotAppID:   strings.TrimSpace(botAppID),
		WorkingDir: strings.TrimSpace(workingDir),
		Title:      strings.TrimSpace(title),
		Task:       strings.TrimSpace(task),
	}
	switch {
	case start.BotAppID == "":
		return nil, ErrNoBot
	case !filepath.IsAbs(start.WorkingDir):
		return nil, fmt.Errorf("%w: %q", ErrRelativeWorkingDir, start.WorkingDir)
	case start.Task == "":
		return nil, ErrEmptyTask
	}
	if start.Title == "" {
		start.Title = AbbreviateText(firstLine(start.Task), sessionTitleLetters)
	}
	return start, nil
}

// Prompt is the first turn of the session: the direction, its description and its notes, then the task. notesPath is
// empty while Kowalski has not written the direction's notes.
func (s *SessionStart) Prompt(direction *Direction, notesPath string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "你在 Kowalski 的方向「%s」下工作。\n", direction.Name)
	if description := strings.TrimSpace(direction.Description); description != "" {
		fmt.Fprintf(&b, "方向描述：%s\n", description)
	}
	if notesPath != "" {
		fmt.Fprintf(&b, "方向笔记：%s\n开始前先读这篇笔记，了解方向的背景、进展和规则；笔记由 Kowalski 维护，不要修改。\n", notesPath)
	} else {
		b.WriteString("这个方向还没有笔记。\n")
	}
	fmt.Fprintf(&b, "\n任务：\n%s\n", s.Task)
	return b.String()
}

// StartedSession is the headless session botmux created, with the id the other botmux commands list it by.
type StartedSession struct {
	SessionID  string
	HeadlessID string
	TriggerID  string
	StartedAt  time.Time
}

// Bot is a bot botmux runs, with the working directories its sessions used, most recent first.
type Bot struct {
	AppID       string
	Name        string
	CLI         string
	WorkingDirs []string
}

// ListBots returns the bots of the sessions, by name, each with the CLI and name of its most recent session.
func ListBots(sessions []*Session) []*Bot {
	sorted := slices.Clone(sessions)
	slices.SortStableFunc(sorted, func(a, b *Session) int { return b.LastActivityAt.Compare(a.LastActivityAt) })
	botMap := map[string]*Bot{}
	var bots []*Bot
	for _, session := range sorted {
		if session.BotAppID == "" {
			continue
		}
		bot, found := botMap[session.BotAppID]
		if !found {
			bot = &Bot{AppID: session.BotAppID, Name: cmp.Or(session.BotName, session.BotAppID), CLI: session.CLI, WorkingDirs: []string{}}
			botMap[session.BotAppID] = bot
			bots = append(bots, bot)
		}
		dir := session.WorkingDirectory
		if dir != "" && len(bot.WorkingDirs) < botWorkingDirLimit && !slices.Contains(bot.WorkingDirs, dir) {
			bot.WorkingDirs = append(bot.WorkingDirs, dir)
		}
	}
	slices.SortStableFunc(bots, func(a, b *Bot) int { return cmp.Compare(a.Name, b.Name) })
	return bots
}

// HeadlessResult is the final answer of a headless session's latest turn, as botmux session result gives it.
type HeadlessResult struct {
	TriggerID  string
	Completed  bool
	Content    string
	FinishedAt time.Time
}

// Message is the answer as a final message of the session; false while the turn runs or when it answered nothing.
func (r *HeadlessResult) Message(sessionID string) (*SessionMessage, bool) {
	text := strings.TrimSpace(r.Content)
	if !r.Completed || r.TriggerID == "" || text == "" || text == nothingToSend {
		return nil, false
	}
	return &SessionMessage{
		Message:      Message{SessionID: sessionID, ID: r.TriggerID, Sender: SenderSession, At: r.FinishedAt, Text: text},
		ResponseKind: responseKindFinal,
	}, true
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}
