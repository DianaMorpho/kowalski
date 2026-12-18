package facade

import (
	"context"
	"errors"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

var errResetNotConfirmed = errors.New("kow setup reset stops the kow run service and removes Kowalski's hooks; run it again with --yes")

type SetupInput struct {
	Config    ConfigInput
	NoService bool
}

type SetupItemView struct {
	Step   string `json:"step"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

type SetupReportView struct {
	Home          string           `json:"home"`
	Items         []*SetupItemView `json:"items"`
	Changes       []string         `json:"changes,omitempty"`
	StoppedBefore string           `json:"stoppedBefore,omitempty"`
	// Ready is true when no item is pending or blocked.
	Ready bool `json:"ready"`
}

type SetupFacade struct {
	Home          string
	ConfigService service.ConfigService
	SetupService  service.SetupService
}

func (f *SetupFacade) Plan(ctx context.Context, input *SetupInput) (*SetupReportView, error) {
	request, err := f.request(ctx, input)
	if err != nil {
		return nil, err
	}
	return f.view(f.SetupService.Plan(ctx, request)), nil
}

func (f *SetupFacade) Install(ctx context.Context, input *SetupInput) (*SetupReportView, error) {
	request, err := f.request(ctx, input)
	if err != nil {
		return nil, err
	}
	report, err := f.SetupService.Install(ctx, request)
	if err != nil {
		return nil, err
	}
	return f.view(report), nil
}

func (f *SetupFacade) Inspect(ctx context.Context, input *SetupInput) (*SetupReportView, error) {
	request, err := f.request(ctx, input)
	if err != nil {
		return nil, err
	}
	return f.view(f.SetupService.Inspect(ctx, request)), nil
}

func (f *SetupFacade) Reset(ctx context.Context, purge, confirmed bool) (*SetupReportView, error) {
	if !confirmed {
		return nil, errResetNotConfirmed
	}
	report, err := f.SetupService.Reset(ctx, purge)
	if report == nil {
		return nil, err
	}
	return f.view(report), err
}

func (f *SetupFacade) request(ctx context.Context, input *SetupInput) (*model.SetupRequest, error) {
	config, err := f.ConfigService.Resolve(ctx, input.Config.config())
	if err != nil {
		return nil, err
	}
	return &model.SetupRequest{Config: config, Service: !input.NoService}, nil
}

func (f *SetupFacade) view(report *model.SetupReport) *SetupReportView {
	return &SetupReportView{
		Home: f.Home,
		Items: xslices.Map(report.Items, func(item *model.SetupItem) *SetupItemView {
			return &SetupItemView{Step: string(item.Step), Name: item.Name, Status: string(item.Status), Detail: item.Detail, Fix: item.Fix}
		}),
		Changes:       report.Changes,
		StoppedBefore: string(report.StoppedBefore),
		Ready: xslices.All(report.Items, func(item *model.SetupItem) bool {
			return item.Status == model.SetupOK || item.Status == model.SetupSkipped
		}),
	}
}
