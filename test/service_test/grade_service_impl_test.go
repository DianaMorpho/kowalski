package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

func newSessionMessage(sessionID, id string, minute int, responseKind string) *model.SessionMessage {
	return &model.SessionMessage{
		Message:        model.Message{SessionID: sessionID, ID: id, Sender: model.SenderSession, At: time.Unix(int64(minute)*60, 0), Text: "text of " + id},
		MentionOpenIDs: []string{},
		ResponseKind:   responseKind,
	}
}

func newTestGradeRules(t *testing.T) []*model.GradeRule {
	t.Helper()
	yes, no := true, false
	specs := []struct {
		name, needs string
		when        model.GradeCondition
	}{
		{"bot-only-mention", "info", model.GradeCondition{MentionsOnlyBots: &yes}},
		{"declared-operate", "operate", model.GradeCondition{Needs: []string{"operate"}}},
		{"final-answer", "decide", model.GradeCondition{ResponseKinds: []string{"final"}}},
		{"progress", "info", model.GradeCondition{ResponseKinds: []string{"progress", "auxiliary"}, MentionsUser: &no}},
	}
	rules := []*model.GradeRule{}
	for _, spec := range specs {
		rule, err := model.NewGradeRule(spec.name, spec.needs, spec.when)
		require.NoError(t, err)
		rules = append(rules, rule)
	}
	return rules
}

type promptItem struct {
	ID                   string `json:"id"`
	SessionTitle         string `json:"sessionTitle"`
	ResponseKind         string `json:"responseKind"`
	MentionsUser         bool   `json:"mentionsUser"`
	Text                 string `json:"text"`
	PreviousHumanMessage string `json:"previousHumanMessage"`
}

func parsePromptItems(t *testing.T, prompt string) []promptItem {
	t.Helper()
	var items []promptItem
	start := strings.LastIndex(prompt, "\n[")
	require.NoError(t, json.Unmarshal([]byte(prompt[start+1:]), &items))
	return items
}

func answerWith(t *testing.T, needs string, pick func(items []promptItem) []promptItem) func(prompt string) string {
	return func(prompt string) string {
		items := parsePromptItems(t, prompt)
		if pick != nil {
			items = pick(items)
		}
		entries := []string{}
		for _, item := range items {
			entries = append(entries, fmt.Sprintf(`{"id":%q,"needs":%q,"reason":"reason for %s"}`, item.ID, needs, item.Text))
		}
		return `{"grades":[` + strings.Join(entries, ",") + `]}`
	}
}

type gradeFixture struct {
	gradeRepo    *fakeGradeRepo
	messageRepo  *fakeMessageRepo
	loader       *fakeGradeRuleLoader
	openIDReader *fakeOpenIDReader
	asker        *fakeAsker
	service      *service_impl.GradeServiceImpl
}

func newGradeFixture(t *testing.T, messages ...*model.SessionMessage) *gradeFixture {
	t.Helper()
	f := &gradeFixture{
		gradeRepo:   newFakeGradeRepo(messages...),
		messageRepo: newFakeMessageRepo(),
		loader:      &fakeGradeRuleLoader{rules: newTestGradeRules(t)},
		openIDReader: &fakeOpenIDReader{openIDs: &model.KnownOpenIDs{
			UserOpenIDs: []string{"ou_user1", "ou_user1_in_app2"},
			BotOpenIDs:  []string{"ou_bot1", "ou_bot2"},
		}},
		asker: &fakeAsker{},
	}
	f.service = &service_impl.GradeServiceImpl{
		GradeRepo: f.gradeRepo, MessageRepo: f.messageRepo, RuleLoader: f.loader, OpenIDReader: f.openIDReader, Asker: f.asker,
	}
	return f
}

func newReceivedMessage(sessionID, id, sender string, minute int) model.Message {
	return model.Message{SessionID: sessionID, ID: id, Sender: sender, At: time.Unix(int64(minute)*60, 0), Text: "text of " + id}
}

func newRulelessGradeFixture(t *testing.T, messages ...*model.SessionMessage) *gradeFixture {
	t.Helper()
	f := newGradeFixture(t, messages...)
	f.loader.rules = nil
	return f
}

func newNumberedMessages(count int, responseKind string) []*model.SessionMessage {
	messages := []*model.SessionMessage{}
	for i := 1; i <= count; i++ {
		messages = append(messages, newSessionMessage("s1", fmt.Sprintf("m%d", i), i, responseKind))
	}
	return messages
}

// TestGradeServiceImplGrade covers:
// - when the rules grade the ungraded messages, stores the grades and returns the report
// - when the message mentions the user, grades it with the open ids read for the given user
// - when the message mentions the user by the open id another bot app gives the user, counts it as mentioning the user
// - when the message mentions only other bots, grades it info by rule bot-only-mention even if it declares operate
// - when the message mentions back and the session last received a bot's message, grades it info by rule bot-only-mention
// - when the message mentions back and a human wrote after the bot, does not grade it as bot-only
// - when the message mentions a bot and the user, does not grade it as bot-only
// - when the open ids cannot be read, returns the error and stores nothing
// - when the rules cannot be loaded, returns the error and stores nothing
// - when storing the grades fails, returns the error
// - when the llm limit is 0, does not ask Claude and reports the unmatched messages as remaining
// - when the rules leave messages ungraded, sends them to Claude and counts its grades under rule llm
// - when a message was graded by a rule in this run, does not send it to Claude
// - when there are more than 20 messages for Claude, asks in batches of 20
// - when there are more ungraded messages than the llm limit, sends only the newest ones and reports the rest as remaining
// - when a message has a session title, a previous human message and a long text, sends them with the text cut
// - when the session has no title or human message, sends empty ones
// - when asking Claude, numbers the messages 1, 2, 3 instead of using their ids and maps the answer back by number
// - when the answer has an unknown id, ignores it
// - when the answer has invalid needs, the old urgent, or misses a message, leaves that message without a grade
// - when the answer is valid, stores the needs with rule llm and the reason
// - when asking Claude, asks for one of decide, review, operate, track or info per item
// - when Claude answers each of decide, review, operate, track and info, stores each as given
// - when run again, asks nothing and changes nothing
// - when Claude fails, returns its error and stores no grade from it
func TestGradeServiceImplGrade(t *testing.T) {
	ctx := context.Background()
	const user = "ou_user1"

	t.Run("when the rules grade the ungraded messages, stores the grades and returns the report", func(t *testing.T) {
		f := newGradeFixture(t, newSessionMessage("s1", "a", 1, "final"), newSessionMessage("s1", "b", 2, ""))

		report, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, map[string]int{"decide": 1}, report.NeedsCounts)
		assert.Equal(t, 1, report.Unmatched)
		assert.Len(t, f.gradeRepo.grades, 1)
		assert.Equal(t, "final-answer", f.gradeRepo.grades["s1/a"].Rule)
	})
	t.Run("when the message mentions the user, grades it with the open ids read for the given user", func(t *testing.T) {
		message := newSessionMessage("s1", "a", 1, "progress")
		message.MentionOpenIDs = []string{user}
		f := newGradeFixture(t, message)

		report, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, user, f.openIDReader.userRead)
		assert.Equal(t, 1, report.Unmatched)
		assert.Empty(t, f.gradeRepo.grades)
	})
	t.Run("when the message mentions the user by the open id another bot app gives the user, counts it as mentioning the user", func(t *testing.T) {
		message := newSessionMessage("s1", "a", 1, "progress")
		message.MentionOpenIDs = []string{"ou_user1_in_app2"}
		f := newGradeFixture(t, message)

		report, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, 1, report.Unmatched)
		assert.Empty(t, f.gradeRepo.grades)
	})
	t.Run("when the message mentions only other bots, grades it info by rule bot-only-mention even if it declares operate", func(t *testing.T) {
		message := newSessionMessage("s1", "a", 1, "final")
		message.Needs, message.MentionOpenIDs = model.NeedsOperate, []string{"ou_bot1", "ou_bot2"}
		f := newGradeFixture(t, message)

		report, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, map[string]int{"bot-only-mention": 1}, report.RuleCounts)
		assert.Equal(t, "info", f.gradeRepo.grades["s1/a"].Needs)
	})
	t.Run("when the message mentions back and the session last received a bot's message, grades it info by rule bot-only-mention", func(t *testing.T) {
		message := newSessionMessage("s1", "a", 5, "final")
		message.Needs, message.MentionBack = model.NeedsOperate, true
		f := newGradeFixture(t, message)
		f.messageRepo.humanMessages = []*model.HumanMessage{{Message: newReceivedMessage("s1", "h1", model.SenderHuman, 1)}}
		f.messageRepo.botMessages = []*model.BotMessage{{Message: newReceivedMessage("s1", "b1", model.SenderBot, 3)}}

		_, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, "bot-only-mention", f.gradeRepo.grades["s1/a"].Rule)
		assert.Equal(t, "info", f.gradeRepo.grades["s1/a"].Needs)
	})
	t.Run("when the message mentions back and a human wrote after the bot, does not grade it as bot-only", func(t *testing.T) {
		message := newSessionMessage("s1", "a", 5, "final")
		message.Needs, message.MentionBack = model.NeedsOperate, true
		f := newGradeFixture(t, message)
		f.messageRepo.botMessages = []*model.BotMessage{{Message: newReceivedMessage("s1", "b1", model.SenderBot, 1)}}
		f.messageRepo.humanMessages = []*model.HumanMessage{{Message: newReceivedMessage("s1", "h1", model.SenderHuman, 3)}}

		_, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, "declared-operate", f.gradeRepo.grades["s1/a"].Rule)
		assert.Equal(t, "operate", f.gradeRepo.grades["s1/a"].Needs)
	})
	t.Run("when the message mentions a bot and the user, does not grade it as bot-only", func(t *testing.T) {
		message := newSessionMessage("s1", "a", 1, "final")
		message.Needs, message.MentionOpenIDs = model.NeedsOperate, []string{"ou_bot1", "ou_user1_in_app2"}
		f := newGradeFixture(t, message)

		_, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Equal(t, "declared-operate", f.gradeRepo.grades["s1/a"].Rule)
	})
	t.Run("when the open ids cannot be read, returns the error and stores nothing", func(t *testing.T) {
		f := newGradeFixture(t, newSessionMessage("s1", "a", 1, "final"))
		f.openIDReader.err = errors.New("bad bots-info.json")

		_, err := f.service.Grade(ctx, user, 0)

		assert.ErrorContains(t, err, "bad bots-info.json")
		assert.Empty(t, f.gradeRepo.grades)
	})
	t.Run("when the rules cannot be loaded, returns the error and stores nothing", func(t *testing.T) {
		errLoad := errors.New("bad rules")
		f := newGradeFixture(t, newSessionMessage("s1", "a", 1, "final"))
		f.loader.err = errLoad

		_, err := f.service.Grade(ctx, user, 0)

		assert.ErrorIs(t, err, errLoad)
		assert.Empty(t, f.gradeRepo.grades)
	})
	t.Run("when storing the grades fails, returns the error", func(t *testing.T) {
		errSave := errors.New("disk full")
		f := newGradeFixture(t, newSessionMessage("s1", "a", 1, "final"))
		f.gradeRepo.saveErr = errSave

		_, err := f.service.Grade(ctx, user, 0)

		assert.ErrorIs(t, err, errSave)
	})
	t.Run("when the llm limit is 0, does not ask Claude and reports the unmatched messages as remaining", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "a", 1, "final"))

		report, err := f.service.Grade(ctx, user, 0)

		require.NoError(t, err)
		assert.Empty(t, f.asker.prompts)
		assert.Equal(t, 1, report.Remaining)
	})
	t.Run("when the rules leave messages ungraded, sends them to Claude and counts its grades under rule llm", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "a", 1, "final"), newSessionMessage("s1", "b", 2, "final"))
		f.asker.reply = answerWith(t, "decide", nil)

		report, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		assert.Equal(t, 2, report.Unmatched)
		assert.Equal(t, map[string]int{"decide": 2}, report.NeedsCounts)
		assert.Equal(t, map[string]int{"llm": 2}, report.RuleCounts)
		assert.Zero(t, report.Remaining)
		assert.Equal(t, []llm.CallScope{{SessionID: "s1"}}, f.asker.scopes, "a batch from one session is about that session")
	})
	t.Run("when a message was graded by a rule in this run, does not send it to Claude", func(t *testing.T) {
		f := newGradeFixture(t, newSessionMessage("s1", "a", 1, "final"), newSessionMessage("s1", "b", 2, ""))
		f.asker.reply = answerWith(t, "info", nil)

		_, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		items := parsePromptItems(t, f.asker.prompt)
		require.Len(t, items, 1)
		assert.Equal(t, "text of b", items[0].Text)
		assert.Equal(t, "final-answer", f.gradeRepo.grades["s1/a"].Rule)
	})
	t.Run("when there are more than 20 messages for Claude, asks in batches of 20", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newNumberedMessages(45, "final")...)
		f.asker.reply = answerWith(t, "info", nil)

		report, err := f.service.Grade(ctx, user, 100)

		require.NoError(t, err)
		require.Len(t, f.asker.prompts, 3)
		assert.Len(t, parsePromptItems(t, f.asker.prompts[0]), 20)
		assert.Len(t, parsePromptItems(t, f.asker.prompts[2]), 5)
		assert.Equal(t, 45, report.NeedsCounts["info"])
		assert.Zero(t, report.Remaining)
	})
	t.Run("when there are more ungraded messages than the llm limit, sends only the newest ones and reports the rest as remaining", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newNumberedMessages(5, "final")...)
		f.asker.reply = answerWith(t, "decide", nil)

		report, err := f.service.Grade(ctx, user, 2)

		require.NoError(t, err)
		items := parsePromptItems(t, f.asker.prompt)
		require.Len(t, items, 2)
		assert.Equal(t, "text of m5", items[0].Text)
		assert.Equal(t, "text of m4", items[1].Text)
		assert.Equal(t, 3, report.Remaining)
	})
	t.Run("when a message has a session title, a previous human message and a long text, sends them with the text cut", func(t *testing.T) {
		message := newSessionMessage("s1", "m1", 10, "final")
		message.Text = strings.Repeat("字", 2000)
		message.MentionBack = true
		human := &model.HumanMessage{Message: model.Message{SessionID: "s1", ID: "h1", Sender: model.SenderHuman, At: message.At.Add(-time.Minute), Text: strings.Repeat("a", 400)}}
		f := newRulelessGradeFixture(t, message)
		f.messageRepo.humanMessages = []*model.HumanMessage{human}
		f.messageRepo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Title: "fix login"}
		f.asker.reply = answerWith(t, "decide", nil)

		_, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		items := parsePromptItems(t, f.asker.prompt)
		require.Len(t, items, 1)
		assert.Equal(t, "fix login", items[0].SessionTitle)
		assert.Equal(t, "final", items[0].ResponseKind)
		assert.True(t, items[0].MentionsUser)
		assert.Len(t, []rune(items[0].Text), 1500)
		assert.Len(t, items[0].PreviousHumanMessage, 300)
	})
	t.Run("when the session has no title or human message, sends empty ones", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 10, "final"))
		f.asker.reply = answerWith(t, "decide", nil)

		_, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		items := parsePromptItems(t, f.asker.prompt)
		assert.Empty(t, items[0].SessionTitle)
		assert.Empty(t, items[0].PreviousHumanMessage)
	})
	t.Run("when asking Claude, numbers the messages 1, 2, 3 instead of using their ids and maps the answer back by number", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "toolu_a:0", 1, "final"), newSessionMessage("s1", "toolu_b:0", 2, "final"))
		f.asker.answer = `{"grades":[{"id":"1","needs":"info","reason":"r"},{"id":"2","needs":"review","reason":"r"}]}`

		_, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		items := parsePromptItems(t, f.asker.prompt)
		assert.Equal(t, []string{"1", "2"}, []string{items[0].ID, items[1].ID})
		assert.Equal(t, "text of toolu_b:0", items[0].Text)
		assert.Equal(t, "info", f.gradeRepo.grades["s1/toolu_b:0"].Needs)
		assert.Equal(t, "review", f.gradeRepo.grades["s1/toolu_a:0"].Needs)
	})
	t.Run("when the answer has an unknown id, ignores it", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 1, "final"))
		f.asker.answer = `{"grades":[{"id":"1","needs":"decide","reason":"r"},{"id":"m1","needs":"track","reason":"x"}]}`

		report, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		assert.Equal(t, map[string]int{"decide": 1}, report.NeedsCounts)
		assert.Len(t, f.gradeRepo.grades, 1)
	})
	t.Run("when the answer has invalid needs, the old urgent, or misses a message, leaves that message without a grade", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 1, "final"), newSessionMessage("s1", "m2", 2, "final"), newSessionMessage("s1", "m3", 3, "final"))
		f.asker.answer = `{"grades":[{"id":"1","needs":"later","reason":"r"},{"id":"2","needs":"urgent","reason":"r"}]}`

		report, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		assert.Empty(t, f.gradeRepo.grades)
		assert.Equal(t, 3, report.Remaining)
	})
	t.Run("when the answer is valid, stores the needs with rule llm and the reason", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 1, "final"))
		f.asker.reply = answerWith(t, "operate", nil)

		_, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		grade := f.gradeRepo.grades["s1/m1"]
		require.NotNil(t, grade)
		assert.Equal(t, "operate", grade.Needs)
		assert.Equal(t, "llm", grade.Rule)
		assert.Equal(t, "reason for text of m1", grade.Reason)
	})
	t.Run("when asking Claude, asks for one of decide, review, operate, track or info per item", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 1, "final"))
		f.asker.reply = answerWith(t, "info", nil)

		_, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		assert.Contains(t, string(f.asker.schema), `"needs": {"type": "string", "enum": ["decide", "review", "operate", "track", "info"]}`)
		assert.Contains(t, string(f.asker.schema), `"required": ["id", "needs", "reason"]`)
		assert.Contains(t, f.asker.prompt, "its needs (decide, review, operate, track or info)")
	})
	t.Run("when Claude answers each of decide, review, operate, track and info, stores each as given", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newNumberedMessages(5, "final")...)
		f.asker.answer = `{"grades":[
			{"id":"1","needs":"decide","reason":"r"},
			{"id":"2","needs":"review","reason":"r"},
			{"id":"3","needs":"operate","reason":"r"},
			{"id":"4","needs":"track","reason":"r"},
			{"id":"5","needs":"info","reason":"r"}
		]}`

		report, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		assert.Equal(t, map[string]int{"decide": 1, "review": 1, "operate": 1, "track": 1, "info": 1}, report.NeedsCounts)
		assert.Equal(t, "decide", f.gradeRepo.grades["s1/m5"].Needs)
		assert.Equal(t, "review", f.gradeRepo.grades["s1/m4"].Needs)
		assert.Equal(t, "operate", f.gradeRepo.grades["s1/m3"].Needs)
		assert.Equal(t, "track", f.gradeRepo.grades["s1/m2"].Needs)
		assert.Equal(t, "info", f.gradeRepo.grades["s1/m1"].Needs)
	})
	t.Run("when run again, asks nothing and changes nothing", func(t *testing.T) {
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 1, "final"))
		f.asker.reply = answerWith(t, "decide", nil)
		_, err := f.service.Grade(ctx, user, 10)
		require.NoError(t, err)

		report, err := f.service.Grade(ctx, user, 10)

		require.NoError(t, err)
		assert.Len(t, f.asker.prompts, 1)
		assert.Empty(t, report.NeedsCounts)
		assert.Equal(t, "reason for text of m1", f.gradeRepo.grades["s1/m1"].Reason)
	})
	t.Run("when Claude fails, returns its error and stores no grade from it", func(t *testing.T) {
		errAsk := errors.New("ask failed")
		f := newRulelessGradeFixture(t, newSessionMessage("s1", "m1", 1, "final"))
		f.asker.err = errAsk

		_, err := f.service.Grade(ctx, user, 10)

		assert.ErrorIs(t, err, errAsk)
		assert.Empty(t, f.gradeRepo.grades)
	})
}
