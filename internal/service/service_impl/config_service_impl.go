package service_impl

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type ConfigServiceImpl struct {
	ConfigRepo repo.ConfigRepo
	EnvReader  EnvConfigReader
}

func (impl *ConfigServiceImpl) Resolve(ctx context.Context, flags *model.Config) (*model.Config, error) {
	env, err := impl.EnvReader.Read()
	if err != nil {
		return nil, err
	}
	stored, err := impl.ConfigRepo.Get(ctx)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		stored = &model.Config{}
	}
	config := flags.Over(env).Over(stored).Over(model.DefaultConfig())
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return config, nil
}
