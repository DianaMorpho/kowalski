package service_impl

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

//go:embed llm_grade_prompt.md
var llmGradeInstruction string

const llmGradeSchema = `{
  "type": "object",
  "properties": {
    "grades": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "id": {"type": "string"},
          "needs": {"type": "string", "enum": ["decide", "review", "operate", "track", "info"]},
          "reason": {"type": "string"}
        },
        "additionalProperties": false,
        "required": ["id", "needs", "reason"]
      }
    }
  },
  "additionalProperties": false,
  "required": ["grades"]
}`

type GradeServiceImpl struct {
	GradeRepo    repo.GradeRepo
	MessageRepo  repo.MessageRepo
	RuleLoader   GradeRuleLoader
	OpenIDReader OpenIDReader
	Asker        llm.Asker
}

type gradeItemPrompt struct {
	ID                   string `json:"id"`
	SessionTitle         string `json:"sessionTitle"`
	ResponseKind         string `json:"responseKind"`
	MentionsUser         bool   `json:"mentionsUser"`
	Text                 string `json:"text"`
	PreviousHumanMessage string `json:"previousHumanMessage"`
}

type gradeAnswer struct {
	Grades []struct {
		ID     string `json:"id"`
		Needs  string `json:"needs"`
		Reason string `json:"reason"`
	} `json:"grades"`
}

func (impl *GradeServiceImpl) Grade(ctx context.Context, userOpenID string, llmLimit int) (*model.GradeReport, error) {
	openIDs, err := impl.OpenIDReader.Read(userOpenID)
	if err != nil {
		return nil, err
	}
	report, err := impl.gradeByRules(ctx, openIDs)
	if err != nil {
		return nil, err
	}
	if llmLimit > 0 {
		grades, err := impl.gradeByLLM(ctx, openIDs, llmLimit)
		if err != nil {
			return nil, err
		}
		report.Add(grades...)
	}
	report.Remaining, err = impl.GradeRepo.CountUngraded(ctx)
	if err != nil {
		return nil, err
	}
	return report, nil
}

func (impl *GradeServiceImpl) gradeByRules(ctx context.Context, openIDs *model.KnownOpenIDs) (*model.GradeReport, error) {
	rules, err := impl.RuleLoader.Load()
	if err != nil {
		return nil, err
	}
	messages, err := impl.GradeRepo.ListUngraded(ctx, 0)
	if err != nil {
		return nil, err
	}
	candidates, err := impl.buildCandidates(ctx, messages, openIDs)
	if err != nil {
		return nil, err
	}
	grader := &model.RuleGrader{Rules: rules}
	grades, report := grader.Grade(candidates)
	if err := impl.GradeRepo.Save(ctx, grades); err != nil {
		return nil, err
	}
	return report, nil
}

func (impl *GradeServiceImpl) gradeByLLM(ctx context.Context, openIDs *model.KnownOpenIDs, limit int) ([]*model.Grade, error) {
	messages, err := impl.GradeRepo.ListUngraded(ctx, limit)
	if err != nil {
		return nil, err
	}
	candidates, err := impl.buildCandidates(ctx, messages, openIDs)
	if err != nil {
		return nil, err
	}
	var grades []*model.Grade
	for batch := range slices.Chunk(candidates, model.LLMGradeBatchSize) {
		batchGrades, err := impl.gradeBatch(ctx, batch)
		if err != nil {
			return nil, err
		}
		grades = append(grades, batchGrades...)
	}
	return grades, nil
}

func (impl *GradeServiceImpl) buildCandidates(ctx context.Context, messages []*model.SessionMessage, openIDs *model.KnownOpenIDs) ([]*model.GradeCandidate, error) {
	titleMap := map[string]string{}
	candidates := make([]*model.GradeCandidate, 0, len(messages))
	for _, message := range messages {
		title, found := titleMap[message.SessionID]
		if !found {
			cursor, err := impl.MessageRepo.GetCursor(ctx, message.SessionID)
			if err != nil && !errors.Is(err, model.ErrNotFound) {
				return nil, err
			}
			if cursor != nil {
				title = cursor.Title
			}
			titleMap[message.SessionID] = title
		}
		previousHuman, err := impl.MessageRepo.LastHumanMessageBefore(ctx, message.SessionID, message.At)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return nil, err
		}
		previousReceived, err := impl.MessageRepo.LastReceivedMessageBefore(ctx, message.SessionID, message.At)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return nil, err
		}
		candidates = append(candidates, &model.GradeCandidate{
			Message:          message,
			SessionTitle:     title,
			PreviousHuman:    previousHuman,
			PreviousReceived: previousReceived,
			OpenIDs:          openIDs,
		})
	}
	return candidates, nil
}

func (impl *GradeServiceImpl) gradeBatch(ctx context.Context, batch []*model.GradeCandidate) ([]*model.Grade, error) {
	prompt, err := buildGradePrompt(batch)
	if err != nil {
		return nil, err
	}
	var answer gradeAnswer
	if err := impl.Asker.Ask(llm.WithCallScope(ctx, gradeCallScope(batch)), prompt, json.RawMessage(llmGradeSchema), &answer); err != nil {
		return nil, fmt.Errorf("ask for grades: %w", err)
	}
	waitingMap := make(map[string]*model.GradeCandidate, len(batch))
	for i, candidate := range batch {
		waitingMap[promptItemID(i)] = candidate
	}
	grades := make([]*model.Grade, 0, len(batch))
	for _, item := range answer.Grades {
		candidate, waiting := waitingMap[item.ID]
		if !waiting {
			continue
		}
		grade, err := candidate.Grade(item.Needs, item.Reason)
		if err != nil {
			continue
		}
		grades = append(grades, grade)
		delete(waitingMap, item.ID)
	}
	if err := impl.GradeRepo.Save(ctx, grades); err != nil {
		return nil, err
	}
	return grades, nil
}

// gradeCallScope is the session of the batch's messages when they all come from one.
func gradeCallScope(batch []*model.GradeCandidate) llm.CallScope {
	sessionIDs := xslices.Uniq(xslices.Map(batch, func(candidate *model.GradeCandidate) string { return candidate.Message.SessionID }))
	if len(sessionIDs) != 1 {
		return llm.CallScope{}
	}
	return llm.CallScope{SessionID: sessionIDs[0]}
}

func promptItemID(index int) string {
	return strconv.Itoa(index + 1)
}

func buildGradePrompt(batch []*model.GradeCandidate) (string, error) {
	items := make([]gradeItemPrompt, 0, len(batch))
	for i, candidate := range batch {
		items = append(items, gradeItemPrompt{
			ID:                   promptItemID(i),
			SessionTitle:         candidate.SessionTitle,
			ResponseKind:         candidate.Message.ResponseKind,
			MentionsUser:         candidate.MentionsUser(),
			Text:                 candidate.Text(),
			PreviousHumanMessage: candidate.PreviousHumanText(),
		})
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("encode prompt items: %w", err)
	}
	return llmGradeInstruction + string(encoded), nil
}
