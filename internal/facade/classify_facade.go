package facade

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type ClassifiedDirectionView struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	SessionIDs  []string `json:"sessionIds"`
}

type ClassificationView struct {
	Directions           []*ClassifiedDirectionView `json:"directions"`
	Unassigned           []string                   `json:"unassigned"`
	UnreachableBotAppIDs []string                   `json:"unreachableBotAppIds"`
}

type DirectionMatchView struct {
	SessionID    string `json:"sessionId"`
	SessionTitle string `json:"sessionTitle"`
	Direction    string `json:"direction"`
	Confidence   string `json:"confidence"`
	Reason       string `json:"reason"`
	Assigned     bool   `json:"assigned"`
}

type AutoClassificationView struct {
	Matches              []*DirectionMatchView `json:"matches"`
	UnreachableBotAppIDs []string              `json:"unreachableBotAppIds"`
}

type ClassifyFacade struct {
	ClassifyService service.ClassifyService
}

func (f *ClassifyFacade) Classify(ctx context.Context, excludedBotAppIDs []string) (*ClassificationView, error) {
	classification, err := f.ClassifyService.Classify(ctx, trimAndDedupe(excludedBotAppIDs))
	if err != nil {
		return nil, err
	}
	return toClassificationView(classification), nil
}

func (f *ClassifyFacade) SaveClassification(ctx context.Context, proposal []byte) ([]*AssignmentView, error) {
	var view ClassificationView
	if err := json.Unmarshal(proposal, &view); err != nil {
		return nil, fmt.Errorf("parse classification: %w", err)
	}
	assignments, err := f.ClassifyService.SaveClassification(ctx, toClassification(&view))
	if err != nil {
		return nil, err
	}
	return xslices.Map(assignments, toAssignmentView), nil
}

// AutoClassify puts the unassigned sessions that clearly fit a direction in it; with dryRun it only shows where they would go.
func (f *ClassifyFacade) AutoClassify(ctx context.Context, dryRun bool) (*AutoClassificationView, error) {
	classify := f.ClassifyService.ClassifyUnassigned
	if dryRun {
		classify = f.ClassifyService.ProposeForUnassigned
	}
	classification, err := classify(ctx)
	if err != nil {
		return nil, err
	}
	return &AutoClassificationView{
		Matches: xslices.Map(classification.Matches, func(m *model.DirectionMatch) *DirectionMatchView {
			return &DirectionMatchView{
				SessionID:    m.Session.ID,
				SessionTitle: m.Session.Title,
				Direction:    m.DirectionName,
				Confidence:   m.Confidence,
				Reason:       m.Reason,
				Assigned:     m.Assigned,
			}
		}),
		UnreachableBotAppIDs: append([]string{}, classification.UnreachableBotAppIDs...),
	}, nil
}

func toClassificationView(classification *model.Classification) *ClassificationView {
	return &ClassificationView{
		Directions: xslices.Map(classification.Directions, func(d *model.ClassifiedDirection) *ClassifiedDirectionView {
			return &ClassifiedDirectionView{Name: d.Name, Description: d.Description, SessionIDs: d.SessionIDs}
		}),
		Unassigned:           classification.Unassigned,
		UnreachableBotAppIDs: append([]string{}, classification.UnreachableBotAppIDs...),
	}
}

func toClassification(view *ClassificationView) *model.Classification {
	return &model.Classification{
		Directions: xslices.Map(view.Directions, func(d *ClassifiedDirectionView) *model.ClassifiedDirection {
			return &model.ClassifiedDirection{
				Name:        strings.TrimSpace(d.Name),
				Description: d.Description,
				SessionIDs:  trimAndDedupe(d.SessionIDs),
			}
		}),
		Unassigned: trimAndDedupe(view.Unassigned),
	}
}
