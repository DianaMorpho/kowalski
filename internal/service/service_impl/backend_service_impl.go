package service_impl

import (
	"context"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type BackendSwitcher interface {
	Status(ctx context.Context) (*model.BackendStatus, error)
	Switch(ctx context.Context, profile string) (*model.BackendSwitchResult, error)
}

type BackendServiceImpl struct {
	Switcher BackendSwitcher
}

func (s *BackendServiceImpl) Status(ctx context.Context) (*model.BackendStatus, error) {
	if s.Switcher == nil {
		return nil, model.ErrBackendSwitchNotConfigured
	}
	return s.Switcher.Status(ctx)
}

func (s *BackendServiceImpl) Switch(ctx context.Context, profile string) (*model.BackendSwitchResult, error) {
	if s.Switcher == nil {
		return nil, model.ErrBackendSwitchNotConfigured
	}
	profile = strings.TrimSpace(profile)
	if profile == "" {
		return nil, model.ErrBadBackendProfile
	}
	return s.Switcher.Switch(ctx, profile)
}
