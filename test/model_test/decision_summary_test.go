package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestAwayTime covers:
// - when the human wrote before the message, returns the time between them
// - when the human never wrote, returns the longest away time
func TestAwayTime(t *testing.T) {
	t.Run("when the human wrote before the message, returns the time between them", func(t *testing.T) {
		human := &model.HumanMessage{Message: model.Message{At: time.Unix(1000, 0)}}
		message := &model.SessionMessage{Message: model.Message{At: time.Unix(1000+7*60, 0)}}

		assert.Equal(t, 7*time.Minute, model.AwayTime(message, human))
	})
	t.Run("when the human never wrote, returns the longest away time", func(t *testing.T) {
		assert.Equal(t, model.LongestAway, model.AwayTime(&model.SessionMessage{}, nil))
	})
}

// TestPlanDecisionContext covers:
// - when away is under 30 minutes, plans the last human message only without direction notes
// - when away is exactly 30 minutes, plans 3 exchanges
// - when away is under 24 hours, plans 3 exchanges without direction notes
// - when away is exactly 24 hours, plans 10 exchanges with direction notes
// - when away is the longest, plans 10 exchanges with direction notes
func TestPlanDecisionContext(t *testing.T) {
	t.Run("when away is under 30 minutes, plans the last human message only without direction notes", func(t *testing.T) {
		plan := model.PlanDecisionContext(29 * time.Minute)

		assert.True(t, plan.LastHumanOnly)
		assert.False(t, plan.WithDirectionNotes)
	})
	t.Run("when away is exactly 30 minutes, plans 3 exchanges", func(t *testing.T) {
		plan := model.PlanDecisionContext(30 * time.Minute)

		assert.False(t, plan.LastHumanOnly)
		assert.Equal(t, 3, plan.Exchanges)
	})
	t.Run("when away is under 24 hours, plans 3 exchanges without direction notes", func(t *testing.T) {
		plan := model.PlanDecisionContext(23 * time.Hour)

		assert.Equal(t, 3, plan.Exchanges)
		assert.False(t, plan.WithDirectionNotes)
	})
	t.Run("when away is exactly 24 hours, plans 10 exchanges with direction notes", func(t *testing.T) {
		plan := model.PlanDecisionContext(24 * time.Hour)

		assert.Equal(t, 10, plan.Exchanges)
		assert.True(t, plan.WithDirectionNotes)
	})
	t.Run("when away is the longest, plans 10 exchanges with direction notes", func(t *testing.T) {
		plan := model.PlanDecisionContext(model.LongestAway)

		assert.Equal(t, 10, plan.Exchanges)
		assert.True(t, plan.WithDirectionNotes)
	})
}

// TestDecisionContextPlanKeepsBackground covers:
// - when the plan is the last human message only, does not keep the background
// - when the plan has exchanges, keeps the background
func TestDecisionContextPlanKeepsBackground(t *testing.T) {
	t.Run("when the plan is the last human message only, does not keep the background", func(t *testing.T) {
		assert.False(t, model.PlanDecisionContext(time.Minute).KeepsBackground())
	})
	t.Run("when the plan has exchanges, keeps the background", func(t *testing.T) {
		assert.True(t, model.PlanDecisionContext(time.Hour).KeepsBackground())
	})
}

// TestDecisionContextPlanSelectMessages covers:
// - when the plan is the last human message only, returns that message and the message
// - when the plan is the last human message only and the human never wrote, returns the message
// - when the plan has exchanges, returns the newest 2 messages per exchange ending with the message
// - when the history is shorter than the exchanges, returns all of it
// - when the history is empty, returns the message
func TestDecisionContextPlanSelectMessages(t *testing.T) {
	message := &model.SessionMessage{Message: model.Message{ID: "target"}}
	human := &model.HumanMessage{Message: model.Message{ID: "human"}}
	history := func(ids ...string) []*model.Message {
		list := []*model.Message{}
		for _, id := range ids {
			list = append(list, &model.Message{ID: id})
		}
		return append(list, &message.Message)
	}
	ids := func(messages []*model.Message) []string {
		list := []string{}
		for _, m := range messages {
			list = append(list, m.ID)
		}
		return list
	}

	t.Run("when the plan is the last human message only, returns that message and the message", func(t *testing.T) {
		plan := model.PlanDecisionContext(time.Minute)

		assert.Equal(t, []string{"human", "target"}, ids(plan.SelectMessages(message, human, history("a", "b"))))
	})
	t.Run("when the plan is the last human message only and the human never wrote, returns the message", func(t *testing.T) {
		plan := model.PlanDecisionContext(time.Minute)

		assert.Equal(t, []string{"target"}, ids(plan.SelectMessages(message, nil, history("a"))))
	})
	t.Run("when the plan has exchanges, returns the newest 2 messages per exchange ending with the message", func(t *testing.T) {
		plan := model.PlanDecisionContext(time.Hour)

		selected := plan.SelectMessages(message, human, history("a", "b", "c", "d", "e", "f", "g"))

		assert.Equal(t, []string{"c", "d", "e", "f", "g", "target"}, ids(selected))
	})
	t.Run("when the history is shorter than the exchanges, returns all of it", func(t *testing.T) {
		plan := model.PlanDecisionContext(time.Hour)

		assert.Equal(t, []string{"a", "target"}, ids(plan.SelectMessages(message, human, history("a"))))
	})
	t.Run("when the history is empty, returns the message", func(t *testing.T) {
		plan := model.PlanDecisionContext(time.Hour)

		assert.Equal(t, []string{"target"}, ids(plan.SelectMessages(message, human, nil)))
	})
}

// TestNewDecisionSummary covers:
// - when created, carries the message ids, the away time and the content
// - when the away time is under 30 minutes, clears the background
// - when the away time is 30 minutes or more, keeps the background
// - when the content has no options, has an empty option list
func TestNewDecisionSummary(t *testing.T) {
	message := &model.SessionMessage{Message: model.Message{SessionID: "s1", ID: "m1"}}

	t.Run("when created, carries the message ids, the away time and the content", func(t *testing.T) {
		content := model.DecisionSummaryContent{Title: "t", Ask: "q", Options: []model.DecisionOption{{Key: "A", Text: "go"}}, Recommendation: "A", RecommendationReason: "safer"}

		summary := model.NewDecisionSummary(message, time.Hour, content)

		assert.Equal(t, "s1", summary.SessionID)
		assert.Equal(t, "m1", summary.MessageID)
		assert.Equal(t, time.Hour, summary.Away)
		assert.Equal(t, content, summary.DecisionSummaryContent)
		assert.False(t, summary.CreatedAt.IsZero())
	})
	t.Run("when the away time is under 30 minutes, clears the background", func(t *testing.T) {
		summary := model.NewDecisionSummary(message, 10*time.Minute, model.DecisionSummaryContent{Background: "b", Ask: "q"})

		assert.Empty(t, summary.Background)
		assert.Equal(t, "q", summary.Ask)
	})
	t.Run("when the away time is 30 minutes or more, keeps the background", func(t *testing.T) {
		summary := model.NewDecisionSummary(message, 30*time.Minute, model.DecisionSummaryContent{Background: "b"})

		assert.Equal(t, "b", summary.Background)
	})
	t.Run("when the content has no options, has an empty option list", func(t *testing.T) {
		summary := model.NewDecisionSummary(message, time.Hour, model.DecisionSummaryContent{})

		assert.NotNil(t, summary.Options)
		assert.Empty(t, summary.Options)
	})
}

// TestDecisionContextDropOldestMessage covers:
// - when there are several messages, drops the oldest and returns true
// - when only the message that needs the decision is left, keeps it and returns false
func TestDecisionContextDropOldestMessage(t *testing.T) {
	t.Run("when there are several messages, drops the oldest and returns true", func(t *testing.T) {
		decisionContext := &model.DecisionContext{Messages: []*model.Message{{ID: "old"}, {ID: "target"}}}

		dropped := decisionContext.DropOldestMessage()

		assert.True(t, dropped)
		assert.Equal(t, []*model.Message{{ID: "target"}}, decisionContext.Messages)
	})
	t.Run("when only the message that needs the decision is left, keeps it and returns false", func(t *testing.T) {
		decisionContext := &model.DecisionContext{Messages: []*model.Message{{ID: "target"}}}

		dropped := decisionContext.DropOldestMessage()

		assert.False(t, dropped)
		assert.Equal(t, []*model.Message{{ID: "target"}}, decisionContext.Messages)
	})
}

// TestDecisionSummaryContentText covers:
// - when every field is set, writes one labeled line per field and one line per option
// - when fields are empty, leaves their lines out
func TestDecisionSummaryContentText(t *testing.T) {
	t.Run("when every field is set, writes one labeled line per field and one line per option", func(t *testing.T) {
		content := model.DecisionSummaryContent{
			Title: "Pick a store", Background: "bg", Stuck: "stuck", Ask: "Which one?",
			Options:        []model.DecisionOption{{Key: "A", Text: "sqlite"}, {Key: "B", Text: "redis"}},
			Recommendation: "A", RecommendationReason: "simpler",
		}

		assert.Equal(t, "背景：bg\n卡点：stuck\n问题：Which one?\nA. sqlite\nB. redis\n建议：A，simpler", content.Text())
	})
	t.Run("when fields are empty, leaves their lines out", func(t *testing.T) {
		content := model.DecisionSummaryContent{Ask: "Accept the doc?"}

		assert.Equal(t, "问题：Accept the doc?", content.Text())
	})
}
