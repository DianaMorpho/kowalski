package service_impl

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const (
	summaryMessageMaxLetters  = 800
	summaryDecisionMaxLetters = 4000
	summaryNotesMaxLetters    = 3000
	summaryPromptMaxLetters   = 16000
)

//go:embed decision_summary_prompt.md
var decisionSummaryInstruction string

const decisionSummarySchema = `{
  "type": "object",
  "properties": {
    "title": {"type": "string"},
    "background": {"type": "string"},
    "stuck": {"type": "string"},
    "ask": {"type": "string"},
    "options": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {"key": {"type": "string"}, "text": {"type": "string"}},
        "additionalProperties": false,
        "required": ["key", "text"]
      }
    },
    "recommendation": {"type": "string"},
    "recommendationReason": {"type": "string"}
  },
  "additionalProperties": false,
  "required": ["title", "background", "stuck", "ask", "options", "recommendation", "recommendationReason"]
}`

type DecisionSummaryServiceImpl struct {
	Asker            llm.Asker
	DecisionItemRepo repo.DecisionItemRepo
	MessageRepo      repo.MessageRepo
	DirectionRepo    repo.DirectionRepo
	NotesStore       NotesStore
}

type decisionOptionAnswer struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type decisionSummaryAnswer struct {
	Title                string                 `json:"title"`
	Background           string                 `json:"background"`
	Stuck                string                 `json:"stuck"`
	Ask                  string                 `json:"ask"`
	Options              []decisionOptionAnswer `json:"options"`
	Recommendation       string                 `json:"recommendation"`
	RecommendationReason string                 `json:"recommendationReason"`
}

func (impl *DecisionSummaryServiceImpl) Summarize(ctx context.Context, messageID string) (*model.DecisionSummaryResult, error) {
	item, err := impl.DecisionItemRepo.FindByMessageID(ctx, messageID)
	if err != nil {
		return nil, err
	}
	return impl.summarize(ctx, item)
}

func (impl *DecisionSummaryServiceImpl) SummarizeNeeded(ctx context.Context, limit int) ([]*model.DecisionSummaryResult, error) {
	pendingItems, err := impl.DecisionItemRepo.ListByStatus(ctx, model.DecisionItemPending)
	if err != nil {
		return nil, err
	}
	items := xslices.Filter(pendingItems, func(item *model.DecisionItem) bool { return item.NeedsSummary() })
	slices.SortStableFunc(items, func(a, b *model.DecisionItem) int { return b.MessageAt.Compare(a.MessageAt) })
	results := make([]*model.DecisionSummaryResult, 0, min(len(items), limit))
	for _, item := range xslices.Take(items, limit) {
		result, err := impl.summarize(ctx, item)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (impl *DecisionSummaryServiceImpl) summarize(ctx context.Context, item *model.DecisionItem) (*model.DecisionSummaryResult, error) {
	message, err := impl.MessageRepo.GetSessionMessage(ctx, item.SessionID, item.MessageID)
	if err != nil {
		return nil, err
	}
	lastHuman, err := impl.MessageRepo.LastHumanMessageBefore(ctx, message.SessionID, message.At)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	away := model.AwayTime(message, lastHuman)
	plan := model.PlanDecisionContext(away)

	var history []*model.Message
	if !plan.LastHumanOnly {
		history, err = impl.MessageRepo.ListMessagesUpTo(ctx, message, model.DecisionHistoryLimit)
		if err != nil {
			return nil, err
		}
	}
	var directionNotes []string
	if plan.WithDirectionNotes {
		directionNotes, err = impl.readDirectionNotes(ctx, message.SessionID)
		if err != nil {
			return nil, err
		}
	}
	cursor, err := impl.MessageRepo.GetCursor(ctx, message.SessionID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	title := ""
	if cursor != nil {
		title = cursor.Title
	}

	decisionContext := &model.DecisionContext{
		SessionTitle:   title,
		Away:           away,
		DirectionNotes: directionNotes,
		Messages:       plan.SelectMessages(message, lastHuman, history),
	}
	started := time.Now()
	prompt := buildDecisionSummaryPrompt(decisionContext)
	var answer decisionSummaryAnswer
	if err := impl.Asker.Ask(llm.WithCallScope(ctx, llm.CallScope{SessionID: message.SessionID}), prompt, json.RawMessage(decisionSummarySchema), &answer); err != nil {
		return nil, fmt.Errorf("ask for summary of message %q: %w", message.ID, err)
	}
	latency := time.Since(started)
	summary := model.NewDecisionSummary(message, away, answer.toContent())
	if err := impl.DecisionItemRepo.SaveSummary(ctx, summary); err != nil {
		return nil, err
	}
	return &model.DecisionSummaryResult{Summary: summary, Latency: latency}, nil
}

func (impl *DecisionSummaryServiceImpl) readDirectionNotes(ctx context.Context, sessionID string) ([]string, error) {
	directions, err := impl.DirectionRepo.ListBySessions(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	withNotes := xslices.Filter(directions, func(direction *model.Direction) bool { return direction.NotesFile != "" })
	notesList := make([]string, 0, len(withNotes))
	for _, direction := range withNotes {
		file, err := impl.NotesStore.Read(ctx, direction.NotesFile)
		if errors.Is(err, model.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read notes of direction %q: %w", direction.Name, err)
		}
		notesList = append(notesList, "### "+direction.Name+"\n"+model.AbbreviateText(model.NotesPlainText(file.Body), summaryNotesMaxLetters))
	}
	return notesList, nil
}

func (a *decisionSummaryAnswer) toContent() model.DecisionSummaryContent {
	return model.DecisionSummaryContent{
		Title:      a.Title,
		Background: a.Background,
		Stuck:      a.Stuck,
		Ask:        a.Ask,
		Options: xslices.Map(a.Options, func(option decisionOptionAnswer) model.DecisionOption {
			return model.DecisionOption{Key: option.Key, Text: option.Text}
		}),
		Recommendation:       a.Recommendation,
		RecommendationReason: a.RecommendationReason,
	}
}

func buildDecisionSummaryPrompt(decisionContext *model.DecisionContext) string {
	prompt := renderDecisionSummaryPrompt(decisionContext)
	for len([]rune(prompt)) > summaryPromptMaxLetters && decisionContext.DropOldestMessage() {
		prompt = renderDecisionSummaryPrompt(decisionContext)
	}
	return prompt
}

func renderDecisionSummaryPrompt(decisionContext *model.DecisionContext) string {
	var b strings.Builder
	b.WriteString(decisionSummaryInstruction)
	fmt.Fprintf(&b, "\n## Session title\n%s\n\n## Away time\n%s\n", decisionContext.SessionTitle, decisionContext.Away.Round(time.Minute))
	if len(decisionContext.DirectionNotes) > 0 {
		b.WriteString("\n## Direction notes\n")
		for _, notes := range decisionContext.DirectionNotes {
			b.WriteString(notes + "\n\n")
		}
	}
	messages := decisionContext.Messages
	last := len(messages) - 1
	b.WriteString("\n## Recent messages, oldest first\n")
	for _, message := range messages[:last] {
		fmt.Fprintf(&b, "[%s] %s\n\n", message.Sender, model.AbbreviateText(message.Text, summaryMessageMaxLetters))
	}
	decision := messages[last]
	fmt.Fprintf(&b, "\n## Message that needs the decision\n[%s] %s\n", decision.Sender, model.AbbreviateText(decision.Text, summaryDecisionMaxLetters))
	return b.String()
}
