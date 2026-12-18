package facade

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeGradeService struct {
	userOpenID string
	llmLimit   int
	report     *model.GradeReport
	err        error
	called     bool
}

func (s *fakeGradeService) Grade(ctx context.Context, userOpenID string, llmLimit int) (*model.GradeReport, error) {
	s.called = true
	s.userOpenID, s.llmLimit = userOpenID, llmLimit
	return s.report, s.err
}

// TestGradeFacadeGrade covers:
// - when the user open id has spaces, passes it trimmed with the llm limit to the service
// - when the user open id is blank, grades without it
// - when the llm limit is negative, returns an error and does not call the service
// - when the service returns a report, returns it as a view with needs, rule, unmatched and remaining counts under camelCase keys
// - when the service fails, returns its error
func TestGradeFacadeGrade(t *testing.T) {
	ctx := context.Background()
	newService := func() *fakeGradeService {
		report := model.NewGradeReport()
		report.Add(&model.Grade{Needs: "review", Rule: "final-answer"})
		report.AddUnmatched()
		report.Remaining = 3
		return &fakeGradeService{report: report}
	}

	t.Run("when the user open id has spaces, passes it trimmed with the llm limit to the service", func(t *testing.T) {
		service := newService()
		f := &facade.GradeFacade{GradeService: service}

		_, err := f.Grade(ctx, " ou_user1 ", 30)

		require.NoError(t, err)
		assert.Equal(t, "ou_user1", service.userOpenID)
		assert.Equal(t, 30, service.llmLimit)
	})
	t.Run("when the user open id is blank, grades without it", func(t *testing.T) {
		service := newService()
		f := &facade.GradeFacade{GradeService: service}

		_, err := f.Grade(ctx, "  ", 30)

		require.NoError(t, err)
		assert.True(t, service.called)
		assert.Empty(t, service.userOpenID)
	})
	t.Run("when the llm limit is negative, returns an error and does not call the service", func(t *testing.T) {
		service := newService()
		f := &facade.GradeFacade{GradeService: service}

		_, err := f.Grade(ctx, "ou_user1", -1)

		assert.Error(t, err)
		assert.False(t, service.called)
	})
	t.Run("when the service returns a report, returns it as a view with needs, rule, unmatched and remaining counts under camelCase keys", func(t *testing.T) {
		f := &facade.GradeFacade{GradeService: newService()}

		view, err := f.Grade(ctx, "ou_user1", 0)

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"needs":{"review":1},"rules":{"final-answer":1},"unmatched":1,"remaining":3}`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		errService := errors.New("boom")
		f := &facade.GradeFacade{GradeService: &fakeGradeService{err: errService}}

		_, err := f.Grade(ctx, "ou_user1", 0)

		assert.ErrorIs(t, err, errService)
	})
}
