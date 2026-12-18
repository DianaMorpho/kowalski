package repo_impl

import (
	"context"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type CountRepoImpl struct {
	DB       *gorm.DB
	CountDao *dal.CountDao
}

func (impl *CountRepoImpl) CountHome(ctx context.Context) (*model.HomeCounts, error) {
	data, err := impl.CountDao.CountHome(ctx, impl.DB)
	if err != nil {
		return nil, err
	}
	return HomeCounts(data), nil
}
