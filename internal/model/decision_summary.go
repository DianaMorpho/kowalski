package model

import (
	"fmt"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	LongestAway = 365 * 24 * time.Hour

	shortAway            = 30 * time.Minute
	mediumAway           = 24 * time.Hour
	mediumAwayExchanges  = 3
	longAwayExchanges    = 10
	DecisionHistoryLimit = 2 * longAwayExchanges
)

type DecisionOption struct {
	Key  string
	Text string
}

type DecisionSummaryContent struct {
	Title                string
	Background           string
	Stuck                string
	Ask                  string
	Options              []DecisionOption
	Recommendation       string
	RecommendationReason string
}

func (c DecisionSummaryContent) Text() string {
	var b strings.Builder
	writeLabeledLine(&b, "背景：", c.Background)
	writeLabeledLine(&b, "卡点：", c.Stuck)
	writeLabeledLine(&b, "问题：", c.Ask)
	for _, option := range c.Options {
		fmt.Fprintf(&b, "%s. %s\n", option.Key, option.Text)
	}
	recommendation := xslices.Filter([]string{c.Recommendation, c.RecommendationReason}, func(s string) bool { return s != "" })
	writeLabeledLine(&b, "建议：", strings.Join(recommendation, "，"))
	return strings.TrimSpace(b.String())
}

func writeLabeledLine(b *strings.Builder, label, text string) {
	if text != "" {
		b.WriteString(label + text + "\n")
	}
}

type DecisionSummary struct {
	SessionID string
	MessageID string
	Away      time.Duration
	DecisionSummaryContent
	CreatedAt time.Time
}

func NewDecisionSummary(message *SessionMessage, away time.Duration, content DecisionSummaryContent) *DecisionSummary {
	if content.Options == nil {
		content.Options = []DecisionOption{}
	}
	if !PlanDecisionContext(away).KeepsBackground() {
		content.Background = ""
	}
	return &DecisionSummary{
		SessionID:              message.SessionID,
		MessageID:              message.ID,
		Away:                   away,
		DecisionSummaryContent: content,
		CreatedAt:              time.Now(),
	}
}

type DecisionSummaryResult struct {
	Summary *DecisionSummary
	Latency time.Duration
}

// AwayTime is how long the human was away from the session before the message; it is the longest away time when the human never wrote.
func AwayTime(message *SessionMessage, lastHuman *HumanMessage) time.Duration {
	if lastHuman == nil {
		return LongestAway
	}
	return message.At.Sub(lastHuman.At)
}

type DecisionContextPlan struct {
	LastHumanOnly      bool
	Exchanges          int
	WithDirectionNotes bool
}

func PlanDecisionContext(away time.Duration) DecisionContextPlan {
	switch {
	case away < shortAway:
		return DecisionContextPlan{LastHumanOnly: true}
	case away < mediumAway:
		return DecisionContextPlan{Exchanges: mediumAwayExchanges}
	default:
		return DecisionContextPlan{Exchanges: longAwayExchanges, WithDirectionNotes: true}
	}
}

func (p DecisionContextPlan) KeepsBackground() bool {
	return !p.LastHumanOnly
}

// SelectMessages returns the messages the summary is written from, oldest first, with the message that needs the decision last.
// history holds the session messages up to and including the message, oldest first.
func (p DecisionContextPlan) SelectMessages(message *SessionMessage, lastHuman *HumanMessage, history []*Message) []*Message {
	if p.LastHumanOnly {
		if lastHuman == nil {
			return []*Message{&message.Message}
		}
		return []*Message{&lastHuman.Message, &message.Message}
	}
	if len(history) == 0 {
		return []*Message{&message.Message}
	}
	count := 2 * p.Exchanges
	if len(history) > count {
		return history[len(history)-count:]
	}
	return history
}

type DecisionContext struct {
	SessionTitle   string
	Away           time.Duration
	DirectionNotes []string
	Messages       []*Message
}

// DropOldestMessage drops the oldest message but never the last one, which needs the decision.
func (c *DecisionContext) DropOldestMessage() bool {
	if len(c.Messages) <= 1 {
		return false
	}
	c.Messages = c.Messages[1:]
	return true
}
