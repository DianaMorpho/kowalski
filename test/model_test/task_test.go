package model

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestConfigTaskDelegation covers:
// - when the Kowalski bot or the work chat is missing, CheckTaskDelegation says which
// - when the recycle delay is not set, EffectiveRecycleDelay is 30 minutes and DefaultConfig leaves it out of the config
// - when a layer lists bot profiles, Over takes them from the highest layer that lists any
// - when the bot profiles differ, Equal says the configs differ, and equal profiles in other slices are equal
// - when the recycle delay is negative or a bot profile is bad, Validate refuses the config
func TestConfigTaskDelegation(t *testing.T) {
	t.Run("when the Kowalski bot or the work chat is missing, CheckTaskDelegation says which", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{WorkChatID: "oc_work"}).CheckTaskDelegation(), model.ErrNoKowalskiBot)
		assert.ErrorIs(t, (&model.Config{KowalskiBotAppID: "cli_k"}).CheckTaskDelegation(), model.ErrNoWorkChat)
		assert.NoError(t, (&model.Config{KowalskiBotAppID: "cli_k", WorkChatID: "oc_work"}).CheckTaskDelegation())
	})
	t.Run("when the recycle delay is not set, EffectiveRecycleDelay is 30 minutes and DefaultConfig leaves it out of the config", func(t *testing.T) {
		assert.Equal(t, 30*time.Minute, model.DefaultConfig().EffectiveRecycleDelay())
		assert.Zero(t, model.DefaultConfig().RecycleDelay)
		assert.Equal(t, time.Hour, (&model.Config{RecycleDelay: time.Hour}).EffectiveRecycleDelay())
	})
	t.Run("when a layer lists bot profiles, Over takes them from the highest layer that lists any", func(t *testing.T) {
		lower := &model.Config{BotProfiles: []*model.BotProfile{{BotAppID: "cli_a"}}, WorkChatID: "oc_low", RecycleDelay: time.Minute}
		higher := &model.Config{KowalskiBotAppID: "cli_k", WorkChatID: "oc_high"}

		merged := higher.Over(lower)

		assert.Equal(t, "cli_a", merged.BotProfiles[0].BotAppID)
		assert.Equal(t, "oc_high", merged.WorkChatID)
		assert.Equal(t, "cli_k", merged.KowalskiBotAppID)
		assert.Equal(t, time.Minute, merged.RecycleDelay)
		higher.BotProfiles = []*model.BotProfile{{BotAppID: "cli_b"}}
		assert.Equal(t, "cli_b", higher.Over(lower).BotProfiles[0].BotAppID)
	})
	t.Run("when the bot profiles differ, Equal says the configs differ, and equal profiles in other slices are equal", func(t *testing.T) {
		a := &model.Config{BotProfiles: []*model.BotProfile{{BotAppID: "cli_a", Strengths: []string{"coding"}}}}
		b := &model.Config{BotProfiles: []*model.BotProfile{{BotAppID: "cli_a", Strengths: []string{"coding"}}}}
		c := &model.Config{BotProfiles: []*model.BotProfile{{BotAppID: "cli_a", Strengths: []string{"review"}}}}

		assert.True(t, a.Equal(b))
		assert.False(t, a.Equal(c))
		assert.False(t, a.Equal(&model.Config{}))
		assert.True(t, (&model.Config{WorkChatID: "oc"}).Equal(&model.Config{WorkChatID: "oc"}))
	})
	t.Run("when the recycle delay is negative or a bot profile is bad, Validate refuses the config", func(t *testing.T) {
		assert.ErrorIs(t, (&model.Config{RecycleDelay: -time.Second}).Validate(), model.ErrNegativeRecycleDelay)
		assert.ErrorIs(t, (&model.Config{BotProfiles: []*model.BotProfile{{Name: "x"}}}).Validate(), model.ErrBadBotProfile)
	})
}

// TestBotProfiles covers:
// - when a ref is the app id or the name in any case, Matches and FindBotProfile take it
// - when no profile matches, FindBotProfile returns ErrUnknownBot listing the bots
// - when two profiles share an app id or a name, or a working directory is relative, ValidateBotProfiles refuses them
// - when the profile has no open id, TakeOpenID takes the one recorded under its name in any case, else returns ErrNoOpenID
// - when the profile has an open id, TakeOpenID keeps it
func TestBotProfiles(t *testing.T) {
	profiles := []*model.BotProfile{{BotAppID: "cli_a", Name: "Claude"}, {BotAppID: "cli_b", Name: "Codex"}}
	t.Run("when a ref is the app id or the name in any case, Matches and FindBotProfile take it", func(t *testing.T) {
		for _, ref := range []string{"cli_b", "codex", " CODEX "} {
			found, err := model.FindBotProfile(profiles, ref)

			require.NoError(t, err)
			assert.Equal(t, "cli_b", found.BotAppID)
		}
	})
	t.Run("when no profile matches, FindBotProfile returns ErrUnknownBot listing the bots", func(t *testing.T) {
		_, err := model.FindBotProfile(profiles, "gemini")

		assert.ErrorIs(t, err, model.ErrUnknownBot)
		assert.ErrorContains(t, err, "Claude, Codex")
	})
	t.Run("when two profiles share an app id or a name, or a working directory is relative, ValidateBotProfiles refuses them", func(t *testing.T) {
		for _, bad := range [][]*model.BotProfile{
			{{BotAppID: "cli_a"}, {BotAppID: "cli_a"}},
			{{BotAppID: "cli_a", Name: "Claude"}, {BotAppID: "cli_b", Name: "claude"}},
			{{BotAppID: "cli_a", DefaultWorkingDir: "work"}},
		} {
			assert.ErrorIs(t, model.ValidateBotProfiles(bad), model.ErrBadBotProfile)
		}
		assert.NoError(t, model.ValidateBotProfiles([]*model.BotProfile{{BotAppID: "cli_a"}, {BotAppID: "cli_b"}}))
	})
	t.Run("when the profile has no open id, TakeOpenID takes the one recorded under its name in any case, else returns ErrNoOpenID", func(t *testing.T) {
		profile := &model.BotProfile{BotAppID: "cli_a", Name: "Claude"}

		require.NoError(t, profile.TakeOpenID(map[string]string{"claude": "ou_a"}))
		assert.Equal(t, "ou_a", profile.OpenID)
		assert.ErrorIs(t, (&model.BotProfile{BotAppID: "cli_b", Name: "Codex"}).TakeOpenID(map[string]string{"Claude": "ou_a"}), model.ErrNoOpenID)
		assert.ErrorIs(t, (&model.BotProfile{BotAppID: "cli_c"}).TakeOpenID(map[string]string{"": "ou_x"}), model.ErrNoOpenID)
	})
	t.Run("when the profile has an open id, TakeOpenID keeps it", func(t *testing.T) {
		profile := &model.BotProfile{BotAppID: "cli_a", Name: "Claude", OpenID: "ou_set"}

		require.NoError(t, profile.TakeOpenID(map[string]string{"Claude": "ou_other"}))
		assert.Equal(t, "ou_set", profile.OpenID)
	})
}

// TestTaskStart covers:
// - when the title is empty, names the task after the first line of the goal
// - when the direction or the goal is empty, or the working directory is relative, refuses the task
// - when the brief goes out, it holds the task, the direction, the notes, the working directory, the extra context and the rule that only Kowalski mentions the user
// - when the direction has no notes, the brief says so
// - when every part is huge, the brief stays within TaskBriefMaxBytes, cuts on a character boundary and keeps the rule
// - when the task takes a session's work over, the brief carries the handoff before the notes excerpt, which is cut first, and stays within TaskBriefMaxBytes
// - when the task goes out, the rule says a send that asks the user to act must be final
func TestTaskStart(t *testing.T) {
	direction := &model.Direction{ID: 1, Name: "proj", Description: "美区延迟"}
	t.Run("when the title is empty, names the task after the first line of the goal", func(t *testing.T) {
		start, err := model.NewTaskStart(" proj ", "", "补单测\n覆盖关闭路径", "", "", "")

		require.NoError(t, err)
		assert.Equal(t, "proj", start.Direction)
		assert.Equal(t, "补单测", start.Title)
	})
	t.Run("when the direction or the goal is empty, or the working directory is relative, refuses the task", func(t *testing.T) {
		_, err := model.NewTaskStart("", "t", "g", "", "", "")
		assert.ErrorIs(t, err, model.ErrEmptyName)
		_, err = model.NewTaskStart("proj", "t", " ", "", "", "")
		assert.ErrorIs(t, err, model.ErrEmptyTaskGoal)
		_, err = model.NewTaskStart("proj", "t", "g", "", "work", "")
		assert.ErrorIs(t, err, model.ErrRelativeWorkingDir)
	})
	t.Run("when the brief goes out, it holds the task, the direction, the notes, the working directory, the extra context and the rule that only Kowalski mentions the user", func(t *testing.T) {
		start, err := model.NewTaskStart("proj", "补单测", "覆盖关闭路径", "", "/work/repo", "先看 MR 评论")
		require.NoError(t, err)

		brief := start.Brief(direction, model.DirectionNotesRef{Path: "/vault/directions/proj.md", Excerpt: "## 现状\n延迟 50ms"}, "/work/repo")

		for _, part := range []string{
			"【Kowalski 托管任务】补单测", "任务目标：\n覆盖关闭路径", "方向：proj", "方向描述：美区延迟", "方向笔记：/vault/directions/proj.md",
			"延迟 50ms", "工作目录：/work/repo", "补充上下文：\n先看 MR 评论", "只有 Kowalski 能 @用户", "botmux send --no-mention",
		} {
			assert.Contains(t, brief, part)
		}
	})
	t.Run("when the direction has no notes, the brief says so", func(t *testing.T) {
		start, err := model.NewTaskStart("proj", "t", "g", "", "", "")
		require.NoError(t, err)

		assert.Contains(t, start.Brief(direction, model.DirectionNotesRef{}, ""), "这个方向还没有笔记")
	})
	t.Run("when every part is huge, the brief stays within TaskBriefMaxBytes, cuts on a character boundary and keeps the rule", func(t *testing.T) {
		huge := strings.Repeat("长", 5000)
		start, err := model.NewTaskStart("proj", huge, huge, "", "", huge)
		require.NoError(t, err)
		bigDirection := &model.Direction{Name: "proj", Description: huge}

		brief := start.Brief(bigDirection, model.DirectionNotesRef{Path: "/vault/directions/proj.md", Excerpt: huge}, "/work")

		assert.LessOrEqual(t, len(brief), model.TaskBriefMaxBytes)
		assert.True(t, utf8.ValidString(brief))
		assert.Contains(t, brief, "（已截断）")
		assert.Contains(t, brief, "方向笔记：/vault/directions/proj.md")
		assert.Contains(t, brief, "交付时写清楚产出在哪里")
	})
	t.Run("when the task takes a session's work over, the brief carries the handoff before the notes excerpt, which is cut first, and stays within TaskBriefMaxBytes", func(t *testing.T) {
		start, err := model.NewTaskStart("proj", "接力扩容", "按 100% 切流评估容量", "", "", "")
		require.NoError(t, err)
		notes := model.DirectionNotesRef{Path: "/vault/directions/proj.md", Excerpt: strings.Repeat("笔记", 1000)}
		start.Handoff = "接力交接：这个任务接手会话 s1 的工作。\n" + strings.Repeat("在途单据 #42 待审；", 40)
		fitting := start.Brief(direction, notes, "")
		start.Handoff = "接力交接：这个任务接手会话 s1 的工作。\n" + strings.Repeat("在途单据 #42 待审；", 1000)
		huge := start.Brief(direction, notes, "")

		for _, brief := range []string{fitting, huge} {
			assert.LessOrEqual(t, len(brief), model.TaskBriefMaxBytes)
			assert.True(t, utf8.ValidString(brief))
			assert.Contains(t, brief, "接力交接：这个任务接手会话 s1 的工作。\n在途单据 #42 待审")
			assert.Less(t, strings.Index(brief, "接力交接"), strings.Index(brief, "方向笔记开头"))
			assert.Contains(t, brief, "交付时写清楚产出在哪里")
		}
		assert.Contains(t, fitting, strings.Repeat("在途单据 #42 待审；", 40)+"\n")
		assert.Less(t, strings.Count(huge, "在途单据"), 1000)
		assert.Less(t, len(huge)-len(fitting), 3600)
	})
	t.Run("when the task goes out, the rule says a send that asks the user to act must be final", func(t *testing.T) {
		start, err := model.NewTaskStart("proj", "t", "g", "", "", "")
		require.NoError(t, err)

		assert.Contains(t, start.Brief(direction, model.DirectionNotesRef{}, ""), "必须加 --response-kind final")
	})
}

// TestSendKind covers:
// - when the kind is empty, it is context, and a known kind is read as is
// - when the kind is unknown, returns ErrUnknownSendKind
// - when a message goes out, it starts with what kind of message it is
// - when botmux stored the message after its mention lead, the kind is read from the first mark after the lead
// - when the first mark of the message is no kind, or the text has none, the message has no kind, even if it quotes one later
func TestSendKind(t *testing.T) {
	t.Run("when the kind is empty, it is context, and a known kind is read as is", func(t *testing.T) {
		kind, err := model.ParseSendKind("")
		require.NoError(t, err)
		assert.Equal(t, model.SendContext, kind)
		kind, err = model.ParseSendKind(" user_reply ")
		require.NoError(t, err)
		assert.Equal(t, model.SendUserReply, kind)
	})
	t.Run("when the kind is unknown, returns ErrUnknownSendKind", func(t *testing.T) {
		_, err := model.ParseSendKind("shout")

		assert.ErrorIs(t, err, model.ErrUnknownSendKind)
	})
	t.Run("when a message goes out, it starts with what kind of message it is", func(t *testing.T) {
		assert.Equal(t, "【Kowalski 代答】\n用方案 B", model.SendAnswer.Message(" 用方案 B "))
	})
	t.Run("when botmux stored the message after its mention lead, the kind is read from the first mark after the lead", func(t *testing.T) {
		for text, want := range map[string]model.SendKind{
			model.SendUserReply.Message("用 B"):                                                 model.SendUserReply,
			"[来自 Kowalski 的 @mention]\n@Claude " + model.SendAnswer.Message("用 A"):             model.SendAnswer,
			"@Antigravity " + model.SendPushback.Message("补对比"):                                model.SendPushback,
			"[来自 Kowalski 的 @mention]\n@Codex - DeepSeek " + model.SendContext.Message("更正背景"): model.SendContext,
		} {
			kind, marked := model.SendKindOf(text)
			assert.True(t, marked, text)
			assert.Equal(t, want, kind, text)
		}
	})
	t.Run("when the first mark of the message is no kind, or the text has none, the message has no kind, even if it quotes one later", func(t *testing.T) {
		for _, text := range []string{
			"[来自 Kowalski 的 @mention]\n@Claude 【Kowalski 托管任务】补单测，见" + model.SendAnswer.Mark(),
			"普通消息",
			"",
		} {
			_, marked := model.SendKindOf(text)
			assert.False(t, marked, text)
		}
	})
}
