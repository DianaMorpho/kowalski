package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestReplyChannelOf covers:
// - when the user started the headless session from the dashboard, the dashboard can reply to it
// - when another agent started the headless session, the dashboard can not reply to it and says who can
// - when the headless session is closed, the dashboard can not reply to it and says how to resume it
// - when the session is a private chat, the dashboard can only open it
// - when the session is a group chat or topic, the dashboard can only open it and says botmux post would not wake it
// - when botmux did not list the session, the dashboard can only open it
func TestReplyChannelOf(t *testing.T) {
	t.Run("when the user started the headless session from the dashboard, the dashboard can reply to it", func(t *testing.T) {
		channel := model.ReplyChannelOf(&model.Session{HeadlessID: "hl_1", StartedInKowalski: true, ChatType: "group"})

		assert.Equal(t, model.ReplyHeadless, channel.Mode)
		assert.True(t, channel.CanReply())
		assert.NotEmpty(t, channel.Hint)
	})
	t.Run("when another agent started the headless session, the dashboard can not reply to it and says who can", func(t *testing.T) {
		channel := model.ReplyChannelOf(&model.Session{HeadlessID: "hl_1", ChatType: "group"})

		assert.Equal(t, model.ReplyOpenOnly, channel.Mode)
		assert.Contains(t, channel.Hint, "Agent 子会话")
	})
	t.Run("when the headless session is closed, the dashboard can not reply to it and says how to resume it", func(t *testing.T) {
		channel := model.ReplyChannelOf(&model.Session{HeadlessID: "hl_1", StartedInKowalski: true, Closed: true})

		assert.Equal(t, model.ReplyOpenOnly, channel.Mode)
		assert.Contains(t, channel.Hint, "botmux resume")
	})
	t.Run("when the session is a private chat, the dashboard can only open it", func(t *testing.T) {
		channel := model.ReplyChannelOf(&model.Session{ChatType: "p2p"})

		assert.Equal(t, model.ReplyOpenOnly, channel.Mode)
		assert.False(t, channel.CanReply())
		assert.Contains(t, channel.Hint, "单聊")
	})
	t.Run("when the session is a group chat or topic, the dashboard can only open it and says botmux post would not wake it", func(t *testing.T) {
		channel := model.ReplyChannelOf(&model.Session{ChatType: "group", RootMessageID: "om_root"})

		assert.Equal(t, model.ReplyOpenOnly, channel.Mode)
		assert.Contains(t, channel.Hint, "botmux post")
	})
	t.Run("when botmux did not list the session, the dashboard can only open it", func(t *testing.T) {
		channel := model.ReplyChannelOf(nil)

		assert.Equal(t, model.ReplyOpenOnly, channel.Mode)
		assert.False(t, channel.CanReply())
	})
}

// TestBuildReplyPrompt covers:
// - when the user replies, the prompt names the message they answer and keeps their text
func TestBuildReplyPrompt(t *testing.T) {
	t.Run("when the user replies, the prompt names the message they answer and keeps their text", func(t *testing.T) {
		prompt := model.BuildReplyPrompt("选方案", "  用 B  \n")

		assert.Equal(t, "（用户在 Kowalski 看板上回复你的消息「选方案」）\n\n用 B", prompt)
	})
}

// TestNewSessionStart covers:
// - when the title is empty, names the session after the first line of the task
// - when the title is given, keeps it
// - when no bot is chosen, returns ErrNoBot
// - when the working directory is relative, returns ErrRelativeWorkingDir
// - when the task is empty, returns ErrEmptyTask
func TestNewSessionStart(t *testing.T) {
	t.Run("when the title is empty, names the session after the first line of the task", func(t *testing.T) {
		start, err := model.NewSessionStart(" bot ", "/work", " ", "  查清楚延迟\n细节见笔记")

		require.NoError(t, err)
		assert.Equal(t, &model.SessionStart{BotAppID: "bot", WorkingDir: "/work", Title: "查清楚延迟", Task: "查清楚延迟\n细节见笔记"}, start)
	})
	t.Run("when the title is given, keeps it", func(t *testing.T) {
		start, err := model.NewSessionStart("bot", "/work", "延迟排查", "task")

		require.NoError(t, err)
		assert.Equal(t, "延迟排查", start.Title)
	})
	t.Run("when no bot is chosen, returns ErrNoBot", func(t *testing.T) {
		_, err := model.NewSessionStart("", "/work", "", "task")

		assert.ErrorIs(t, err, model.ErrNoBot)
	})
	t.Run("when the working directory is relative, returns ErrRelativeWorkingDir", func(t *testing.T) {
		_, err := model.NewSessionStart("bot", "work", "", "task")

		assert.ErrorIs(t, err, model.ErrRelativeWorkingDir)
	})
	t.Run("when the task is empty, returns ErrEmptyTask", func(t *testing.T) {
		_, err := model.NewSessionStart("bot", "/work", "", " \n ")

		assert.ErrorIs(t, err, model.ErrEmptyTask)
	})
}

// TestSessionStartPrompt covers:
// - when the direction has a description and notes, the prompt names both, then the task
// - when the direction has no notes yet, the prompt says so
func TestSessionStartPrompt(t *testing.T) {
	start := &model.SessionStart{Task: "查清楚延迟"}

	t.Run("when the direction has a description and notes, the prompt names both, then the task", func(t *testing.T) {
		prompt := start.Prompt(&model.Direction{Name: "延迟", Description: "美区延迟"}, "/vault/directions/yan-chi.md")

		assert.Equal(t, "你在 Kowalski 的方向「延迟」下工作。\n方向描述：美区延迟\n方向笔记：/vault/directions/yan-chi.md\n"+
			"开始前先读这篇笔记，了解方向的背景、进展和规则；笔记由 Kowalski 维护，不要修改。\n\n任务：\n查清楚延迟\n", prompt)
	})
	t.Run("when the direction has no notes yet, the prompt says so", func(t *testing.T) {
		prompt := start.Prompt(&model.Direction{Name: "延迟"}, "")

		assert.Equal(t, "你在 Kowalski 的方向「延迟」下工作。\n这个方向还没有笔记。\n\n任务：\n查清楚延迟\n", prompt)
	})
}

// TestListBots covers:
// - when bots have several sessions, takes the name and CLI of the most recent one and its working directories newest first, once each
// - when a session has no bot, leaves it out
// - when there are several bots, orders them by name
func TestListBots(t *testing.T) {
	at := time.UnixMilli(1700000000000)
	sessions := []*model.Session{
		{BotAppID: "app-b", BotName: "Old", CLI: "codex", WorkingDirectory: "/old", LastActivityAt: at},
		{BotAppID: "app-b", BotName: "Codex", CLI: "codex", WorkingDirectory: "/new", LastActivityAt: at.Add(2 * time.Hour)},
		{BotAppID: "app-b", WorkingDirectory: "/new", LastActivityAt: at.Add(time.Hour)},
		{BotAppID: "app-a", BotName: "Claude", CLI: "claude-code", LastActivityAt: at},
		{WorkingDirectory: "/none"},
	}

	bots := model.ListBots(sessions)

	t.Run("when bots have several sessions, takes the name and CLI of the most recent one and its working directories newest first, once each", func(t *testing.T) {
		require.Len(t, bots, 2)
		assert.Equal(t, &model.Bot{AppID: "app-b", Name: "Codex", CLI: "codex", WorkingDirs: []string{"/new", "/old"}}, bots[1])
	})
	t.Run("when a session has no bot, leaves it out", func(t *testing.T) {
		for _, bot := range bots {
			assert.NotContains(t, bot.WorkingDirs, "/none")
		}
	})
	t.Run("when there are several bots, orders them by name", func(t *testing.T) {
		assert.Equal(t, &model.Bot{AppID: "app-a", Name: "Claude", CLI: "claude-code", WorkingDirs: []string{}}, bots[0])
	})
}

// TestHeadlessResultMessage covers:
// - when the turn completed with an answer, returns it as a final message of the session with the trigger id as its id
// - when the turn still runs, returns false
// - when the answer says there is nothing to send, returns false
func TestHeadlessResultMessage(t *testing.T) {
	finishedAt := time.UnixMilli(1700000000000).UTC()

	t.Run("when the turn completed with an answer, returns it as a final message of the session with the trigger id as its id", func(t *testing.T) {
		result := &model.HeadlessResult{TriggerID: "trg_1", Completed: true, Content: " 结论 \n", FinishedAt: finishedAt}

		message, ok := result.Message("s1")

		require.True(t, ok)
		assert.Equal(t, &model.SessionMessage{
			Message:      model.Message{SessionID: "s1", ID: "trg_1", Sender: model.SenderSession, At: finishedAt, Text: "结论"},
			ResponseKind: "final",
		}, message)
	})
	t.Run("when the turn still runs, returns false", func(t *testing.T) {
		_, ok := (&model.HeadlessResult{TriggerID: "trg_1", Content: "partial"}).Message("s1")

		assert.False(t, ok)
	})
	t.Run("when the answer says there is nothing to send, returns false", func(t *testing.T) {
		_, ok := (&model.HeadlessResult{TriggerID: "trg_1", Completed: true, Content: "BOTMUX_NOTHING_TO_SEND"}).Message("s1")

		assert.False(t, ok)
	})
}
