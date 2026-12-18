package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// sayWithout adds a message of the bot with the needs it declared and the response kind it was sent as, the given time
// before now.
func (f *triageFixture) sayWithout(id, text, needs, responseKind string, ago time.Duration) {
	f.messages.sessionMessages = append(f.messages.sessionMessages, &model.SessionMessage{
		Message:      model.Message{SessionID: workerSessionID, ID: id, Sender: model.SenderSession, At: f.now.Add(-ago), Text: text},
		ResponseKind: responseKind,
		Needs:        needs,
	})
}

// TestTriageServiceImplAskWithoutFinal covers:
// - when the bot asks the user to decide in a progress message after its last final answer, Kowalski takes that message up once it is a minute old and puts it on the queue
// - when the message that asks the user is younger than a minute, Kowalski leaves it and takes up nothing it took up before
// - when Kowalski took the message that asks the user up, the next round does not take it or the older final answer up again
// - when the bot never sent a final answer, Kowalski still takes up its progress message that asks the user
// - when the bot's newest progress message only informs, Kowalski takes up nothing new
// - when the message that asks the user came before the newest final answer, Kowalski takes up the final answer
// - when the user's reply is passed on to the task, the message that asks the user counts as answered, so Kowalski does not take it up after the user
func TestTriageServiceImplAskWithoutFinal(t *testing.T) {
	t.Run("when the bot asks the user to decide in a progress message after its last final answer, Kowalski takes that message up once it is a minute old and puts it on the queue", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "第一步做完了", 10*time.Minute)
		f.threads.stored[0].LastTriageMessageID = "m1"
		f.sayWithout("p1", "选 A 还是 B？", model.NeedsDecide, "progress", 2*time.Minute)
		f.answer("escalate_to_user", "", "", "decide", "选 A 还是 B", "A 快 B 稳；建议 B", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
		require.NotNil(t, f.items.items[workerSessionID+"/p1"])
		assert.Contains(t, f.llm.prompt, "选 A 还是 B？")
		thread := f.task(t)
		assert.Equal(t, "p1", thread.LastTriageMessageID)
		assert.Equal(t, model.ManagedThreadWaitingUser, thread.Status)
	})
	t.Run("when the message that asks the user is younger than a minute, Kowalski leaves it and takes up nothing it took up before", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "第一步做完了", 10*time.Minute)
		f.threads.stored[0].LastTriageMessageID = "m1"
		f.sayWithout("p1", "选 A 还是 B？", model.NeedsDecide, "progress", 30*time.Second)

		report := f.run(t)

		assert.Zero(t, report.Triaged())
		assert.Empty(t, f.llm.prompts)
		assert.Equal(t, "m1", f.task(t).LastTriageMessageID)
	})
	t.Run("when Kowalski took the message that asks the user up, the next round does not take it or the older final answer up again", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "第一步做完了", 10*time.Minute)
		f.threads.stored[0].LastTriageMessageID = "m1"
		f.sayWithout("p1", "要不要回滚？", model.NeedsOperate, "auxiliary", 2*time.Minute)
		f.answer("escalate_to_user", "", "", "operate", "回滚", "要用户操作回滚", false)
		f.run(t)

		report := f.run(t)

		assert.Zero(t, report.Triaged())
		assert.Len(t, f.llm.prompts, 1)
		assert.Equal(t, "p1", f.task(t).LastTriageMessageID)
	})
	t.Run("when the bot never sent a final answer, Kowalski still takes up its progress message that asks the user", func(t *testing.T) {
		f := newTriageFixture(t)
		f.sayWithout("p1", "MR 好了，请审", model.NeedsReview, "progress", 5*time.Minute)
		f.answer("escalate_to_user", "", "", "review", "审 MR", "MR 待审", false)

		report := f.run(t)

		assert.Equal(t, 1, report.DecisionCounts[model.TriageEscalate])
		assert.Equal(t, "p1", f.task(t).LastTriageMessageID)
	})
	t.Run("when the bot's newest progress message only informs, Kowalski takes up nothing new", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "第一步做完了", 10*time.Minute)
		f.threads.stored[0].LastTriageMessageID = "m1"
		f.sayWithout("p1", "跑到一半了", model.NeedsInfo, "progress", 5*time.Minute)

		report := f.run(t)

		assert.Zero(t, report.Triaged())
		assert.Equal(t, "m1", f.task(t).LastTriageMessageID)
	})
	t.Run("when the message that asks the user came before the newest final answer, Kowalski takes up the final answer", func(t *testing.T) {
		f := newTriageFixture(t)
		f.sayWithout("p1", "选 A 还是 B？", model.NeedsDecide, "progress", 10*time.Minute)
		f.say("m1", "按笔记选了 B，做完了", 5*time.Minute)

		f.run(t)

		assert.Equal(t, "m1", f.task(t).LastTriageMessageID)
	})
	t.Run("when the user's reply is passed on to the task, the message that asks the user counts as answered, so Kowalski does not take it up after the user", func(t *testing.T) {
		f := newTriageFixture(t)
		f.say("m1", "第一步做完了", 10*time.Minute)
		f.threads.stored[0].LastTriageMessageID = "m1"
		f.sayWithout("p1", "选 A 还是 B？", model.NeedsDecide, "progress", 2*time.Minute)

		_, err := f.taskFixture.service.Send(context.Background(), "1", &model.TaskSend{Kind: model.SendUserReply, Text: "用 B"})
		require.NoError(t, err)
		report := f.run(t)

		assert.Equal(t, "p1", f.task(t).LastTriageMessageID)
		assert.Zero(t, report.Triaged())
		assert.Empty(t, f.llm.prompts)
	})
}
