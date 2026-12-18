package model

import (
	"fmt"
	"slices"
	"time"
)

const (
	RoundStepSync                = "sync"
	RoundStepGrade               = "grade"
	RoundStepUpdateDecisionItems = "update-decision-items"
	RoundStepSendUrgentDecisions = "send-urgent-decisions"
	// RoundStepLinkDecisionMessages finds the links of the pending items' messages through the message link command.
	RoundStepLinkDecisionMessages = "link-decision-messages"
	RoundStepSummarizeDecisions   = "summarize-decisions"
	RoundStepTriageTasks          = "triage-tasks"
	RoundStepRecycleTasks         = "recycle-tasks"
	RoundStepAutoClassify         = "auto-classify"
	RoundStepUpdateNotes          = "update-notes"
)

// RoundKind tells the round that keeps the decision queue fresh from the slower one that writes the notes.
type RoundKind string

const (
	RoundKindDecisions RoundKind = "decisions"
	RoundKindNotes     RoundKind = "notes"
)

var roundStepDependencyMap = map[string][]string{
	RoundStepSendUrgentDecisions: {RoundStepUpdateDecisionItems},
	// The tasks are taken up and recycled only on the messages of this round, so a session that wrote meanwhile is
	// neither answered from old messages nor closed.
	RoundStepTriageTasks:  {RoundStepSync},
	RoundStepRecycleTasks: {RoundStepSync},
}

type RoundOptions struct {
	UserOpenID   string
	LLMLimit     int
	SummaryLimit int
	// TriageLimit is the most messages of the tasks' bots the LLM takes up in one round; 0 leaves the tasks alone.
	TriageLimit int
}

type RoundStepResult struct {
	Step string
	Err  error
}

type RoundReport struct {
	Kind               RoundKind
	StartedAt          time.Time
	Duration           time.Duration
	StepResults        []*RoundStepResult
	Sync               *SyncReport
	Grade              *GradeReport
	DecisionItems      *DecisionItemReport
	UrgentMessagesSent int
	// MessagesLinked counts the items whose message link the message link command found.
	MessagesLinked     int
	Summaries          []*DecisionSummaryResult
	AutoClassification *AutoClassification
	NotesUpdates       []*NotesUpdate
	Triage             *TriageReport
	Recycle            *RecycleReport
}

func (r *RoundReport) RecordStep(step string, err error) {
	r.StepResults = append(r.StepResults, &RoundStepResult{Step: step, Err: err})
}

func NewRoundReport(kind RoundKind) *RoundReport {
	return &RoundReport{Kind: kind, StartedAt: time.Now()}
}

func (r *RoundReport) FailedSteps() []*RoundStepResult {
	return slices.DeleteFunc(slices.Clone(r.StepResults), func(result *RoundStepResult) bool { return result.Err == nil })
}

func (r *RoundReport) CheckDependencies(step string) error {
	for _, dependency := range roundStepDependencyMap[step] {
		failed := slices.ContainsFunc(r.StepResults, func(result *RoundStepResult) bool { return result.Step == dependency && result.Err != nil })
		if failed {
			return fmt.Errorf("%w: %s", ErrEarlierStepFailed, dependency)
		}
	}
	return nil
}
