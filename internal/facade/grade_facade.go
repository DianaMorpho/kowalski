package facade

import (
	"context"
	"errors"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

var errNegativeLimit = errors.New("limit must not be negative")

type GradeReportView struct {
	Needs     map[string]int `json:"needs"`
	Rules     map[string]int `json:"rules"`
	Unmatched int            `json:"unmatched"`
	Remaining int            `json:"remaining"`
}

type GradeFacade struct {
	GradeService service.GradeService
}

func (f *GradeFacade) Grade(ctx context.Context, userOpenID string, llmLimit int) (*GradeReportView, error) {
	userOpenID = strings.TrimSpace(userOpenID)
	if llmLimit < 0 {
		return nil, errNegativeLimit
	}
	report, err := f.GradeService.Grade(ctx, userOpenID, llmLimit)
	if err != nil {
		return nil, err
	}
	return toGradeReportView(report), nil
}

func toGradeReportView(report *model.GradeReport) *GradeReportView {
	return &GradeReportView{
		Needs:     report.NeedsCounts,
		Rules:     report.RuleCounts,
		Unmatched: report.Unmatched,
		Remaining: report.Remaining,
	}
}
