package model

import (
	"fmt"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type Grade struct {
	SessionID string
	MessageID string
	Needs     string
	Rule      string
	Reason    string
	GradedAt  time.Time
}

type GradeFacts struct {
	Needs            string
	ResponseKind     string
	MentionsUser     bool
	MentionsOnlyBots bool
	// AgentCollaboration says the session works for another bot: see GradeCandidate.InAgentCollaboration.
	AgentCollaboration bool
	RaisedHand         bool
}

type GradeCondition struct {
	Needs              []string
	ResponseKinds      []string
	MentionsUser       *bool
	MentionsOnlyBots   *bool
	AgentCollaboration *bool
	RaisedHand         *bool
}

func (c GradeCondition) Matches(f GradeFacts) bool {
	return (len(c.Needs) == 0 || slices.Contains(c.Needs, f.Needs)) &&
		(len(c.ResponseKinds) == 0 || slices.Contains(c.ResponseKinds, f.ResponseKind)) &&
		matchesFlag(c.MentionsUser, f.MentionsUser) &&
		matchesFlag(c.MentionsOnlyBots, f.MentionsOnlyBots) &&
		matchesFlag(c.AgentCollaboration, f.AgentCollaboration) &&
		matchesFlag(c.RaisedHand, f.RaisedHand)
}

func matchesFlag(want *bool, fact bool) bool {
	return want == nil || *want == fact
}

type GradeRule struct {
	Name  string
	Needs string
	When  GradeCondition
}

func NewGradeRule(name, needs string, when GradeCondition) (*GradeRule, error) {
	if name == "" {
		return nil, ErrEmptyName
	}
	if !IsNeeds(needs) {
		return nil, fmt.Errorf("rule %q has needs %q, want decide, review, operate, track or info: %w", name, needs, ErrUnknownNeeds)
	}
	return &GradeRule{Name: name, Needs: needs, When: when}, nil
}

func (r *GradeRule) Grade(message *SessionMessage) *Grade {
	return &Grade{
		SessionID: message.SessionID,
		MessageID: message.ID,
		Needs:     r.Needs,
		Rule:      r.Name,
		GradedAt:  time.Now(),
	}
}

type RuleGrader struct {
	Rules []*GradeRule
}

func (g *RuleGrader) Grade(candidates []*GradeCandidate) ([]*Grade, *GradeReport) {
	grades := make([]*Grade, 0, len(candidates))
	report := NewGradeReport()
	for _, candidate := range candidates {
		rule := g.findRule(candidate.Facts())
		if rule == nil {
			report.AddUnmatched()
			continue
		}
		grade := rule.Grade(candidate.Message)
		grades = append(grades, grade)
		report.Add(grade)
	}
	return grades, report
}

func (g *RuleGrader) findRule(facts GradeFacts) *GradeRule {
	rule, _ := xslices.Find(g.Rules, func(rule *GradeRule) bool { return rule.When.Matches(facts) })
	return rule
}

type GradeReport struct {
	NeedsCounts map[string]int
	RuleCounts  map[string]int
	Unmatched   int
	Remaining   int
}

func NewGradeReport() *GradeReport {
	return &GradeReport{NeedsCounts: map[string]int{}, RuleCounts: map[string]int{}}
}

func (r *GradeReport) Add(grades ...*Grade) {
	for _, grade := range grades {
		r.NeedsCounts[grade.Needs]++
		r.RuleCounts[grade.Rule]++
	}
}

func (r *GradeReport) AddUnmatched() {
	r.Unmatched++
}
