package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestSessionHealth covers:
// - when a task runs a warm, lean session, no handoff is recommended
// - when no task runs the session, a handoff is recommended as unmanaged
// - when the session did more than 60 turns, or read more than 30M tokens from the cache, a handoff is recommended as bloated, and not at exactly the limits
// - when the cache went cold after more than 30 turns, a handoff is recommended as cold, and not at 30 turns or while warm
// - when the session was at work when last read and stayed quiet for 15 minutes, a handoff is recommended as stuck, and not before
// - when several reasons hold, all are given, and the text says each for the user
// - when the session has usage and messages, its activity, turns, tokens, bot and title come from them, the task's title first
// - when the session has no message and no usage, it counts as last active when its task last changed
func TestSessionHealth(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	task := &model.ManagedThread{ID: 7, TaskTitle: "扩容评估", WorkerBotName: "Claude", Status: model.ManagedThreadActive, UpdatedAt: now.Add(-3 * time.Hour)}
	health := func(task *model.ManagedThread, turns int64, cacheRead int64, idle time.Duration, working bool) *model.SessionHealth {
		snapshots := []*model.SessionTokenSnapshot{{
			SessionID: "s1", Model: "opus", Turns: turns, Tokens: model.TokenCounts{CacheRead: cacheRead, Input: 10},
			BotName: "Claude", Title: "会话标题", LastRead: model.TokenRead{ActivityAt: now.Add(-idle), Working: working},
		}}
		return model.NewSessionHealth("s1", task, nil, snapshots, now)
	}
	t.Run("when a task runs a warm, lean session, no handoff is recommended", func(t *testing.T) {
		h := health(task, 20, 1_000_000, 10*time.Minute, false)

		assert.True(t, h.IsManaged())
		assert.True(t, h.CacheWarm())
		assert.False(t, h.HandoffRecommended())
		assert.Empty(t, h.HandoffReasonText())
	})
	t.Run("when no task runs the session, a handoff is recommended as unmanaged", func(t *testing.T) {
		h := health(nil, 5, 0, time.Minute, false)

		assert.False(t, h.IsManaged())
		assert.Equal(t, []model.HandoffReason{model.HandoffUnmanaged}, h.HandoffReasons())
	})
	t.Run("when the session did more than 60 turns, or read more than 30M tokens from the cache, a handoff is recommended as bloated, and not at exactly the limits", func(t *testing.T) {
		assert.Equal(t, []model.HandoffReason{model.HandoffBloated}, health(task, 61, 0, time.Minute, false).HandoffReasons())
		assert.Equal(t, []model.HandoffReason{model.HandoffBloated}, health(task, 10, 30_000_001, time.Minute, false).HandoffReasons())
		assert.Empty(t, health(task, 60, 30_000_000, time.Minute, false).HandoffReasons())
	})
	t.Run("when the cache went cold after more than 30 turns, a handoff is recommended as cold, and not at 30 turns or while warm", func(t *testing.T) {
		assert.Equal(t, []model.HandoffReason{model.HandoffCold}, health(task, 31, 0, 2*time.Hour, false).HandoffReasons())
		assert.Empty(t, health(task, 30, 0, 2*time.Hour, false).HandoffReasons())
		assert.Empty(t, health(task, 50, 0, 55*time.Minute, false).HandoffReasons())
	})
	t.Run("when the session was at work when last read and stayed quiet for 15 minutes, a handoff is recommended as stuck, and not before", func(t *testing.T) {
		assert.Equal(t, []model.HandoffReason{model.HandoffStuck}, health(task, 5, 0, 15*time.Minute, true).HandoffReasons())
		assert.Empty(t, health(task, 5, 0, 14*time.Minute, true).HandoffReasons())
		assert.Empty(t, health(task, 5, 0, 20*time.Minute, false).HandoffReasons())
	})
	t.Run("when several reasons hold, all are given, and the text says each for the user", func(t *testing.T) {
		h := health(nil, 406, 31_200_000, 2*time.Hour, true)

		assert.Equal(t, []model.HandoffReason{model.HandoffUnmanaged, model.HandoffBloated, model.HandoffCold, model.HandoffStuck}, h.HandoffReasons())
		text := h.HandoffReasonText()
		for _, part := range []string{"不是 Kowalski 托管的任务会话", "406 轮，cache_read 31.2M tokens", "闲置 120 分钟", "可能卡住了"} {
			assert.Contains(t, text, part)
		}
		assert.Equal(t, 3, strings.Count(text, "；"))
	})
	t.Run("when the session has usage and messages, its activity, turns, tokens, bot and title come from them, the task's title first", func(t *testing.T) {
		newest := &model.Message{SessionID: "s1", ID: "m9", At: now.Add(-5 * time.Minute)}
		snapshots := []*model.SessionTokenSnapshot{
			{SessionID: "s1", Model: "sonnet", Turns: 2, Tokens: model.TokenCounts{Input: 5}, BotName: "Codex", Title: "旧标题", LastRead: model.TokenRead{ActivityAt: now.Add(-time.Hour)}},
			{SessionID: "s1", Model: "opus", Turns: 40, Tokens: model.TokenCounts{CacheRead: 100}, BotName: "Claude", Title: "会话标题", LastRead: model.TokenRead{ActivityAt: now.Add(-time.Hour), Working: true}},
		}

		unmanaged := model.NewSessionHealth("s1", nil, newest, snapshots, now)
		managed := model.NewSessionHealth("s1", task, newest, snapshots, now)

		assert.Equal(t, int64(42), unmanaged.Turns)
		assert.Equal(t, int64(105), unmanaged.Tokens.Total())
		assert.Equal(t, 5, unmanaged.IdleMinutes())
		assert.True(t, unmanaged.ReadWhileWorking)
		assert.Equal(t, "Claude", unmanaged.BotName)
		assert.Equal(t, "会话标题", unmanaged.Title)
		assert.Equal(t, "扩容评估", managed.Title)
	})
	t.Run("when the session has no message and no usage, it counts as last active when its task last changed", func(t *testing.T) {
		h := model.NewSessionHealth("s1", task, nil, nil, now)

		assert.Equal(t, 180, h.IdleMinutes())
		assert.Equal(t, "Claude", h.BotName)
		assert.Zero(t, h.Turns)
	})
}
