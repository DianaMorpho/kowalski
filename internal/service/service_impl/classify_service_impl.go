package service_impl

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const (
	maxSessionsToClassify      = 80
	maxSessionsToAutoClassify  = 30
	unassignedMessageCount     = 8
	directionExampleTitleCount = 5
)

//go:embed classify_prompt.md
var classifyInstruction string

//go:embed auto_classify_prompt.md
var autoClassifyInstruction string

const classificationSchema = `{
  "type": "object",
  "properties": {
    "directions": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "name": {"type": "string"},
          "description": {"type": "string"},
          "sessionIds": {"type": "array", "items": {"type": "string"}}
        },
        "additionalProperties": false,
        "required": ["name", "description", "sessionIds"]
      }
    },
    "unassigned": {"type": "array", "items": {"type": "string"}}
  },
  "additionalProperties": false,
  "required": ["directions", "unassigned"]
}`

const autoClassifySchema = `{
  "type": "object",
  "properties": {
    "sessions": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "session": {"type": "integer"},
          "direction": {"type": "integer"},
          "confidence": {"type": "string", "enum": ["high", "low"]},
          "reason": {"type": "string"}
        },
        "additionalProperties": false,
        "required": ["session", "direction", "confidence", "reason"]
      }
    }
  },
  "additionalProperties": false,
  "required": ["sessions"]
}`

type ClassifyServiceImpl struct {
	Asker              llm.Asker
	SessionLister      SessionLister
	TranscriptReader   TranscriptReader
	TurnSendReader     TurnSendReader
	DirectionRepo      repo.DirectionRepo
	MessageRepo        repo.MessageRepo
	ClassifyCursorRepo repo.ClassifyCursorRepo
}

type sessionPrompt struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	LastActivityAt time.Time `json:"lastActivityAt"`
	LastMessages   []string  `json:"lastMessages"`
}

type directionPrompt struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	SessionIDs  []string `json:"sessionIds"`
}

type classifyInput struct {
	Sessions           []sessionPrompt   `json:"sessions"`
	ExistingDirections []directionPrompt `json:"existingDirections"`
}

type classificationAnswer struct {
	Directions []directionPrompt `json:"directions"`
	Unassigned []string          `json:"unassigned"`
}

type unassignedPrompt struct {
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	Messages []string `json:"messages"`
}

type directionChoicePrompt struct {
	Number        int      `json:"number"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	SessionTitles []string `json:"sessionTitles"`
}

type autoClassifyInput struct {
	Directions []directionChoicePrompt `json:"directions"`
	Sessions   []unassignedPrompt      `json:"sessions"`
}

type sessionChoice struct {
	Session    int    `json:"session"`
	Direction  int    `json:"direction"`
	Confidence string `json:"confidence"`
	Reason     string `json:"reason"`
}

type autoClassifyAnswer struct {
	Sessions []sessionChoice `json:"sessions"`
}

func (impl *ClassifyServiceImpl) Classify(ctx context.Context, excludedBotAppIDs []string) (*model.Classification, error) {
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, err
	}
	summaries, err := impl.summarize(selectSessionsToClassify(sessions, excludedBotAppIDs))
	if err != nil {
		return nil, err
	}
	existing, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	prompt, err := buildClassifyPrompt(summaries, existing)
	if err != nil {
		return nil, err
	}

	var answer classificationAnswer
	if err := impl.Asker.Ask(ctx, prompt, json.RawMessage(classificationSchema), &answer); err != nil {
		return nil, fmt.Errorf("ask for classification: %w", err)
	}

	classification := &model.Classification{
		Directions: xslices.Map(answer.Directions, func(d directionPrompt) *model.ClassifiedDirection {
			return &model.ClassifiedDirection{Name: d.Name, Description: d.Description, SessionIDs: d.SessionIDs}
		}),
		Unassigned:           answer.Unassigned,
		UnreachableBotAppIDs: unreachableBotAppIDs,
	}
	knownIDs := xslices.Map(summaries, func(summary *model.SessionSummary) string { return summary.ID })
	classification.KeepKnownSessions(knownIDs)
	classification.DropEmptyDirections()
	return classification, nil
}

func (impl *ClassifyServiceImpl) SaveClassification(ctx context.Context, classification *model.Classification) ([]*model.Assignment, error) {
	if err := classification.Validate(); err != nil {
		return nil, err
	}
	var assignments []*model.Assignment
	err := impl.DirectionRepo.Transaction(ctx, func(r repo.DirectionRepo) (err error) {
		assignments, err = saveClassification(ctx, r, classification)
		return err
	})
	if err != nil {
		return nil, err
	}
	return assignments, nil
}

func saveClassification(ctx context.Context, directionRepo repo.DirectionRepo, classification *model.Classification) ([]*model.Assignment, error) {
	directions, err := directionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	assignments := make([]*model.Assignment, 0, len(classification.Directions))
	for _, classified := range classification.Directions {
		direction, found := xslices.Find(directions, func(d *model.Direction) bool { return d.Name == classified.Name })
		if !found {
			direction, err = createClassifiedDirection(ctx, directionRepo, classified)
			if err != nil {
				return nil, err
			}
			directions = append(directions, direction)
		}
		assignments = append(assignments, model.MoveSessions(classified.SessionIDs, directions, direction))
	}
	changed := xslices.Uniq(xslices.FlatMap(assignments, func(a *model.Assignment) []*model.Direction { return a.ChangedDirections }))
	if err := directionRepo.Update(ctx, changed...); err != nil {
		return nil, err
	}
	return assignments, nil
}

func createClassifiedDirection(ctx context.Context, directionRepo repo.DirectionRepo, classified *model.ClassifiedDirection) (*model.Direction, error) {
	direction, err := model.NewDirection(classified.Name, classified.Description)
	if err != nil {
		return nil, err
	}
	if err := directionRepo.Create(ctx, direction); err != nil {
		return nil, err
	}
	return direction, nil
}

func (impl *ClassifyServiceImpl) summarize(sessions []*model.Session) ([]*model.SessionSummary, error) {
	summaries := make([]*model.SessionSummary, 0, len(sessions))
	for _, session := range sessions {
		transcript, err := impl.read(session)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, model.NewSessionSummary(session, transcript))
	}
	return summaries, nil
}

func (impl *ClassifyServiceImpl) read(session *model.Session) (*model.Transcript, error) {
	if readsClaudeTranscript(session) {
		return impl.TranscriptReader.Read(session)
	}
	return impl.TurnSendReader.Read(session)
}

func selectSessionsToClassify(sessions []*model.Session, excludedBotAppIDs []string) []*model.Session {
	selected := xslices.Reject(sessions, func(s *model.Session) bool {
		return s.Closed || s.IsRemote() || s.IsAgentSubSession() || lacksClaudeTranscript(s) || slices.Contains(excludedBotAppIDs, s.BotAppID)
	})
	slices.SortStableFunc(selected, func(a, b *model.Session) int { return b.LastActivityAt.Compare(a.LastActivityAt) })
	return xslices.Take(selected, maxSessionsToClassify)
}

func buildClassifyPrompt(summaries []*model.SessionSummary, existing []*model.Direction) (string, error) {
	input := classifyInput{
		Sessions: xslices.Map(summaries, func(summary *model.SessionSummary) sessionPrompt {
			return sessionPrompt{
				ID:             summary.ID,
				Title:          summary.Title,
				LastActivityAt: summary.LastActivityAt,
				LastMessages:   summary.LastMessages,
			}
		}),
		ExistingDirections: xslices.Map(existing, func(direction *model.Direction) directionPrompt {
			return directionPrompt{Name: direction.Name, Description: direction.Description, SessionIDs: direction.SessionIDs}
		}),
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return "", fmt.Errorf("encode prompt input: %w", err)
	}
	return classifyInstruction + "\nInput:\n" + string(encoded) + "\n", nil
}

func (impl *ClassifyServiceImpl) ProposeForUnassigned(ctx context.Context) (*model.AutoClassification, error) {
	return impl.proposeForUnassigned(ctx)
}

func (impl *ClassifyServiceImpl) ClassifyUnassigned(ctx context.Context) (*model.AutoClassification, error) {
	classification, err := impl.proposeForUnassigned(ctx)
	if err != nil {
		return nil, err
	}
	if err := impl.assignConfidentMatches(ctx, classification.Matches); err != nil {
		return nil, err
	}
	cursors := xslices.Map(classification.Matches, func(m *model.DirectionMatch) *model.ClassifyCursor { return m.Session.Cursor() })
	if err := impl.ClassifyCursorRepo.Save(ctx, cursors...); err != nil {
		return nil, err
	}
	return classification, nil
}

func (impl *ClassifyServiceImpl) proposeForUnassigned(ctx context.Context) (*model.AutoClassification, error) {
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, err
	}
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	classification := &model.AutoClassification{Matches: []*model.DirectionMatch{}, UnreachableBotAppIDs: unreachableBotAppIDs}
	if len(directions) == 0 {
		return classification, nil
	}
	unassigned, err := impl.readUnassignedWithNews(ctx, model.ListUnassignedOpenSessions(sessions, directions))
	if err != nil {
		return nil, err
	}
	if len(unassigned) == 0 {
		return classification, nil
	}
	prompt, err := impl.buildAutoClassifyPrompt(ctx, unassigned, directions, sessions)
	if err != nil {
		return nil, err
	}
	var answer autoClassifyAnswer
	if err := impl.Asker.Ask(llm.WithCallScope(ctx, autoClassifyCallScope(unassigned)), prompt, json.RawMessage(autoClassifySchema), &answer); err != nil {
		return nil, fmt.Errorf("ask where unassigned sessions belong: %w", err)
	}
	classification.Matches = toDirectionMatches(&answer, unassigned, directions)
	return classification, nil
}

func (impl *ClassifyServiceImpl) readUnassignedWithNews(ctx context.Context, sessions []*model.Session) ([]*model.UnassignedSession, error) {
	slices.SortStableFunc(sessions, func(a, b *model.Session) int { return b.LastActivityAt.Compare(a.LastActivityAt) })
	cursors, err := impl.ClassifyCursorRepo.ListBySessions(ctx, xslices.Map(sessions, func(s *model.Session) string { return s.ID })...)
	if err != nil {
		return nil, err
	}
	cursorMap := xslices.ToMap(cursors, func(c *model.ClassifyCursor) (string, *model.ClassifyCursor) { return c.SessionID, c })
	selected := []*model.UnassignedSession{}
	for _, session := range sessions {
		if len(selected) == maxSessionsToAutoClassify {
			break
		}
		unassigned, err := impl.readUnassigned(ctx, session)
		if err != nil {
			return nil, err
		}
		if !unassigned.IsBlank() && unassigned.HasNewsSince(cursorMap[session.ID]) {
			selected = append(selected, unassigned)
		}
	}
	return selected, nil
}

func (impl *ClassifyServiceImpl) readUnassigned(ctx context.Context, session *model.Session) (*model.UnassignedSession, error) {
	messages, err := impl.MessageRepo.ListNewestMessages(ctx, session.ID, unassignedMessageCount)
	if err != nil {
		return nil, err
	}
	title, err := impl.readTitle(ctx, session)
	if err != nil {
		return nil, err
	}
	return &model.UnassignedSession{ID: session.ID, Title: title, Messages: messages}, nil
}

// readTitle prefers the title kept with the stored messages, which for a Claude Code session sums up the session,
// over the title botmux keeps, which is the start of the first message.
func (impl *ClassifyServiceImpl) readTitle(ctx context.Context, session *model.Session) (string, error) {
	title, err := readSessionTitle(ctx, impl.MessageRepo, session.ID)
	if err != nil {
		return "", err
	}
	return cmp.Or(title, session.Title), nil
}

func (impl *ClassifyServiceImpl) buildAutoClassifyPrompt(ctx context.Context, unassigned []*model.UnassignedSession, directions []*model.Direction, sessions []*model.Session) (string, error) {
	var input autoClassifyInput
	for i, session := range unassigned {
		input.Sessions = append(input.Sessions, unassignedPrompt{Number: i + 1, Title: session.Title, Messages: session.MessageLines()})
	}
	for i, direction := range directions {
		titles, err := impl.readExampleTitles(ctx, direction, sessions)
		if err != nil {
			return "", err
		}
		input.Directions = append(input.Directions, directionChoicePrompt{
			Number:        i + 1,
			Name:          direction.Name,
			Description:   direction.Description,
			SessionTitles: titles,
		})
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return "", fmt.Errorf("encode prompt input: %w", err)
	}
	return autoClassifyInstruction + "\nInput:\n" + string(encoded) + "\n", nil
}

// readExampleTitles reads the titles of the direction's sessions with the newest activity, to show what work the direction holds.
func (impl *ClassifyServiceImpl) readExampleTitles(ctx context.Context, direction *model.Direction, sessions []*model.Session) ([]string, error) {
	held := xslices.Filter(sessions, func(s *model.Session) bool { return slices.Contains(direction.SessionIDs, s.ID) })
	slices.SortStableFunc(held, func(a, b *model.Session) int { return b.LastActivityAt.Compare(a.LastActivityAt) })
	titles := []string{}
	for _, session := range xslices.Take(held, directionExampleTitleCount) {
		title, err := impl.readTitle(ctx, session)
		if err != nil {
			return nil, err
		}
		if title != "" {
			titles = append(titles, title)
		}
	}
	return titles, nil
}

// toDirectionMatches turns the numbers in the answer back into sessions and directions, dropping numbers that are not in
// the prompt and later answers for a session already answered; a direction number not in the prompt means no direction.
func toDirectionMatches(answer *autoClassifyAnswer, unassigned []*model.UnassignedSession, directions []*model.Direction) []*model.DirectionMatch {
	matches := []*model.DirectionMatch{}
	answeredMap := map[int]bool{}
	for _, choice := range answer.Sessions {
		if choice.Session < 1 || choice.Session > len(unassigned) || answeredMap[choice.Session] {
			continue
		}
		answeredMap[choice.Session] = true
		match := &model.DirectionMatch{Session: unassigned[choice.Session-1], Confidence: choice.Confidence, Reason: choice.Reason}
		if choice.Direction >= 1 && choice.Direction <= len(directions) {
			match.DirectionName = directions[choice.Direction-1].Name
		}
		matches = append(matches, match)
	}
	return matches
}

func (impl *ClassifyServiceImpl) assignConfidentMatches(ctx context.Context, matches []*model.DirectionMatch) error {
	confident := xslices.Filter(matches, (*model.DirectionMatch).ShouldAssign)
	if len(confident) == 0 {
		return nil
	}
	var assigned []*model.DirectionMatch
	err := impl.DirectionRepo.Transaction(ctx, func(r repo.DirectionRepo) error {
		assigned = nil
		for _, match := range confident {
			done, err := assignIfStillUnassigned(ctx, r, match)
			if err != nil {
				return err
			}
			if done {
				assigned = append(assigned, match)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, match := range assigned {
		match.Assigned = true
	}
	return nil
}

// assignIfStillUnassigned puts the session in the direction, unless the session went into a direction or the direction
// went away since the proposal was made.
func assignIfStillUnassigned(ctx context.Context, directionRepo repo.DirectionRepo, match *model.DirectionMatch) (bool, error) {
	holders, err := directionRepo.ListBySessions(ctx, match.Session.ID)
	if err != nil || len(holders) > 0 {
		return false, err
	}
	direction, err := directionRepo.GetByName(ctx, match.DirectionName)
	if errors.Is(err, model.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	direction.Assign(match.Session.ID)
	return true, directionRepo.Update(ctx, direction)
}

// autoClassifyCallScope is the session the LLM places when it places one.
func autoClassifyCallScope(unassigned []*model.UnassignedSession) llm.CallScope {
	if len(unassigned) != 1 {
		return llm.CallScope{}
	}
	return llm.CallScope{SessionID: unassigned[0].ID}
}
