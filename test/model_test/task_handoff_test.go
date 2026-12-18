package model

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

// TestTaskHandoff covers:
// - when the source or the goal is empty, or the working directory is relative, refuses the handoff
// - when the handoff becomes a task start, it carries the brief after where the work comes from, and the source task's external ref unless the handoff names one
// - when the handoff names no title, the route reads the first line of the goal, as a task start does
func TestTaskHandoff(t *testing.T) {
	direction := &model.Direction{ID: 1, Name: "proj"}
	source := &model.SessionHealth{SessionID: "s1", BotName: "Claude", Turns: 406, Task: &model.ManagedThread{ID: 3, Status: model.ManagedThreadActive, ExternalRef: "PROJ-9"}}
	t.Run("when the source or the goal is empty, or the working directory is relative, refuses the handoff", func(t *testing.T) {
		_, err := model.NewTaskHandoff(" ", "g", "", "", "", "", "")
		assert.ErrorIs(t, err, model.ErrEmptyHandoffSource)
		_, err = model.NewTaskHandoff("s1", " ", "", "", "", "", "")
		assert.ErrorIs(t, err, model.ErrEmptyTaskGoal)
		_, err = model.NewTaskHandoff("s1", "g", "", "", "", "work", "")
		assert.ErrorIs(t, err, model.ErrRelativeWorkingDir)
	})
	t.Run("when the handoff becomes a task start, it carries the brief after where the work comes from, and the source task's external ref unless the handoff names one", func(t *testing.T) {
		handoff, err := model.NewTaskHandoff(" 3 ", "按 100% 切流评估容量", "", "", "", "/work", "资源同学已确认")
		require.NoError(t, err)
		brief := model.NewHandoffBrief("工单 #42 待审", "", "", "", "评估容量")

		inherited, err := handoff.TaskStart(direction, source, brief, "cli_codex")
		require.NoError(t, err)
		handoff.ExternalRef = "PROJ-10"
		named, err := handoff.TaskStart(direction, source, brief, "cli_codex")
		require.NoError(t, err)

		assert.Equal(t, "proj", inherited.Direction)
		assert.Equal(t, "cli_codex", inherited.BotRef)
		assert.Equal(t, "/work", inherited.WorkingDir)
		assert.Equal(t, "资源同学已确认", inherited.ExtraContext)
		assert.Contains(t, inherited.Handoff, "这个任务接手会话 s1 的工作（Claude，406 轮，闲置 0 分钟，托管任务 #3，active）")
		assert.Contains(t, inherited.Handoff, "1. 当前精确状态与在途单据：\n工单 #42 待审")
		assert.Equal(t, model.ExternalRef("PROJ-9"), inherited.ExternalRef)
		assert.Equal(t, model.ExternalRef("PROJ-10"), named.ExternalRef)
	})
	t.Run("when the handoff names no title, the route reads the first line of the goal, as a task start does", func(t *testing.T) {
		handoff, err := model.NewTaskHandoff("s1", "评估容量\n按 100% 切流", "", "", "", "", "")
		require.NoError(t, err)

		assert.Equal(t, "评估容量\n评估容量\n按 100% 切流", handoff.RouteText())
	})
}

// TestHandoffBrief covers:
// - when the LLM gives the five parts, the text numbers them in order, and an empty part reads as none
// - when the LLM leaves the collision guard empty, the default guard stands, so the new task always checks first
// - when the brief is built without the LLM, it says the source's state with its two newest final answers cut short, the guard, and the goal as the next step
// - when the source has no final answer, the brief built without the LLM says so
func TestHandoffBrief(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	source := &model.SessionHealth{SessionID: "s1", BotName: "Claude", Turns: 406, Idle: 2 * time.Hour}
	t.Run("when the LLM gives the five parts, the text numbers them in order, and an empty part reads as none", func(t *testing.T) {
		brief := model.NewHandoffBrief(" 工单 #42 待审 ", "表 user_info", "", "先查 #42", "评估容量")

		text := brief.Text()

		assert.True(t, brief.ByLLM)
		headings := []string{"1. 当前精确状态与在途单据：\n工单 #42 待审", "2. 精确资源坐标与关键命令/表名：\n表 user_info", "3. 关键红线与未决边界：\n（无）", "4. 防撞车护栏：\n先查 #42", "5. 接力后的精确下一步：\n评估容量"}
		last := -1
		for _, heading := range headings {
			at := strings.Index(text, heading)
			assert.Greater(t, at, last, heading)
			last = at
		}
	})
	t.Run("when the LLM leaves the collision guard empty, the default guard stands, so the new task always checks first", func(t *testing.T) {
		assert.Equal(t, model.DefaultCollisionGuard, model.NewHandoffBrief("a", "b", "c", " ", "d").CollisionGuard)
	})
	t.Run("when the brief is built without the LLM, it says the source's state with its two newest final answers cut short, the guard, and the goal as the next step", func(t *testing.T) {
		finals := []*model.SessionMessage{
			{Message: model.Message{ID: "f1", At: now.Add(-3 * time.Hour), Text: "最早的交付"}},
			{Message: model.Message{ID: "f2", At: now.Add(-2 * time.Hour), Text: "扩容单 #77 已提交"}},
			{Message: model.Message{ID: "f3", At: now.Add(-time.Hour), Text: strings.Repeat("长", 700)}},
		}

		brief := model.FallbackHandoffBrief(source, finals, "按 100% 切流评估容量")

		assert.False(t, brief.ByLLM)
		assert.Contains(t, brief.CurrentState, "源会话 s1（Claude，406 轮，闲置 120 分钟，非托管会话）")
		assert.Contains(t, brief.CurrentState, "扩容单 #77 已提交")
		assert.Contains(t, brief.CurrentState, strings.Repeat("长", 600)+"...")
		assert.NotContains(t, brief.CurrentState, "最早的交付")
		assert.Equal(t, model.DefaultCollisionGuard, brief.CollisionGuard)
		assert.Equal(t, "按 100% 切流评估容量", brief.NextSteps)
	})
	t.Run("when the source has no final answer, the brief built without the LLM says so", func(t *testing.T) {
		assert.Contains(t, model.FallbackHandoffBrief(source, nil, "g").CurrentState, "源会话没有可用的交付消息")
	})
}

// TestSelectHandoffTail covers:
// - when the session has few messages, takes them all, oldest first, with who sent them and which are final answers
// - when the session has more messages than fit, keeps at most 16, the final answers and the user's messages first, then the newest of the rest
// - when the texts are long, each is cut to its share and all stay within 16000 letters
func TestSelectHandoffTail(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	message := func(id, sender string, ago time.Duration, text string) *model.Message {
		return &model.Message{SessionID: "s1", ID: id, Sender: sender, At: now.Add(-ago), Text: text}
	}
	t.Run("when the session has few messages, takes them all, oldest first, with who sent them and which are final answers", func(t *testing.T) {
		newest := []*model.Message{
			message("h1", model.SenderHuman, 3*time.Minute, "评估容量"),
			message("b1", model.SenderBot, 2*time.Minute, "【用户回复】按 100%"),
			message("f1", model.SenderSession, time.Minute, "扩容单 #77"),
		}

		tail := model.SelectHandoffTail(newest, []string{"f1"})

		require.Len(t, tail, 3)
		assert.Equal(t, []string{"user", "bot", "worker"}, xslices.Map(tail, func(m *model.HandoffMessage) string { return m.Sender }))
		assert.Equal(t, []bool{false, false, true}, xslices.Map(tail, func(m *model.HandoffMessage) bool { return m.Final }))
		assert.Equal(t, "扩容单 #77", tail[2].Text)
	})
	t.Run("when the session has more messages than fit, keeps at most 16, the final answers and the user's messages first, then the newest of the rest", func(t *testing.T) {
		var newest []*model.Message
		newest = append(newest, message("h-old", model.SenderHuman, 100*time.Minute, "最早的用户指示"))
		newest = append(newest, message("f-old", model.SenderSession, 99*time.Minute, "最早的交付"))
		for i := 30; i > 0; i-- {
			newest = append(newest, message(fmt.Sprintf("p%02d", i), model.SenderSession, time.Duration(i)*time.Minute, "进度"))
		}

		tail := model.SelectHandoffTail(newest, []string{"f-old"})

		require.Len(t, tail, 16)
		assert.Equal(t, "最早的用户指示", tail[0].Text)
		assert.Equal(t, "最早的交付", tail[1].Text)
		assert.True(t, tail[0].At.Before(tail[15].At))
		assert.True(t, tail[15].At.Equal(now.Add(-time.Minute)))
		assert.True(t, tail[2].At.Equal(now.Add(-14*time.Minute)))
	})
	t.Run("when the texts are long, each is cut to its share and all stay within 16000 letters", func(t *testing.T) {
		var newest []*model.Message
		for i := 12; i > 0; i-- {
			newest = append(newest, message(fmt.Sprintf("f%02d", i), model.SenderSession, time.Duration(i)*time.Minute, strings.Repeat("长", 5000)))
		}
		finalIDs := []string{"f01", "f02", "f03", "f04"}

		tail := model.SelectHandoffTail(newest, finalIDs)

		letters := 0
		for _, m := range tail {
			letters += len([]rune(m.Text))
			if m.Final {
				assert.LessOrEqual(t, len([]rune(m.Text)), 4000)
			} else {
				assert.LessOrEqual(t, len([]rune(m.Text)), 1500)
			}
		}
		assert.LessOrEqual(t, letters, 16000)
		assert.Len(t, xslices.Filter(tail, func(m *model.HandoffMessage) bool { return m.Final }), 4)
	})
}

// TestWorkerMessageToTake covers:
// - when the bot's newest message that asks the user came after its final answer, not as final, and before settledBefore, it is the one to take up
// - when that message is newer than settledBefore, was final, or came before the final answer, the final answer is the one
// - when the bot sent no final answer, its message that asks the user is the one once it settled, and none before
func TestWorkerMessageToTake(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	sent := func(id, kind string, ago time.Duration) *model.SessionMessage {
		return &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: id, At: now.Add(-ago)}, ResponseKind: kind, Needs: model.NeedsDecide}
	}
	final := sent("f1", "final", 10*time.Minute)
	settled := now.Add(-model.AskWithoutFinalGrace)
	t.Run("when the bot's newest message that asks the user came after its final answer, not as final, and before settledBefore, it is the one to take up", func(t *testing.T) {
		asking := sent("p1", "progress", 2*time.Minute)

		assert.Same(t, asking, model.WorkerMessageToTake(final, asking, settled))
	})
	t.Run("when that message is newer than settledBefore, was final, or came before the final answer, the final answer is the one", func(t *testing.T) {
		assert.Same(t, final, model.WorkerMessageToTake(final, sent("p1", "progress", 30*time.Second), settled))
		assert.Same(t, final, model.WorkerMessageToTake(final, sent("f0", "final", 20*time.Minute), settled))
		assert.Same(t, final, model.WorkerMessageToTake(final, sent("p0", "auxiliary", 20*time.Minute), settled))
		assert.Same(t, final, model.WorkerMessageToTake(final, nil, settled))
	})
	t.Run("when the bot sent no final answer, its message that asks the user is the one once it settled, and none before", func(t *testing.T) {
		asking := sent("p1", "progress", 2*time.Minute)

		assert.Same(t, asking, model.WorkerMessageToTake(nil, asking, settled))
		assert.Nil(t, model.WorkerMessageToTake(nil, sent("p2", "progress", 10*time.Second), settled))
		assert.Nil(t, model.WorkerMessageToTake(nil, nil, settled))
	})
}
