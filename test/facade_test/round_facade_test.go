package facade

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeRoundService struct {
	report  *model.RoundReport
	options *model.RoundOptions
	calls   int
}

func (s *fakeRoundService) RunRound(ctx context.Context, options *model.RoundOptions) *model.RoundReport {
	s.options = options
	s.calls++
	return s.report
}

func (s *fakeRoundService) RunNotesRound(ctx context.Context, options *model.RoundOptions) *model.RoundReport {
	return s.RunRound(ctx, options)
}

func newRoundReport() *model.RoundReport {
	return &model.RoundReport{StartedAt: time.Date(2026, 11, 22, 9, 30, 5, 0, time.Local), Duration: 12340 * time.Millisecond}
}

func newRoundOptions() model.RoundOptions {
	return model.RoundOptions{UserOpenID: "ou_user1", LLMLimit: 20, SummaryLimit: 5}
}

// TestRoundFacadeRunRound covers:
// - when every step succeeds, returns one summary line with the start time, the counts of each step and the duration
// - when a step fails or is skipped, shows it as failed or skipped and returns one error line for it
// - when the user open id has spaces, passes it trimmed with the other options
// - when a limit is negative, returns an error and does not call the service
// - when the user open id is blank, runs the round without it
// - when the round triaged and recycled tasks, the summary counts what Kowalski took up, escalated, recycled and resumed
func TestRoundFacadeRunRound(t *testing.T) {
	ctx := context.Background()

	t.Run("when every step succeeds, returns one summary line with the start time, the counts of each step and the duration", func(t *testing.T) {
		report := newRoundReport()
		report.Sync = &model.SyncReport{Sessions: []*model.SessionSync{{NewHuman: 1, NewSession: 2}, {NewBot: 3, NewSession: 4}}}
		report.Grade = &model.GradeReport{NeedsCounts: map[string]int{"decide": 2, "info": 3}}
		report.DecisionItems = &model.DecisionItemReport{Created: 1, StatusCounts: map[string]int{"pending": 7, "handled": 2}}
		report.UrgentMessagesSent = 1
		report.MessagesLinked = 4
		report.Summaries = []*model.DecisionSummaryResult{{}}
		report.NotesUpdates = []*model.NotesUpdate{{Written: true}, {}}
		for _, step := range []string{
			model.RoundStepSync, model.RoundStepGrade, model.RoundStepUpdateDecisionItems, model.RoundStepLinkDecisionMessages, model.RoundStepSendUrgentDecisions,
			model.RoundStepSummarizeDecisions, model.RoundStepUpdateNotes,
		} {
			report.RecordStep(step, nil)
		}
		f := &facade.RoundFacade{RoundService: &fakeRoundService{report: report}}

		view, err := f.RunRound(ctx, newRoundOptions())

		require.NoError(t, err)
		assert.Equal(t, "09:30:05 newMessages=10 graded=5 newItems=1 pendingItems=7 linked=4 urgentSent=1 summarized=1 notesWritten=1 took=12.3s", view.Summary)
		assert.Empty(t, view.StepErrors)
	})
	t.Run("when the round triaged and recycled tasks, the summary counts what Kowalski took up, escalated, recycled and resumed", func(t *testing.T) {
		report := newRoundReport()
		report.Triage = model.NewTriageReport()
		report.Triage.DecisionCounts[model.TriageAutoAnswer] = 2
		report.Triage.DecisionCounts[model.TriageEscalate] = 1
		report.Recycle = &model.RecycleReport{Closed: []*model.TaskClosure{{}}, Resumed: []*model.ManagedThread{{}, {}}}
		report.RecordStep(model.RoundStepTriageTasks, nil)
		report.RecordStep(model.RoundStepRecycleTasks, nil)
		f := &facade.RoundFacade{RoundService: &fakeRoundService{report: report}}

		view, err := f.RunRound(ctx, newRoundOptions())

		require.NoError(t, err)
		assert.Equal(t, "09:30:05 triaged=3 escalated=1 recycled=1 resumed=2 took=12.3s", view.Summary)
	})
	t.Run("when a step fails or is skipped, shows it as failed or skipped and returns one error line for it", func(t *testing.T) {
		report := newRoundReport()
		report.Sync = model.NewSyncReport(nil)
		report.RecordStep(model.RoundStepSync, nil)
		report.RecordStep(model.RoundStepUpdateDecisionItems, errors.New("botmux down"))
		report.RecordStep(model.RoundStepSendUrgentDecisions, fmt.Errorf("%w: %s", model.ErrEarlierStepFailed, model.RoundStepUpdateDecisionItems))
		f := &facade.RoundFacade{RoundService: &fakeRoundService{report: report}}

		view, err := f.RunRound(ctx, newRoundOptions())

		require.NoError(t, err)
		assert.Equal(t, "09:30:05 newMessages=0 update-decision-items=failed send-urgent-decisions=skipped took=12.3s", view.Summary)
		assert.Equal(t, []string{
			"update-decision-items: botmux down",
			"send-urgent-decisions: skipped because an earlier step failed: update-decision-items",
		}, view.StepErrors)
	})
	t.Run("when the user open id has spaces, passes it trimmed with the other options", func(t *testing.T) {
		service := &fakeRoundService{report: newRoundReport()}
		f := &facade.RoundFacade{RoundService: service}
		options := newRoundOptions()
		options.UserOpenID = " ou_user1 "

		_, err := f.RunRound(ctx, options)

		require.NoError(t, err)
		assert.Equal(t, &model.RoundOptions{UserOpenID: "ou_user1", LLMLimit: 20, SummaryLimit: 5}, service.options)
	})
	t.Run("when a limit is negative, returns an error and does not call the service", func(t *testing.T) {
		service := &fakeRoundService{report: newRoundReport()}
		f := &facade.RoundFacade{RoundService: service}
		negativeLLMLimit, negativeSummaryLimit := newRoundOptions(), newRoundOptions()
		negativeLLMLimit.LLMLimit, negativeSummaryLimit.SummaryLimit = -1, -1

		for _, options := range []model.RoundOptions{negativeLLMLimit, negativeSummaryLimit} {
			_, err := f.RunRound(ctx, options)

			assert.Error(t, err)
		}
		assert.Zero(t, service.calls)
	})
	t.Run("when the user open id is blank, runs the round without it", func(t *testing.T) {
		service := &fakeRoundService{report: newRoundReport()}
		f := &facade.RoundFacade{RoundService: service}

		_, err := f.RunRound(ctx, model.RoundOptions{UserOpenID: " ", LLMLimit: 1})

		require.NoError(t, err)
		assert.Equal(t, &model.RoundOptions{LLMLimit: 1}, service.options)
	})
}

// TestRoundFacadeRunNotesRound covers:
// - when sessions were put in directions and notes were written, returns one summary line with the start time, the counts and the duration
// - when some directions failed, shows the step as failed and returns its error
func TestRoundFacadeRunNotesRound(t *testing.T) {
	ctx := context.Background()

	t.Run("when sessions were put in directions and notes were written, returns one summary line with the start time, the counts and the duration", func(t *testing.T) {
		report := newRoundReport()
		report.AutoClassification = &model.AutoClassification{Matches: []*model.DirectionMatch{{Assigned: true}, {}}}
		report.NotesUpdates = []*model.NotesUpdate{{Written: true}, {}}
		report.RecordStep(model.RoundStepAutoClassify, nil)
		report.RecordStep(model.RoundStepUpdateNotes, nil)
		f := &facade.RoundFacade{RoundService: &fakeRoundService{report: report}}

		view, err := f.RunNotesRound(ctx, newRoundOptions())

		require.NoError(t, err)
		assert.Equal(t, "09:30:05 autoAssigned=1 notesWritten=1 took=12.3s", view.Summary)
		assert.Empty(t, view.StepErrors)
	})
	t.Run("when some directions failed, shows the step as failed and returns its error", func(t *testing.T) {
		report := newRoundReport()
		report.RecordStep(model.RoundStepUpdateNotes, errors.New(`direction "proj": claude down`))
		f := &facade.RoundFacade{RoundService: &fakeRoundService{report: report}}

		view, err := f.RunNotesRound(ctx, newRoundOptions())

		require.NoError(t, err)
		assert.Equal(t, "09:30:05 update-notes=failed took=12.3s", view.Summary)
		assert.Equal(t, []string{`update-notes: direction "proj": claude down`}, view.StepErrors)
	})
}
