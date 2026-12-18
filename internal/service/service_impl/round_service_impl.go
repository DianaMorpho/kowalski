package service_impl

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type RoundServiceImpl struct {
	MessageSyncService     service.MessageSyncService
	GradeService           service.GradeService
	DecisionItemService    service.DecisionItemService
	DecisionSummaryService service.DecisionSummaryService
	DirectionService       service.DirectionService
	ClassifyService        service.ClassifyService
	// TriageService and TaskService take up the tasks Kowalski handed to bots; nil leaves the tasks alone.
	TriageService service.TriageService
	TaskService   service.TaskService
	// LinkDecisionMessages asks the message link command for the links of the items' messages each round; false when
	// no command is configured.
	LinkDecisionMessages bool
	RoundRepo            repo.RoundRepo
	Events               EventPublisher
}

type roundStep struct {
	name string
	run  func(ctx context.Context) error
}

func (impl *RoundServiceImpl) RunRound(ctx context.Context, options *model.RoundOptions) *model.RoundReport {
	report := model.NewRoundReport(model.RoundKindDecisions)
	runSteps(ctx, report, impl.listSteps(options, report))
	if report.UrgentMessagesSent > 0 {
		publish(impl.Events, model.NewUrgentRaisedEvent(report.UrgentMessagesSent))
	}
	publish(impl.Events, model.NewEvent(model.EventQueueUpdated))
	impl.finish(report)
	return report
}

func (impl *RoundServiceImpl) RunNotesRound(ctx context.Context, options *model.RoundOptions) *model.RoundReport {
	report := model.NewRoundReport(model.RoundKindNotes)
	defer impl.finish(report)
	runSteps(ctx, report, []roundStep{
		{model.RoundStepAutoClassify, func(ctx context.Context) (err error) {
			report.AutoClassification, err = impl.ClassifyService.ClassifyUnassigned(ctx)
			if report.AutoClassification != nil && report.AutoClassification.AssignedCount() > 0 {
				publish(impl.Events, model.NewDirectionEvent(model.EventDirectionUpdated, ""))
			}
			return err
		}},
		{model.RoundStepUpdateNotes, func(ctx context.Context) (err error) {
			report.NotesUpdates, err = impl.DirectionService.UpdateAllNotes(ctx)
			if err != nil {
				return err
			}
			failed := xslices.Filter(report.NotesUpdates, func(update *model.NotesUpdate) bool { return update.Err != nil })
			return errors.Join(xslices.Map(failed, func(update *model.NotesUpdate) error {
				return fmt.Errorf("direction %q: %w", update.DirectionName, update.Err)
			})...)
		}},
	})
	return report
}

// finish keeps the report for the dashboard and tells it the round finished.
func (impl *RoundServiceImpl) finish(report *model.RoundReport) {
	if impl.RoundRepo != nil {
		impl.RoundRepo.Save(report)
	}
	publish(impl.Events, model.NewRoundFinishedEvent(report))
}

func runSteps(ctx context.Context, report *model.RoundReport, steps []roundStep) {
	for _, step := range steps {
		if ctx.Err() != nil {
			break
		}
		err := report.CheckDependencies(step.name)
		if err == nil {
			err = step.run(ctx)
		}
		report.RecordStep(step.name, err)
	}
	report.Duration = time.Since(report.StartedAt)
}

func (impl *RoundServiceImpl) listSteps(options *model.RoundOptions, report *model.RoundReport) []roundStep {
	steps := []roundStep{
		{model.RoundStepSync, func(ctx context.Context) (err error) {
			report.Sync, err = impl.MessageSyncService.Sync(ctx, nil)
			return err
		}},
		{model.RoundStepGrade, func(ctx context.Context) (err error) {
			report.Grade, err = impl.GradeService.Grade(ctx, options.UserOpenID, options.LLMLimit)
			return err
		}},
		{model.RoundStepUpdateDecisionItems, func(ctx context.Context) (err error) {
			report.DecisionItems, err = impl.DecisionItemService.Update(ctx)
			return err
		}},
	}
	// The links come before the urgent notices, so a notice opens the message itself.
	if impl.LinkDecisionMessages {
		steps = append(steps, roundStep{model.RoundStepLinkDecisionMessages, func(ctx context.Context) (err error) {
			report.MessagesLinked, err = impl.DecisionItemService.LinkMessages(ctx)
			return err
		}})
	}
	// Urgent notices go out before the tasks are taken up, which may take several LLM calls.
	steps = append(steps, roundStep{model.RoundStepSendUrgentDecisions, func(ctx context.Context) (err error) {
		report.UrgentMessagesSent, err = impl.DecisionItemService.SendUrgentMessages(ctx)
		return err
	}})
	if impl.TriageService != nil && options.TriageLimit > 0 {
		steps = append(steps, roundStep{model.RoundStepTriageTasks, func(ctx context.Context) (err error) {
			report.Triage, err = impl.TriageService.Triage(ctx, options.TriageLimit)
			return err
		}})
	}
	if impl.TaskService != nil {
		steps = append(steps, roundStep{model.RoundStepRecycleTasks, func(ctx context.Context) (err error) {
			report.Recycle, err = impl.TaskService.RecycleDueTasks(ctx)
			return err
		}})
	}
	return append(steps, []roundStep{
		{model.RoundStepSummarizeDecisions, func(ctx context.Context) (err error) {
			report.Summaries, err = impl.DecisionSummaryService.SummarizeNeeded(ctx, options.SummaryLimit)
			return err
		}},
	}...)
}
