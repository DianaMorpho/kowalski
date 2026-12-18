package facade

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type RoundView struct {
	Summary    string
	StepErrors []string
}

type RoundFacade struct {
	RoundService service.RoundService
}

func (f *RoundFacade) RunRound(ctx context.Context, options model.RoundOptions) (*RoundView, error) {
	if err := cleanRoundOptions(&options); err != nil {
		return nil, err
	}
	return toRoundView(f.RoundService.RunRound(ctx, &options)), nil
}

func (f *RoundFacade) RunNotesRound(ctx context.Context, options model.RoundOptions) (*RoundView, error) {
	if err := cleanRoundOptions(&options); err != nil {
		return nil, err
	}
	return toRoundView(f.RoundService.RunNotesRound(ctx, &options)), nil
}

func cleanRoundOptions(options *model.RoundOptions) error {
	options.UserOpenID = strings.TrimSpace(options.UserOpenID)
	if options.LLMLimit < 0 || options.SummaryLimit < 0 || options.TriageLimit < 0 {
		return errNegativeLimit
	}
	return nil
}

func toRoundView(report *model.RoundReport) *RoundView {
	fields := []string{report.StartedAt.Format(time.TimeOnly)}
	var stepErrors []string
	for _, result := range report.StepResults {
		switch {
		case errors.Is(result.Err, model.ErrEarlierStepFailed):
			fields = append(fields, result.Step+"=skipped")
		case result.Err != nil:
			fields = append(fields, result.Step+"=failed")
		default:
			fields = append(fields, formatStepCounts(report, result.Step))
		}
		if result.Err != nil {
			stepErrors = append(stepErrors, result.Step+": "+result.Err.Error())
		}
	}
	fields = append(fields, "took="+report.Duration.Round(100*time.Millisecond).String())
	return &RoundView{Summary: strings.Join(fields, " "), StepErrors: stepErrors}
}

func formatStepCounts(report *model.RoundReport, step string) string {
	switch step {
	case model.RoundStepSync:
		return fmt.Sprintf("newMessages=%d", xslices.SumBy(report.Sync.Sessions, (*model.SessionSync).Total))
	case model.RoundStepGrade:
		return fmt.Sprintf("graded=%d", xslices.SumBy(slices.Collect(maps.Values(report.Grade.NeedsCounts)), func(n int) int { return n }))
	case model.RoundStepUpdateDecisionItems:
		return fmt.Sprintf("newItems=%d pendingItems=%d", report.DecisionItems.Created, report.DecisionItems.StatusCounts[model.DecisionItemPending])
	case model.RoundStepLinkDecisionMessages:
		return fmt.Sprintf("linked=%d", report.MessagesLinked)
	case model.RoundStepSendUrgentDecisions:
		return fmt.Sprintf("urgentSent=%d", report.UrgentMessagesSent)
	case model.RoundStepSummarizeDecisions:
		return fmt.Sprintf("summarized=%d", len(report.Summaries))
	case model.RoundStepAutoClassify:
		return fmt.Sprintf("autoAssigned=%d", report.AutoClassification.AssignedCount())
	case model.RoundStepTriageTasks:
		return fmt.Sprintf("triaged=%d escalated=%d", report.Triage.Triaged(), report.Triage.DecisionCounts[model.TriageEscalate])
	case model.RoundStepRecycleTasks:
		return fmt.Sprintf("recycled=%d resumed=%d", len(report.Recycle.Closed), len(report.Recycle.Resumed))
	case model.RoundStepUpdateNotes:
		return fmt.Sprintf("notesWritten=%d", xslices.CountBy(report.NotesUpdates, func(update *model.NotesUpdate) bool { return update.Written }))
	default:
		return step + "=ok"
	}
}
