package graderules

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/DianaMorpho/kowalski/internal/model"
)

//go:embed default_rules.json
var defaultRulesJSON []byte

type conditionFile struct {
	Needs              []string `json:"needs"`
	ResponseKinds      []string `json:"responseKinds"`
	MentionsUser       *bool    `json:"mentionsUser"`
	MentionsOnlyBots   *bool    `json:"mentionsOnlyBots"`
	AgentCollaboration *bool    `json:"agentCollaboration"`
	RaisedHand         *bool    `json:"raisedHand"`
}

type ruleFile struct {
	Name  string        `json:"name"`
	Needs string        `json:"needs"`
	When  conditionFile `json:"when"`
}

type Loader struct {
	Path string
}

func (l *Loader) Load() ([]*model.GradeRule, error) {
	data, err := os.ReadFile(l.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return parseRules(defaultRulesJSON)
	}
	if err != nil {
		return nil, fmt.Errorf("read rules %s: %w", l.Path, err)
	}
	return parseRules(data)
}

func parseRules(data []byte) ([]*model.GradeRule, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var files []ruleFile
	if err := decoder.Decode(&files); err != nil {
		return nil, fmt.Errorf("parse rules: %w", err)
	}
	rules := make([]*model.GradeRule, 0, len(files))
	for i, file := range files {
		rule, err := model.NewGradeRule(file.Name, file.Needs, model.GradeCondition(file.When))
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}
