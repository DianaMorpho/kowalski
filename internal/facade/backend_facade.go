package facade

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type BackendProfileView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type BackendStatusView struct {
	Active   string                `json:"active"`
	Daemon   string                `json:"daemon,omitempty"`
	Deputy   string                `json:"deputy,omitempty"`
	Note     string                `json:"note,omitempty"`
	Profiles []*BackendProfileView `json:"profiles"`
}

type BackendSwitchInput struct {
	Profile string `json:"profile"`
}

type BackendSwitchResultView struct {
	OK         bool   `json:"ok"`
	Active     string `json:"active"`
	Restarting bool   `json:"restarting"`
	Message    string `json:"message,omitempty"`
}

type BackendFacade struct {
	BackendService service.BackendService
}

func (f *BackendFacade) Status(ctx context.Context) (*BackendStatusView, error) {
	if f == nil || f.BackendService == nil {
		return nil, model.ErrBackendSwitchNotConfigured
	}
	status, err := f.BackendService.Status(ctx)
	if err != nil {
		return nil, err
	}
	profiles := xslices.Map(status.Profiles, func(p *model.BackendProfile) *BackendProfileView {
		return &BackendProfileView{
			ID:          p.ID,
			Label:       p.Label,
			Description: p.Description,
		}
	})
	if profiles == nil {
		profiles = []*BackendProfileView{}
	}
	return &BackendStatusView{
		Active:   status.Active,
		Daemon:   status.Daemon,
		Deputy:   status.Deputy,
		Note:     status.Note,
		Profiles: profiles,
	}, nil
}

func (f *BackendFacade) Switch(ctx context.Context, input *BackendSwitchInput) (*BackendSwitchResultView, error) {
	if f == nil || f.BackendService == nil {
		return nil, model.ErrBackendSwitchNotConfigured
	}
	profile := ""
	if input != nil {
		profile = input.Profile
	}
	result, err := f.BackendService.Switch(ctx, profile)
	if err != nil {
		return nil, err
	}
	return &BackendSwitchResultView{
		OK:         result.OK,
		Active:     result.Active,
		Restarting: result.Restarting,
		Message:    result.Message,
	}, nil
}
