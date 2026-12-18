package model

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestRoundReportCheckDependencies covers:
// - when the steps a step depends on succeeded, returns nil
// - when update-decision-items failed, returns ErrEarlierStepFailed for send-urgent-decisions
// - when a step that nothing depends on failed, returns nil for the steps after it
func TestRoundReportCheckDependencies(t *testing.T) {
	t.Run("when the steps a step depends on succeeded, returns nil", func(t *testing.T) {
		report := &model.RoundReport{}
		report.RecordStep(model.RoundStepUpdateDecisionItems, nil)

		assert.NoError(t, report.CheckDependencies(model.RoundStepSendUrgentDecisions))
	})
	t.Run("when update-decision-items failed, returns ErrEarlierStepFailed for send-urgent-decisions", func(t *testing.T) {
		report := &model.RoundReport{}
		report.RecordStep(model.RoundStepUpdateDecisionItems, errors.New("botmux down"))

		urgentErr := report.CheckDependencies(model.RoundStepSendUrgentDecisions)

		assert.ErrorIs(t, urgentErr, model.ErrEarlierStepFailed)
		assert.ErrorContains(t, urgentErr, model.RoundStepUpdateDecisionItems)
	})
	t.Run("when a step that nothing depends on failed, returns nil for the steps after it", func(t *testing.T) {
		report := &model.RoundReport{}
		report.RecordStep(model.RoundStepGrade, errors.New("claude down"))
		report.RecordStep(model.RoundStepUpdateDecisionItems, nil)

		assert.NoError(t, report.CheckDependencies(model.RoundStepSendUrgentDecisions))
		assert.NoError(t, report.CheckDependencies(model.RoundStepSummarizeDecisions))
	})
}
