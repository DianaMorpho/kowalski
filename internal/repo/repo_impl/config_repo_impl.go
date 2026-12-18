package repo_impl

import (
	"context"
	"fmt"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type ConfigRepoImpl struct {
	ConfigDao *dal.ConfigDao
}

func (impl *ConfigRepoImpl) Get(ctx context.Context) (*model.Config, error) {
	data, err := impl.ConfigDao.Read()
	if err != nil || data == nil {
		return nil, err
	}
	config, err := Config(data)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", impl.ConfigDao.Path, err)
	}
	return config, nil
}

func (impl *ConfigRepoImpl) Save(ctx context.Context, config *model.Config) error {
	return impl.ConfigDao.Write(ConfigDO(config))
}
