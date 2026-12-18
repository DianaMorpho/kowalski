package graderules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/component/graderules"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func writeRules(t *testing.T, content string) *graderules.Loader {
	t.Helper()
	path := filepath.Join(t.TempDir(), "grade_rules.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return &graderules.Loader{Path: path}
}

// TestLoaderLoad covers:
// - when the file exists, loads its rules in order with their needs and conditions
// - when the file is missing, loads the built-in rules
// - when the file is not valid JSON, returns an error
// - when a rule has an unknown field, returns an error
// - when a rule still uses the old level key, returns an error
// - when a rule has unknown needs, returns an error naming them
// - when a rule still has needs urgent, returns an error
// - when a rule still uses a session task condition, returns an error
// - when a rule has no name, returns an error
func TestLoaderLoad(t *testing.T) {
	t.Run("when the file exists, loads its rules in order with their needs and conditions", func(t *testing.T) {
		loader := writeRules(t, `[
			{"name":"a","needs":"info","when":{"responseKinds":["progress"],"mentionsUser":false}},
			{"name":"b","needs":"operate","when":{"needs":["operate"]}},
			{"name":"c","needs":"review","when":{"needs":["review"]}},
			{"name":"d","needs":"info","when":{"mentionsOnlyBots":true}},
			{"name":"e","needs":"info","when":{"agentCollaboration":true,"raisedHand":false}}
		]`)

		rules, err := loader.Load()

		require.NoError(t, err)
		require.Len(t, rules, 5)
		assert.Equal(t, "a", rules[0].Name)
		assert.Equal(t, "info", rules[0].Needs)
		assert.Equal(t, []string{"progress"}, rules[0].When.ResponseKinds)
		assert.False(t, *rules[0].When.MentionsUser)
		assert.Equal(t, "b", rules[1].Name)
		assert.Equal(t, "operate", rules[1].Needs)
		assert.Equal(t, []string{"operate"}, rules[1].When.Needs)
		assert.Equal(t, "review", rules[2].Needs)
		assert.Equal(t, []string{"review"}, rules[2].When.Needs)
		assert.True(t, *rules[3].When.MentionsOnlyBots)
		assert.Nil(t, rules[0].When.MentionsOnlyBots)
		assert.True(t, *rules[4].When.AgentCollaboration)
		assert.False(t, *rules[4].When.RaisedHand)
		assert.Nil(t, rules[0].When.AgentCollaboration)
	})
	t.Run("when the file is missing, loads the built-in rules", func(t *testing.T) {
		loader := &graderules.Loader{Path: filepath.Join(t.TempDir(), "missing.json")}

		rules, err := loader.Load()

		require.NoError(t, err)
		needsMap := xslices.ToMap(rules, func(rule *model.GradeRule) (string, string) { return rule.Name, rule.Needs })
		declaredMap := xslices.ToMap(rules, func(rule *model.GradeRule) (string, []string) { return rule.Name, rule.When.Needs })
		assert.Equal(t, []string{"bot-only-mention", "agent-collaboration", "declared-decide", "declared-review", "declared-operate", "declared-track", "declared-info", "progress"},
			xslices.Map(rules, func(rule *model.GradeRule) string { return rule.Name }))
		assert.Equal(t, map[string]string{
			"bot-only-mention":    "info",
			"agent-collaboration": "info",
			"declared-decide":     "decide",
			"declared-review":     "review",
			"declared-operate":    "operate",
			"declared-track":      "track",
			"declared-info":       "info",
			"progress":            "info",
		}, needsMap)
		assert.Equal(t, []string{"decide"}, declaredMap["declared-decide"])
		assert.Equal(t, []string{"review"}, declaredMap["declared-review"])
		assert.Equal(t, []string{"operate"}, declaredMap["declared-operate"])
		assert.Equal(t, []string{"track"}, declaredMap["declared-track"])
		assert.Equal(t, []string{"info"}, declaredMap["declared-info"])
		assert.True(t, *rules[0].When.MentionsOnlyBots)
		assert.Empty(t, rules[0].When.Needs)
	})
	t.Run("when the file is not valid JSON, returns an error", func(t *testing.T) {
		_, err := writeRules(t, `[{`).Load()

		assert.Error(t, err)
	})
	t.Run("when a rule has an unknown field, returns an error", func(t *testing.T) {
		_, err := writeRules(t, `[{"name":"a","needs":"decide","when":{"responseKind":["final"]}}]`).Load()

		assert.Error(t, err)
	})
	t.Run("when a rule still uses the old level key, returns an error", func(t *testing.T) {
		_, err := writeRules(t, `[{"name":"a","level":"P1"}]`).Load()

		assert.ErrorContains(t, err, "level")
	})
	t.Run("when a rule has unknown needs, returns an error naming them", func(t *testing.T) {
		_, err := writeRules(t, `[{"name":"a","needs":"later"}]`).Load()

		assert.ErrorIs(t, err, model.ErrUnknownNeeds)
		assert.ErrorContains(t, err, "later")
	})
	t.Run("when a rule still has needs urgent, returns an error", func(t *testing.T) {
		_, err := writeRules(t, `[{"name":"a","needs":"urgent"}]`).Load()

		assert.ErrorIs(t, err, model.ErrUnknownNeeds)
	})
	t.Run("when a rule still uses a session task condition, returns an error", func(t *testing.T) {
		_, err := writeRules(t, `[{"name":"a","needs":"decide","when":{"sessionTaskKinds":["needs_you"]}}]`).Load()

		assert.ErrorContains(t, err, "sessionTaskKinds")
	})
	t.Run("when a rule has no name, returns an error", func(t *testing.T) {
		_, err := writeRules(t, `[{"needs":"decide"}]`).Load()

		assert.Error(t, err)
	})
}

// TestDefaultRulesGrade covers:
// - when a message only mentions other bots, grades it info even when it declares it needs a decision
// - when a session mentions back the bot whose message it answers, grades it info
// - when another bot started the session and the user has not written in it, grades its declared review info
// - when another bot started the session and the message raises its hand, keeps the needs it declares
// - when the user wrote in a session another bot started, keeps the needs its later messages declare
// - when the session reports progress without mentioning the user, grades it info
// - when the session declares no needs in its final message, leaves it to the LLM
func TestDefaultRulesGrade(t *testing.T) {
	rules, err := (&graderules.Loader{Path: filepath.Join(t.TempDir(), "missing.json")}).Load()
	require.NoError(t, err)
	grader := &model.RuleGrader{Rules: rules}
	openIDs := &model.KnownOpenIDs{UserOpenIDs: []string{"ou_user"}, BotOpenIDs: []string{"ou_bot"}}
	botMessage := &model.Message{Sender: model.SenderBot, Text: "[来自 Antigravity 的 @mention] @Claude 任务"}
	humanMessage := &model.HumanMessage{Message: model.Message{Sender: model.SenderHuman, Text: "看一下"}}
	grade := func(message *model.SessionMessage, previousHuman *model.HumanMessage, previousReceived *model.Message) []*model.Grade {
		grades, _ := grader.Grade([]*model.GradeCandidate{{
			Message:          message,
			PreviousHuman:    previousHuman,
			PreviousReceived: previousReceived,
			OpenIDs:          openIDs,
		}})
		return grades
	}
	final := func(needs string, mentions ...string) *model.SessionMessage {
		return &model.SessionMessage{Message: model.Message{ID: "m1"}, ResponseKind: "final", Needs: needs, MentionOpenIDs: mentions}
	}

	t.Run("when a message only mentions other bots, grades it info even when it declares it needs a decision", func(t *testing.T) {
		grades := grade(final(model.NeedsDecide, "ou_bot"), humanMessage, &humanMessage.Message)

		require.Len(t, grades, 1)
		assert.Equal(t, model.NeedsInfo, grades[0].Needs)
		assert.Equal(t, "bot-only-mention", grades[0].Rule)
	})
	t.Run("when a session mentions back the bot whose message it answers, grades it info", func(t *testing.T) {
		message := final(model.NeedsReview)
		message.MentionBack = true

		grades := grade(message, humanMessage, botMessage)

		require.Len(t, grades, 1)
		assert.Equal(t, model.NeedsInfo, grades[0].Needs)
		assert.Equal(t, "bot-only-mention", grades[0].Rule)
	})
	t.Run("when another bot started the session and the user has not written in it, grades its declared review info", func(t *testing.T) {
		grades := grade(final(model.NeedsReview, "ou_user"), nil, botMessage)

		require.Len(t, grades, 1)
		assert.Equal(t, model.NeedsInfo, grades[0].Needs)
		assert.Equal(t, "agent-collaboration", grades[0].Rule)
	})
	t.Run("when another bot started the session and the message raises its hand, keeps the needs it declares", func(t *testing.T) {
		message := final(model.NeedsDecide, "ou_user")
		message.RaisedHand = true

		grades := grade(message, nil, botMessage)

		require.Len(t, grades, 1)
		assert.Equal(t, model.NeedsDecide, grades[0].Needs)
	})
	t.Run("when the user wrote in a session another bot started, keeps the needs its later messages declare", func(t *testing.T) {
		grades := grade(final(model.NeedsReview, "ou_user"), humanMessage, botMessage)

		require.Len(t, grades, 1)
		assert.Equal(t, model.NeedsReview, grades[0].Needs)
	})
	t.Run("when the session reports progress without mentioning the user, grades it info", func(t *testing.T) {
		grades := grade(&model.SessionMessage{Message: model.Message{ID: "m1"}, ResponseKind: "progress"}, humanMessage, &humanMessage.Message)

		require.Len(t, grades, 1)
		assert.Equal(t, model.NeedsInfo, grades[0].Needs)
	})
	t.Run("when the session declares no needs in its final message, leaves it to the LLM", func(t *testing.T) {
		grades := grade(final(""), humanMessage, &humanMessage.Message)

		assert.Empty(t, grades)
	})
}
