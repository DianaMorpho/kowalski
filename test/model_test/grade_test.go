package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func boolPtr(b bool) *bool { return &b }

// TestGradeConditionMatches covers:
// - when Needs is given, matches only messages that declare one of those needs
// - when ResponseKinds is given, matches only those kinds
// - when MentionsUser is true, matches only messages that mention the user
// - when MentionsUser is false, matches only messages that do not mention the user
// - when MentionsOnlyBots is true, matches only messages that mention only bots
// - when a condition is absent, matches any value
func TestGradeConditionMatches(t *testing.T) {
	t.Run("when Needs is given, matches only messages that declare one of those needs", func(t *testing.T) {
		c := model.GradeCondition{Needs: []string{"decide", "review"}}

		assert.True(t, c.Matches(model.GradeFacts{Needs: "review"}))
		assert.False(t, c.Matches(model.GradeFacts{Needs: "info"}))
		assert.False(t, c.Matches(model.GradeFacts{}))
	})
	t.Run("when ResponseKinds is given, matches only those kinds", func(t *testing.T) {
		c := model.GradeCondition{ResponseKinds: []string{"final", "progress"}}

		assert.True(t, c.Matches(model.GradeFacts{ResponseKind: "progress"}))
		assert.False(t, c.Matches(model.GradeFacts{ResponseKind: "auxiliary"}))
	})
	t.Run("when MentionsUser is true, matches only messages that mention the user", func(t *testing.T) {
		c := model.GradeCondition{MentionsUser: boolPtr(true)}

		assert.True(t, c.Matches(model.GradeFacts{MentionsUser: true}))
		assert.False(t, c.Matches(model.GradeFacts{MentionsUser: false}))
	})
	t.Run("when MentionsUser is false, matches only messages that do not mention the user", func(t *testing.T) {
		c := model.GradeCondition{MentionsUser: boolPtr(false)}

		assert.True(t, c.Matches(model.GradeFacts{MentionsUser: false}))
		assert.False(t, c.Matches(model.GradeFacts{MentionsUser: true}))
	})
	t.Run("when MentionsOnlyBots is true, matches only messages that mention only bots", func(t *testing.T) {
		c := model.GradeCondition{MentionsOnlyBots: boolPtr(true)}

		assert.True(t, c.Matches(model.GradeFacts{Needs: "operate", MentionsOnlyBots: true}))
		assert.False(t, c.Matches(model.GradeFacts{Needs: "operate", MentionsOnlyBots: false}))
	})
	t.Run("when a condition is absent, matches any value", func(t *testing.T) {
		c := model.GradeCondition{}

		assert.True(t, c.Matches(model.GradeFacts{Needs: "decide", ResponseKind: "x", MentionsUser: true, MentionsOnlyBots: true}))
	})
}

// TestNewGradeRule covers:
// - when the name and needs are valid, returns the rule
// - when the name is empty, returns ErrEmptyName
// - when the needs are unknown, returns ErrUnknownNeeds naming them
// - when the needs are an old level, returns ErrUnknownNeeds
func TestNewGradeRule(t *testing.T) {
	t.Run("when the name and needs are valid, returns the rule", func(t *testing.T) {
		rule, err := model.NewGradeRule("progress", model.NeedsInfo, model.GradeCondition{ResponseKinds: []string{"progress"}})

		require.NoError(t, err)
		assert.Equal(t, "progress", rule.Name)
		assert.Equal(t, "info", rule.Needs)
		assert.Equal(t, []string{"progress"}, rule.When.ResponseKinds)
	})
	t.Run("when the name is empty, returns ErrEmptyName", func(t *testing.T) {
		_, err := model.NewGradeRule("", model.NeedsDecide, model.GradeCondition{})

		assert.ErrorIs(t, err, model.ErrEmptyName)
	})
	t.Run("when the needs are unknown, returns ErrUnknownNeeds naming them", func(t *testing.T) {
		_, err := model.NewGradeRule("r", "later", model.GradeCondition{})

		assert.ErrorIs(t, err, model.ErrUnknownNeeds)
		assert.ErrorContains(t, err, `"later"`)
	})
	t.Run("when the needs are an old level, returns ErrUnknownNeeds", func(t *testing.T) {
		_, err := model.NewGradeRule("r", "P1", model.GradeCondition{})

		assert.ErrorIs(t, err, model.ErrUnknownNeeds)
	})
}

func newTestSessionMessage(sessionID, id, responseKind string) *model.SessionMessage {
	return &model.SessionMessage{
		Message:      model.Message{SessionID: sessionID, ID: id, Sender: model.SenderSession},
		ResponseKind: responseKind,
	}
}

func newTestCandidates(messages ...*model.SessionMessage) []*model.GradeCandidate {
	openIDs := &model.KnownOpenIDs{UserOpenIDs: []string{"ou_user1"}, BotOpenIDs: []string{"ou_bot1"}}
	return xslices.Map(messages, func(message *model.SessionMessage) *model.GradeCandidate {
		return &model.GradeCandidate{Message: message, OpenIDs: openIDs}
	})
}

func newTestGradeRules() []*model.GradeRule {
	return []*model.GradeRule{
		{Name: "final-answer", Needs: "decide", When: model.GradeCondition{ResponseKinds: []string{"final"}}},
		{Name: "progress", Needs: "info", When: model.GradeCondition{ResponseKinds: []string{"progress", "auxiliary"}, MentionsUser: boolPtr(false)}},
	}
}

func needsMap(grades []*model.Grade) map[string]string {
	return xslices.ToMap(grades, func(grade *model.Grade) (string, string) { return grade.SessionID + "/" + grade.MessageID, grade.Needs })
}

// TestRuleGraderGrade covers:
// - when a rule matches, returns its grade and counts it per needs and per rule
// - when several rules match, uses the first one
// - when no rule matches, returns no grade and counts it as unmatched
// - when the message mentions the user by open id or by mention back, does not match a rule for messages without a mention
// - when the message mentions only bots, a rule for bot-only mentions placed first wins over the declared needs
func TestRuleGraderGrade(t *testing.T) {
	t.Run("when a rule matches, returns its grade and counts it per needs and per rule", func(t *testing.T) {
		grader := &model.RuleGrader{Rules: newTestGradeRules()}

		grades, report := grader.Grade(newTestCandidates(newTestSessionMessage("s1", "a", "final"), newTestSessionMessage("s1", "b", "progress")))

		assert.Equal(t, map[string]string{"s1/a": "decide", "s1/b": "info"}, needsMap(grades))
		assert.Equal(t, map[string]int{"decide": 1, "info": 1}, report.NeedsCounts)
		assert.Equal(t, map[string]int{"final-answer": 1, "progress": 1}, report.RuleCounts)
		assert.Zero(t, report.Unmatched)
	})
	t.Run("when several rules match, uses the first one", func(t *testing.T) {
		grader := &model.RuleGrader{Rules: []*model.GradeRule{{Name: "first", Needs: "operate"}, {Name: "second", Needs: "info"}}}

		grades, _ := grader.Grade(newTestCandidates(newTestSessionMessage("s1", "a", "final")))

		require.Len(t, grades, 1)
		assert.Equal(t, "first", grades[0].Rule)
	})
	t.Run("when no rule matches, returns no grade and counts it as unmatched", func(t *testing.T) {
		grader := &model.RuleGrader{Rules: newTestGradeRules()}

		grades, report := grader.Grade(newTestCandidates(newTestSessionMessage("s1", "a", "")))

		assert.Empty(t, grades)
		assert.Equal(t, 1, report.Unmatched)
	})
	t.Run("when the message mentions the user by open id or by mention back, does not match a rule for messages without a mention", func(t *testing.T) {
		named := newTestSessionMessage("s1", "a", "progress")
		named.MentionOpenIDs = []string{"ou_user1"}
		back := newTestSessionMessage("s1", "b", "progress")
		back.MentionBack = true
		other := newTestSessionMessage("s1", "c", "progress")
		other.MentionOpenIDs = []string{"ou_other"}
		grader := &model.RuleGrader{Rules: newTestGradeRules()}

		grades, report := grader.Grade(newTestCandidates(named, back, other))

		assert.Equal(t, map[string]string{"s1/c": "info"}, needsMap(grades))
		assert.Equal(t, 2, report.Unmatched)
	})
	t.Run("when the message mentions only bots, a rule for bot-only mentions placed first wins over the declared needs", func(t *testing.T) {
		toBot := newTestSessionMessage("s1", "a", "final")
		toBot.Needs, toBot.MentionOpenIDs = model.NeedsOperate, []string{"ou_bot1"}
		toBoth := newTestSessionMessage("s1", "b", "final")
		toBoth.Needs, toBoth.MentionOpenIDs = model.NeedsOperate, []string{"ou_bot1", "ou_user1"}
		grader := &model.RuleGrader{Rules: []*model.GradeRule{
			{Name: "bot-only-mention", Needs: "info", When: model.GradeCondition{MentionsOnlyBots: boolPtr(true)}},
			{Name: "declared-operate", Needs: "operate", When: model.GradeCondition{Needs: []string{"operate"}}},
		}}

		grades, _ := grader.Grade(newTestCandidates(toBot, toBoth))

		assert.Equal(t, map[string]string{"s1/a": "info", "s1/b": "operate"}, needsMap(grades))
	})
}

// TestGradeRuleGrade covers:
// - when a rule grades a message, the grade carries the message ids, the rule needs and the rule name
func TestGradeRuleGrade(t *testing.T) {
	t.Run("when a rule grades a message, the grade carries the message ids, the rule needs and the rule name", func(t *testing.T) {
		rule := &model.GradeRule{Name: "final-answer", Needs: model.NeedsReview}

		grade := rule.Grade(newTestSessionMessage("s1", "m1", "final"))

		assert.Equal(t, "s1", grade.SessionID)
		assert.Equal(t, "m1", grade.MessageID)
		assert.Equal(t, "review", grade.Needs)
		assert.Equal(t, "final-answer", grade.Rule)
		assert.Empty(t, grade.Reason)
		assert.False(t, grade.GradedAt.IsZero())
	})
}

// TestGradeReport covers:
// - when grades are added, counts them per needs and per rule
// - when several grades are added at once, counts each of them
// - when messages are added as unmatched, counts them
// - when nothing is added, has empty counts
func TestGradeReport(t *testing.T) {
	t.Run("when grades are added, counts them per needs and per rule", func(t *testing.T) {
		report := model.NewGradeReport()

		report.Add(&model.Grade{Needs: "decide", Rule: "final-answer"})
		report.Add(&model.Grade{Needs: "info", Rule: "progress"})
		report.Add(&model.Grade{Needs: "info", Rule: "progress"})

		assert.Equal(t, map[string]int{"decide": 1, "info": 2}, report.NeedsCounts)
		assert.Equal(t, map[string]int{"final-answer": 1, "progress": 2}, report.RuleCounts)
	})
	t.Run("when several grades are added at once, counts each of them", func(t *testing.T) {
		report := model.NewGradeReport()

		report.Add(&model.Grade{Needs: "review", Rule: "llm"}, &model.Grade{Needs: "info", Rule: "llm"})

		assert.Equal(t, map[string]int{"review": 1, "info": 1}, report.NeedsCounts)
		assert.Equal(t, map[string]int{"llm": 2}, report.RuleCounts)
	})
	t.Run("when messages are added as unmatched, counts them", func(t *testing.T) {
		report := model.NewGradeReport()

		report.AddUnmatched()
		report.AddUnmatched()

		assert.Equal(t, 2, report.Unmatched)
	})
	t.Run("when nothing is added, has empty counts", func(t *testing.T) {
		report := model.NewGradeReport()

		assert.Empty(t, report.NeedsCounts)
		assert.Empty(t, report.RuleCounts)
		assert.Zero(t, report.Unmatched)
	})
}
