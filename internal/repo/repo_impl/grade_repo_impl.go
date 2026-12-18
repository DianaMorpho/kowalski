package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type GradeRepoImpl struct {
	DB       *gorm.DB
	GradeDao *dal.GradeDao
}

func (impl *GradeRepoImpl) Save(ctx context.Context, grades []*model.Grade) error {
	if _, err := impl.GradeDao.CreateGrades(ctx, impl.DB, xslices.Map(grades, GradeDO)); err != nil {
		return fmt.Errorf("save grades: %w", err)
	}
	return nil
}

func (impl *GradeRepoImpl) ListUngraded(ctx context.Context, limit int) ([]*model.SessionMessage, error) {
	list, err := impl.GradeDao.ListMessagesWithoutGrade(ctx, impl.DB, model.SenderSession, limit)
	if err != nil {
		return nil, fmt.Errorf("list ungraded messages: %w", err)
	}
	return xslices.Map(list, SessionMessage), nil
}

func (impl *GradeRepoImpl) CountUngraded(ctx context.Context) (int, error) {
	count, err := impl.GradeDao.CountMessagesWithoutGrade(ctx, impl.DB, model.SenderSession)
	if err != nil {
		return 0, fmt.Errorf("count ungraded messages: %w", err)
	}
	return int(count), nil
}
