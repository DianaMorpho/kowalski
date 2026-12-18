package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type ClassifyCursorRepoImpl struct {
	DB                *gorm.DB
	ClassifyCursorDao *dal.ClassifyCursorDao
}

func (impl *ClassifyCursorRepoImpl) ListBySessions(ctx context.Context, sessionIDs ...string) ([]*model.ClassifyCursor, error) {
	if len(sessionIDs) == 0 {
		return []*model.ClassifyCursor{}, nil
	}
	list, err := impl.ClassifyCursorDao.ListClassifyCursors(ctx, impl.DB, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("list classify cursors: %w", err)
	}
	return xslices.Map(list, ClassifyCursor), nil
}

func (impl *ClassifyCursorRepoImpl) Save(ctx context.Context, cursors ...*model.ClassifyCursor) error {
	if err := impl.ClassifyCursorDao.SaveClassifyCursors(ctx, impl.DB, xslices.Map(cursors, ClassifyCursorDO)); err != nil {
		return fmt.Errorf("save classify cursors: %w", err)
	}
	return nil
}
