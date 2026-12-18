package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type DirectionRepoImpl struct {
	DB           *gorm.DB
	DirectionDao *dal.DirectionDao
}

func (impl *DirectionRepoImpl) Transaction(ctx context.Context, f func(r repo.DirectionRepo) error) error {
	return impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return f(&DirectionRepoImpl{DB: tx, DirectionDao: impl.DirectionDao})
	})
}

func (impl *DirectionRepoImpl) Create(ctx context.Context, direction *model.Direction) error {
	return impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		data := DirectionDO(direction)
		created, err := impl.DirectionDao.CreateDirection(ctx, tx, data)
		if err != nil {
			return fmt.Errorf("create direction %q: %w", direction.Name, err)
		}
		if !created {
			return fmt.Errorf("direction %q: %w", direction.Name, model.ErrExists)
		}
		direction.ID = data.ID
		if err := impl.DirectionDao.ReplaceSessions(ctx, tx, []int64{data.ID}, DirectionSessionDOs(direction)); err != nil {
			return fmt.Errorf("store sessions of direction %q: %w", direction.Name, err)
		}
		return nil
	})
}

func (impl *DirectionRepoImpl) Update(ctx context.Context, directions ...*model.Direction) error {
	return impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, direction := range directions {
			if err := impl.updateDirection(ctx, tx, direction); err != nil {
				return err
			}
		}
		idList := xslices.Map(directions, func(direction *model.Direction) int64 { return direction.ID })
		if err := impl.DirectionDao.ReplaceSessions(ctx, tx, idList, xslices.FlatMap(directions, DirectionSessionDOs)); err != nil {
			return fmt.Errorf("store sessions of directions: %w", err)
		}
		return nil
	})
}

func (impl *DirectionRepoImpl) updateDirection(ctx context.Context, tx *gorm.DB, direction *model.Direction) error {
	sameName, err := impl.DirectionDao.GetDirectionByName(ctx, tx, direction.Name)
	if err != nil {
		return fmt.Errorf("find direction %q: %w", direction.Name, err)
	}
	if sameName != nil && sameName.ID != direction.ID {
		return fmt.Errorf("direction %q: %w", direction.Name, model.ErrExists)
	}
	updated, err := impl.DirectionDao.UpdateDirection(ctx, tx, DirectionDO(direction))
	if err != nil {
		return fmt.Errorf("update direction %q: %w", direction.Name, err)
	}
	if !updated {
		return fmt.Errorf("direction %q: %w", direction.Name, model.ErrNotFound)
	}
	return nil
}

func (impl *DirectionRepoImpl) UpdateNotesState(ctx context.Context, direction *model.Direction) error {
	updated, err := impl.DirectionDao.UpdateNotesState(ctx, impl.DB, DirectionDO(direction))
	if err != nil {
		return fmt.Errorf("update notes state of direction %q: %w", direction.Name, err)
	}
	if !updated {
		return fmt.Errorf("direction %q: %w", direction.Name, model.ErrNotFound)
	}
	return nil
}

func (impl *DirectionRepoImpl) Delete(ctx context.Context, direction *model.Direction) error {
	deleted, err := impl.DirectionDao.DeleteDirection(ctx, impl.DB, direction.ID)
	if err != nil {
		return fmt.Errorf("delete direction %q: %w", direction.Name, err)
	}
	if !deleted {
		return fmt.Errorf("direction %q: %w", direction.Name, model.ErrNotFound)
	}
	return nil
}

func (impl *DirectionRepoImpl) GetByName(ctx context.Context, name string) (*model.Direction, error) {
	data, err := impl.DirectionDao.GetDirectionByName(ctx, impl.DB, name)
	if err != nil {
		return nil, fmt.Errorf("get direction %q: %w", name, err)
	}
	if data == nil {
		return nil, fmt.Errorf("direction %q: %w", name, model.ErrNotFound)
	}
	sessions, err := impl.DirectionDao.ListSessions(ctx, impl.DB, []int64{data.ID})
	if err != nil {
		return nil, fmt.Errorf("get sessions of direction %q: %w", name, err)
	}
	return Direction(data, sessions), nil
}

func (impl *DirectionRepoImpl) List(ctx context.Context) ([]*model.Direction, error) {
	list, err := impl.DirectionDao.ListDirections(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("list directions: %w", err)
	}
	return impl.assemble(ctx, list)
}

func (impl *DirectionRepoImpl) ListBySessions(ctx context.Context, sessionIDs ...string) ([]*model.Direction, error) {
	list, err := impl.DirectionDao.ListDirectionsBySessions(ctx, impl.DB, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("list directions of sessions %q: %w", sessionIDs, err)
	}
	return impl.assemble(ctx, list)
}

func (impl *DirectionRepoImpl) assemble(ctx context.Context, list []*dal.Direction) ([]*model.Direction, error) {
	idList := xslices.Map(list, func(data *dal.Direction) int64 { return data.ID })
	sessions, err := impl.DirectionDao.ListSessions(ctx, impl.DB, idList)
	if err != nil {
		return nil, fmt.Errorf("list sessions of directions: %w", err)
	}
	return Directions(list, sessions), nil
}
