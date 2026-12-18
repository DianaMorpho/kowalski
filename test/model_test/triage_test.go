package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestNewTriageVerdict covers:
// - when the LLM decided one of the five decisions, takes it with its texts trimmed
// - when the decision is unknown, or an answer or push back has nothing to send, returns ErrBadTriageVerdict
// - when an escalation does not say what the user must do, asks the user to decide
// - when another decision names an action, such as none, takes it without one
func TestNewTriageVerdict(t *testing.T) {
	t.Run("when the LLM decided one of the five decisions, takes it with its texts trimmed", func(t *testing.T) {
		verdict, err := model.NewTriageVerdict(" auto_answer ", " 用 mockey ", " 笔记 ", "", "", "", false)

		require.NoError(t, err)
		assert.Equal(t, &model.TriageVerdict{Decision: model.TriageAutoAnswer, ReplyToWorker: "用 mockey", Basis: "笔记"}, verdict)
	})
	t.Run("when the decision is unknown, or an answer or push back has nothing to send, returns ErrBadTriageVerdict", func(t *testing.T) {
		_, unknown := model.NewTriageVerdict("maybe", "", "", "", "", "", false)
		_, empty := model.NewTriageVerdict("push_back", " ", "", "", "", "", false)

		assert.ErrorIs(t, unknown, model.ErrBadTriageVerdict)
		assert.ErrorIs(t, empty, model.ErrBadTriageVerdict)
	})
	t.Run("when an escalation does not say what the user must do, asks the user to decide", func(t *testing.T) {
		for _, action := range []string{"info", "none", ""} {
			verdict, err := model.NewTriageVerdict("escalate_to_user", "", "", action, "定", "…", false)

			require.NoError(t, err)
			assert.Equal(t, model.NeedsDecide, verdict.UserAction, action)
		}
	})
	t.Run("when another decision names an action, such as none, takes it without one", func(t *testing.T) {
		for _, action := range []string{"none", "", "operate"} {
			verdict, err := model.NewTriageVerdict("auto_answer", "用 mockey", "笔记", action, "", "", false)

			require.NoError(t, err)
			assert.Empty(t, verdict.UserAction, action)
		}
	})
}

// TestTriageVerdictEnforce covers:
// - when Kowalski answered alone fewer rounds than allowed, keeps the answer
// - when Kowalski answered alone as many rounds as allowed, turns an answer or push back into asking the user to decide, saying why
// - when the verdict asks the user, completes or ignores, keeps it whatever the rounds
func TestTriageVerdictEnforce(t *testing.T) {
	thread := &model.ManagedThread{TaskTitle: "补单测", AutoRoundCount: 2}
	t.Run("when Kowalski answered alone fewer rounds than allowed, keeps the answer", func(t *testing.T) {
		verdict := &model.TriageVerdict{Decision: model.TriageAutoAnswer, ReplyToWorker: "用 mockey"}

		assert.Same(t, verdict, verdict.Enforce(thread, 3))
	})
	t.Run("when Kowalski answered alone as many rounds as allowed, turns an answer or push back into asking the user to decide, saying why", func(t *testing.T) {
		for _, decision := range []model.TriageDecision{model.TriageAutoAnswer, model.TriagePushBack} {
			verdict := (&model.TriageVerdict{Decision: decision, ReplyToWorker: "补对比", Urgent: true}).Enforce(thread, 2)

			assert.Equal(t, model.TriageEscalate, verdict.Decision)
			assert.True(t, verdict.Forced)
			assert.True(t, verdict.Urgent)
			assert.Equal(t, model.NeedsDecide, verdict.UserAction)
			assert.Equal(t, "托管任务「补单测」需要你介入", verdict.Headline)
			assert.Contains(t, verdict.Summary, "Kowalski 已连续自动沟通 2 轮仍未收敛，转请人工介入")
			assert.Contains(t, verdict.Summary, "补对比")
		}
	})
	t.Run("when the verdict asks the user, completes or ignores, keeps it whatever the rounds", func(t *testing.T) {
		for _, decision := range []model.TriageDecision{model.TriageEscalate, model.TriageComplete, model.TriageIgnore} {
			verdict := &model.TriageVerdict{Decision: decision}

			assert.Same(t, verdict, verdict.Enforce(thread, 0))
		}
	})
}

// TestTriageVerdictMessages covers:
// - when Kowalski answers, the bot reads the answer and its basis under the answer label
// - when Kowalski pushes back, the bot reads it under the push back label without a basis
// - when Kowalski escalates, the item needs what the user must do, with Kowalski's summary and the thread's link
// - when Kowalski escalates, the notice names what to do, the task, its direction and bot, the summary, how to answer and the thread, with one request id per message
// - when the message link command found the message's link, the notice opens the message instead of the thread
func TestTriageVerdictMessages(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	thread := &model.ManagedThread{TaskTitle: "补单测", WorkerBotName: "Claude", ThreadLink: "https://chat.example.com/thread/1"}
	message := &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m1", At: now.Add(-time.Minute)}}
	t.Run("when Kowalski answers, the bot reads the answer and its basis under the answer label", func(t *testing.T) {
		verdict := &model.TriageVerdict{Decision: model.TriageAutoAnswer, ReplyToWorker: "用 mockey", Basis: "笔记规则"}

		assert.Equal(t, model.SendAnswer, verdict.SendKind())
		assert.Equal(t, "用 mockey\n\n依据：笔记规则", verdict.WorkerMessage())
	})
	t.Run("when Kowalski pushes back, the bot reads it under the push back label without a basis", func(t *testing.T) {
		verdict := &model.TriageVerdict{Decision: model.TriagePushBack, ReplyToWorker: "补对比", Basis: "x"}

		assert.Equal(t, model.SendPushback, verdict.SendKind())
		assert.Equal(t, "补对比", verdict.WorkerMessage())
	})
	t.Run("when Kowalski escalates, the item needs what the user must do, with Kowalski's summary and the thread's link", func(t *testing.T) {
		verdict := &model.TriageVerdict{Decision: model.TriageEscalate, UserAction: model.NeedsReview, Headline: "看方案", Summary: "方案在文档里，建议通过", Urgent: true}

		item := verdict.DecisionItem(message, thread, now)

		assert.Equal(t, "s1", item.SessionID)
		assert.Equal(t, "m1", item.MessageID)
		assert.Equal(t, model.NeedsReview, item.Needs)
		assert.Equal(t, model.DecisionItemPending, item.Status)
		assert.True(t, item.Urgent)
		assert.Equal(t, "https://chat.example.com/thread/1", item.SessionLink)
		assert.Equal(t, "看方案", item.Summary.Title)
		assert.Equal(t, "方案在文档里，建议通过", item.Summary.Ask)
		assert.False(t, item.NeedsSummary())
	})
	t.Run("when Kowalski escalates, the notice names what to do, the task, its direction and bot, the summary, how to answer and the thread, with one request id per message", func(t *testing.T) {
		verdict := &model.TriageVerdict{Decision: model.TriageEscalate, UserAction: model.NeedsReview, Headline: "看方案", Summary: "建议通过"}

		notice := verdict.UserNotice(thread, "proj", message, "")
		again := verdict.UserNotice(thread, "proj", message, "")
		other := verdict.UserNotice(thread, "proj", &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m2"}}, "")

		text := notice.Text()
		for _, part := range []string{"【需要你审阅】看方案", "托管任务「补单测」（方向 proj，Claude 在做）", "建议通过", "经 Kowalski 回复", "进话题直接接管", "https://chat.example.com/thread/1"} {
			assert.Contains(t, text, part)
		}
		assert.Equal(t, notice.RequestID, again.RequestID)
		assert.NotEqual(t, notice.RequestID, other.RequestID)
	})
	t.Run("when the message link command found the message's link, the notice opens the message instead of the thread", func(t *testing.T) {
		verdict := &model.TriageVerdict{Decision: model.TriageEscalate, UserAction: model.NeedsOperate, Headline: "授权", Summary: "点链接授权", Urgent: true}

		notice := verdict.UserNotice(thread, "proj", message, "https://chat.example.com/message/m1")

		assert.Equal(t, "https://chat.example.com/message/m1", notice.Link)
		assert.NotContains(t, notice.Text(), "https://chat.example.com/thread/1")
	})
}

// TestBotWentOn covers:
// - when the bot wrote after the newest message Kowalski saw, the bot went on
// - when only the user or other bots wrote after it, or nothing did, the bot did not go on
// - when the thread was empty when Kowalski saw it, any message of the bot counts
func TestBotWentOn(t *testing.T) {
	at := time.Date(2026, 12, 15, 22, 20, 30, 0, time.UTC)
	seen := &model.Message{SessionID: "s1", ID: "m1", Sender: model.SenderSession, At: at}
	t.Run("when the bot wrote after the newest message Kowalski saw, the bot went on", func(t *testing.T) {
		newest := []*model.Message{seen, {SessionID: "s1", ID: "m2", Sender: model.SenderSession, At: at.Add(30 * time.Second)}}

		assert.True(t, model.BotWentOn(newest, seen))
	})
	t.Run("when only the user or other bots wrote after it, or nothing did, the bot did not go on", func(t *testing.T) {
		newest := []*model.Message{
			seen,
			{SessionID: "s1", ID: "h1", Sender: model.SenderHuman, At: at.Add(20 * time.Second)},
			{SessionID: "s1", ID: "k1", Sender: model.SenderBot, At: at.Add(40 * time.Second)},
		}

		assert.False(t, model.BotWentOn(newest, seen))
		assert.False(t, model.BotWentOn([]*model.Message{seen}, seen))
	})
	t.Run("when the thread was empty when Kowalski saw it, any message of the bot counts", func(t *testing.T) {
		assert.True(t, model.BotWentOn([]*model.Message{seen}, nil))
		assert.False(t, model.BotWentOn(nil, nil))
	})
}
