package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

type fakeRoundSteps struct {
	service.DirectionService
	service.ClassifyService
	calls        []string
	errMap       map[string]error
	cancelAfter  string
	cancel       context.CancelFunc
	notesUpdates []*model.NotesUpdate
}

func (f *fakeRoundSteps) call(step, call string) error {
	f.calls = append(f.calls, call)
	if step == f.cancelAfter {
		f.cancel()
	}
	return f.errMap[step]
}

func (f *fakeRoundSteps) Sync(ctx context.Context, excludedBotAppIDs []string) (*model.SyncReport, error) {
	return model.NewSyncReport(nil), f.call(model.RoundStepSync, "sync")
}

func (f *fakeRoundSteps) SyncSession(ctx context.Context, sessionID string) error {
	return nil
}

func (f *fakeRoundSteps) Grade(ctx context.Context, userOpenID string, llmLimit int) (*model.GradeReport, error) {
	return model.NewGradeReport(), f.call(model.RoundStepGrade, fmt.Sprintf("grade %s %d", userOpenID, llmLimit))
}

func (f *fakeRoundSteps) Update(ctx context.Context) (*model.DecisionItemReport, error) {
	return &model.DecisionItemReport{}, f.call(model.RoundStepUpdateDecisionItems, "update-decision-items")
}

func (f *fakeRoundSteps) SendUrgentMessages(ctx context.Context) (int, error) {
	return 1, f.call(model.RoundStepSendUrgentDecisions, "send-urgent-decisions")
}

func (f *fakeRoundSteps) LinkMessages(ctx context.Context) (int, error) {
	return 2, f.call(model.RoundStepLinkDecisionMessages, "link-decision-messages")
}

func (f *fakeRoundSteps) SetStatus(ctx context.Context, sessionID, messageID, status string) (*model.DecisionItem, error) {
	return nil, errors.New("not used by a round")
}

func (f *fakeRoundSteps) Escalate(ctx context.Context, item *model.DecisionItem) (*model.DecisionItem, error) {
	return nil, errors.New("not used by a round")
}

func (f *fakeRoundSteps) SettleByKowalski(ctx context.Context, sessionID, messageID string) error {
	return errors.New("not used by a round")
}

func (f *fakeRoundSteps) RecordUrgentSent(ctx context.Context, sessionID, messageID string) error {
	return errors.New("not used by a round")
}

func (f *fakeRoundSteps) Triage(ctx context.Context, limit int) (*model.TriageReport, error) {
	return model.NewTriageReport(), f.call(model.RoundStepTriageTasks, fmt.Sprintf("triage-tasks %d", limit))
}

// fakeTaskRecycler recycles the tasks of a round; the round calls nothing else of the task service.
type fakeTaskRecycler struct {
	service.TaskService
	steps *fakeRoundSteps
}

func (r *fakeTaskRecycler) RecycleDueTasks(ctx context.Context) (*model.RecycleReport, error) {
	return &model.RecycleReport{}, r.steps.call(model.RoundStepRecycleTasks, "recycle-tasks")
}

func (f *fakeRoundSteps) CloseSessionItems(ctx context.Context, sessionID string) (int, error) {
	return 0, errors.New("not used by a round")
}

func (f *fakeRoundSteps) HandleSessionItems(ctx context.Context, sessionID string) (int, error) {
	return 0, errors.New("not used by a round")
}

func (f *fakeRoundSteps) Reply(ctx context.Context, sessionID, messageID, text string) (*model.DecisionItem, *model.ReplyReceipt, error) {
	return nil, nil, errors.New("not used by a round")
}

func (f *fakeRoundSteps) Summarize(ctx context.Context, messageID string) (*model.DecisionSummaryResult, error) {
	return nil, errors.New("not used by a round")
}

func (f *fakeRoundSteps) SummarizeNeeded(ctx context.Context, limit int) ([]*model.DecisionSummaryResult, error) {
	return nil, f.call(model.RoundStepSummarizeDecisions, fmt.Sprintf("summarize-decisions %d", limit))
}

func (f *fakeRoundSteps) ClassifyUnassigned(ctx context.Context) (*model.AutoClassification, error) {
	return &model.AutoClassification{}, f.call(model.RoundStepAutoClassify, "auto-classify")
}

func (f *fakeRoundSteps) UpdateAllNotes(ctx context.Context) ([]*model.NotesUpdate, error) {
	return f.notesUpdates, f.call(model.RoundStepUpdateNotes, "update-notes")
}

func newRoundFixture() (*fakeRoundSteps, *service_impl.RoundServiceImpl) {
	f := &fakeRoundSteps{errMap: map[string]error{}}
	return f, &service_impl.RoundServiceImpl{
		MessageSyncService:     f,
		GradeService:           f,
		DecisionItemService:    f,
		DecisionSummaryService: f,
		DirectionService:       f,
		ClassifyService:        f,
	}
}

func newRoundOptions() *model.RoundOptions {
	return &model.RoundOptions{UserOpenID: "ou_user1", LLMLimit: 20, SummaryLimit: 5}
}

func stepErrors(report *model.RoundReport) map[string]error {
	errMap := map[string]error{}
	for _, result := range report.StepResults {
		if result.Err != nil {
			errMap[result.Step] = result.Err
		}
	}
	return errMap
}

// TestRoundServiceImplRunRound covers:
// - when every step succeeds, runs sync, grade, update decision items, send urgent decisions and summarize decisions in order with the options
// - when a step fails, records its error and runs the next steps
// - when update decision items fails, skips sending urgent decisions
// - when the context is done, stops before the next step
// - when kow hands tasks to bots, triages the tasks with the limit and recycles them after the urgent decisions and before the summaries
// - when the triage limit is 0, recycles the tasks without triaging them
// - when sync fails, skips triaging and recycling the tasks
// - when a message link command is configured, links the items' messages after updating the items and before the urgent decisions, and a failed link step skips nothing
func TestRoundServiceImplRunRound(t *testing.T) {
	ctx := context.Background()

	t.Run("when every step succeeds, runs sync, grade, update decision items, send urgent decisions and summarize decisions in order with the options", func(t *testing.T) {
		f, s := newRoundFixture()

		report := s.RunRound(ctx, newRoundOptions())

		assert.Equal(t, []string{
			"sync",
			"grade ou_user1 20",
			"update-decision-items",
			"send-urgent-decisions",
			"summarize-decisions 5",
		}, f.calls)
		assert.Empty(t, stepErrors(report))
		assert.Len(t, report.StepResults, 5)
		assert.Equal(t, 1, report.UrgentMessagesSent)
		assert.False(t, report.StartedAt.IsZero())
	})
	t.Run("when a step fails, records its error and runs the next steps", func(t *testing.T) {
		errGrade := errors.New("claude down")
		f, s := newRoundFixture()
		f.errMap[model.RoundStepGrade] = errGrade

		report := s.RunRound(ctx, newRoundOptions())

		assert.Len(t, f.calls, 5)
		assert.Equal(t, map[string]error{model.RoundStepGrade: errGrade}, stepErrors(report))
	})
	t.Run("when update decision items fails, skips sending urgent decisions", func(t *testing.T) {
		f, s := newRoundFixture()
		f.errMap[model.RoundStepUpdateDecisionItems] = errors.New("botmux down")

		report := s.RunRound(ctx, newRoundOptions())

		assert.Equal(t, []string{"sync", "grade ou_user1 20", "update-decision-items", "summarize-decisions 5"}, f.calls)
		errMap := stepErrors(report)
		assert.ErrorIs(t, errMap[model.RoundStepSendUrgentDecisions], model.ErrEarlierStepFailed)
	})
	t.Run("when kow hands tasks to bots, triages the tasks with the limit and recycles them after the urgent decisions and before the summaries", func(t *testing.T) {
		f, s := newRoundFixture()
		s.TriageService, s.TaskService = f, &fakeTaskRecycler{steps: f}
		options := newRoundOptions()
		options.TriageLimit = 3

		report := s.RunRound(ctx, options)

		assert.Equal(t, []string{
			"sync",
			"grade ou_user1 20",
			"update-decision-items",
			"send-urgent-decisions",
			"triage-tasks 3",
			"recycle-tasks",
			"summarize-decisions 5",
		}, f.calls)
		assert.NotNil(t, report.Triage)
		assert.NotNil(t, report.Recycle)
	})
	t.Run("when the triage limit is 0, recycles the tasks without triaging them", func(t *testing.T) {
		f, s := newRoundFixture()
		s.TriageService, s.TaskService = f, &fakeTaskRecycler{steps: f}

		s.RunRound(ctx, newRoundOptions())

		assert.NotContains(t, f.calls, "triage-tasks 0")
		assert.Contains(t, f.calls, "recycle-tasks")
	})
	t.Run("when sync fails, skips triaging and recycling the tasks", func(t *testing.T) {
		f, s := newRoundFixture()
		s.TriageService, s.TaskService = f, &fakeTaskRecycler{steps: f}
		f.errMap[model.RoundStepSync] = errors.New("botmux down")
		options := newRoundOptions()
		options.TriageLimit = 3

		report := s.RunRound(ctx, options)

		assert.NotContains(t, f.calls, "triage-tasks 3")
		assert.NotContains(t, f.calls, "recycle-tasks")
		errMap := stepErrors(report)
		assert.ErrorIs(t, errMap[model.RoundStepTriageTasks], model.ErrEarlierStepFailed)
		assert.ErrorIs(t, errMap[model.RoundStepRecycleTasks], model.ErrEarlierStepFailed)
	})
	t.Run("when a message link command is configured, links the items' messages after updating the items and before the urgent decisions, and a failed link step skips nothing", func(t *testing.T) {
		f, s := newRoundFixture()
		s.LinkDecisionMessages = true

		linked := s.RunRound(ctx, newRoundOptions())
		f.calls = nil
		f.errMap[model.RoundStepLinkDecisionMessages] = errors.New("message link command did not finish within 15s")
		failed := s.RunRound(ctx, newRoundOptions())

		assert.Equal(t, 2, linked.MessagesLinked)
		assert.Equal(t, []string{
			"sync",
			"grade ou_user1 20",
			"update-decision-items",
			"link-decision-messages",
			"send-urgent-decisions",
			"summarize-decisions 5",
		}, f.calls)
		assert.Equal(t, []string{model.RoundStepLinkDecisionMessages}, slices.Collect(maps.Keys(stepErrors(failed))))
	})
	t.Run("when the context is done, stops before the next step", func(t *testing.T) {
		cancelCtx, cancel := context.WithCancel(ctx)
		f, s := newRoundFixture()
		f.cancelAfter, f.cancel = model.RoundStepGrade, cancel

		report := s.RunRound(cancelCtx, newRoundOptions())

		assert.Equal(t, []string{"sync", "grade ou_user1 20"}, f.calls)
		assert.Len(t, report.StepResults, 2)
	})
}

// TestRoundServiceImplRunNotesRound covers:
// - when run, puts unassigned sessions in directions and then updates the notes of every direction for the user
// - when putting unassigned sessions in directions fails, records the error and still updates the notes
// - when some directions fail, records one error that names each failed direction and keeps the updates of all directions
// - when the directions cannot be listed, records the error
func TestRoundServiceImplRunNotesRound(t *testing.T) {
	ctx := context.Background()

	t.Run("when run, puts unassigned sessions in directions and then updates the notes of every direction for the user", func(t *testing.T) {
		f, s := newRoundFixture()
		f.notesUpdates = []*model.NotesUpdate{{DirectionName: "proj", Written: true}}

		report := s.RunNotesRound(ctx, newRoundOptions())

		assert.Equal(t, []string{"auto-classify", "update-notes"}, f.calls)
		assert.Empty(t, stepErrors(report))
		require.Len(t, report.StepResults, 2)
		assert.Equal(t, model.RoundStepAutoClassify, report.StepResults[0].Step)
		assert.Equal(t, model.RoundStepUpdateNotes, report.StepResults[1].Step)
		assert.NotNil(t, report.AutoClassification)
		assert.Equal(t, f.notesUpdates, report.NotesUpdates)
	})
	t.Run("when putting unassigned sessions in directions fails, records the error and still updates the notes", func(t *testing.T) {
		errAsk := errors.New("agy down")
		f, s := newRoundFixture()
		f.errMap[model.RoundStepAutoClassify] = errAsk

		report := s.RunNotesRound(ctx, newRoundOptions())

		assert.Equal(t, []string{"auto-classify", "update-notes"}, f.calls)
		assert.Equal(t, map[string]error{model.RoundStepAutoClassify: errAsk}, stepErrors(report))
	})
	t.Run("when some directions fail, records one error that names each failed direction and keeps the updates of all directions", func(t *testing.T) {
		errAsk, errRead := errors.New("claude down"), errors.New("no permission")
		f, s := newRoundFixture()
		f.notesUpdates = []*model.NotesUpdate{
			{DirectionName: "proj", Err: errAsk},
			{DirectionName: "ops", Written: true},
			{DirectionName: "infra", Err: errRead},
		}

		report := s.RunNotesRound(ctx, newRoundOptions())

		err := stepErrors(report)[model.RoundStepUpdateNotes]
		assert.ErrorIs(t, err, errAsk)
		assert.ErrorIs(t, err, errRead)
		assert.Equal(t, "direction \"proj\": claude down\ndirection \"infra\": no permission", err.Error())
		assert.Len(t, report.NotesUpdates, 3)
	})
	t.Run("when the directions cannot be listed, records the error", func(t *testing.T) {
		errList := errors.New("disk full")
		f, s := newRoundFixture()
		f.errMap[model.RoundStepUpdateNotes] = errList

		report := s.RunNotesRound(ctx, newRoundOptions())

		assert.Equal(t, map[string]error{model.RoundStepUpdateNotes: errList}, stepErrors(report))
	})
}
