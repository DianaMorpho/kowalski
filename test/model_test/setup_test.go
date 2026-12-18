package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestSetupReport covers:
// - when an item is added, keeps it in order with its step, name, status, detail and fix
// - when an item of one of the steps is blocked, Blocked returns true
// - when no item of the steps is blocked, Blocked returns false
// - when the item of the step and name is pending, Pending returns true
// - when the item is not pending or the step or name differs, Pending returns false
// - when the item of the step and name has the status, Has returns true, and false for another status
func TestSetupReport(t *testing.T) {
	newReport := func() *model.SetupReport {
		report := &model.SetupReport{}
		report.Add(model.SetupStepCLI, "botmux", model.SetupOK, "/bin/botmux", "")
		report.Add(model.SetupStepNotes, "notes vault", model.SetupBlocked, "can not write", "fix the folder")
		report.Add(model.SetupStepHooks, "claude", model.SetupPending, "will add 2 hooks", "")
		return report
	}

	t.Run("when an item is added, keeps it in order with its step, name, status, detail and fix", func(t *testing.T) {
		report := newReport()

		assert.Equal(t, &model.SetupItem{Step: model.SetupStepNotes, Name: "notes vault", Status: model.SetupBlocked, Detail: "can not write", Fix: "fix the folder"}, report.Items[1])
		assert.Len(t, report.Items, 3)
	})
	t.Run("when an item of one of the steps is blocked, Blocked returns true", func(t *testing.T) {
		assert.True(t, newReport().Blocked(model.SetupStepCLI, model.SetupStepNotes))
	})
	t.Run("when no item of the steps is blocked, Blocked returns false", func(t *testing.T) {
		assert.False(t, newReport().Blocked(model.SetupStepCLI, model.SetupStepHooks))
		assert.False(t, newReport().Blocked())
	})
	t.Run("when the item of the step and name is pending, Pending returns true", func(t *testing.T) {
		assert.True(t, newReport().Pending(model.SetupStepHooks, "claude"))
	})
	t.Run("when the item is not pending or the step or name differs, Pending returns false", func(t *testing.T) {
		report := newReport()

		assert.False(t, report.Pending(model.SetupStepCLI, "botmux"))
		assert.False(t, report.Pending(model.SetupStepHooks, "codex"))
		assert.False(t, report.Pending(model.SetupStepService, "claude"))
	})
	t.Run("when the item of the step and name has the status, Has returns true, and false for another status", func(t *testing.T) {
		report := newReport()

		assert.True(t, report.Has(model.SetupStepCLI, "botmux", model.SetupOK))
		assert.True(t, report.Has(model.SetupStepNotes, "notes vault", model.SetupBlocked))
		assert.False(t, report.Has(model.SetupStepCLI, "botmux", model.SetupPending))
		assert.False(t, report.Has(model.SetupStepCLI, "git", model.SetupOK))
	})
}
