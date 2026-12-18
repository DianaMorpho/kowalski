package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type ManagedThreadRepoImpl struct {
	DB               *gorm.DB
	ManagedThreadDao *dal.ManagedThreadDao
}

func (impl *ManagedThreadRepoImpl) Create(ctx context.Context, thread *model.ManagedThread) error {
	data := ManagedThreadDO(thread)
	created, err := impl.ManagedThreadDao.Create(ctx, impl.DB, data)
	if err != nil {
		return fmt.Errorf("store task of thread %s: %w", thread.ThreadRootID, err)
	}
	if !created {
		return fmt.Errorf("task of thread %s: %w", thread.ThreadRootID, model.ErrExists)
	}
	thread.ID = data.ID
	return nil
}

func (impl *ManagedThreadRepoImpl) SaveClaim(ctx context.Context, thread *model.ManagedThread) (bool, error) {
	updated, err := impl.ManagedThreadDao.UpdateClaim(ctx, impl.DB, ManagedThreadDO(thread))
	if err != nil {
		return false, fmt.Errorf("store the session of task %d: %w", thread.ID, err)
	}
	if updated {
		return true, nil
	}
	_, err = impl.Get(ctx, thread.ID)
	return false, err
}

func (impl *ManagedThreadRepoImpl) SaveExternalRef(ctx context.Context, thread *model.ManagedThread) error {
	updated, err := impl.ManagedThreadDao.UpdateExternalRef(ctx, impl.DB, ManagedThreadDO(thread))
	if err != nil {
		return fmt.Errorf("store the external ref of task %d: %w", thread.ID, err)
	}
	if !updated {
		return fmt.Errorf("task %d: %w", thread.ID, model.ErrNotFound)
	}
	return nil
}

func (impl *ManagedThreadRepoImpl) SaveState(ctx context.Context, thread *model.ManagedThread) error {
	updated, err := impl.ManagedThreadDao.UpdateState(ctx, impl.DB, ManagedThreadDO(thread))
	if err != nil {
		return fmt.Errorf("store task %d: %w", thread.ID, err)
	}
	if updated {
		return nil
	}
	if _, err := impl.Get(ctx, thread.ID); err != nil {
		return err
	}
	return fmt.Errorf("task %d: %w", thread.ID, model.ErrTaskClosed)
}

func (impl *ManagedThreadRepoImpl) SaveReopened(ctx context.Context, thread *model.ManagedThread, from model.ManagedThreadStatus) error {
	updated, err := impl.ManagedThreadDao.UpdateReopened(ctx, impl.DB, ManagedThreadDO(thread), string(from))
	if err != nil {
		return fmt.Errorf("store reopened task %d: %w", thread.ID, err)
	}
	if updated {
		return nil
	}
	stored, err := impl.Get(ctx, thread.ID)
	if err != nil {
		return err
	}
	return fmt.Errorf("task %d is %s, no longer %s: %w", thread.ID, stored.Status, from, model.ErrTaskChanged)
}

func (impl *ManagedThreadRepoImpl) Get(ctx context.Context, id int64) (*model.ManagedThread, error) {
	data, err := impl.ManagedThreadDao.Get(ctx, impl.DB, id)
	return managedThreadOrNotFound(data, err, fmt.Sprintf("task %d", id))
}

func (impl *ManagedThreadRepoImpl) GetByThreadRootID(ctx context.Context, threadRootID string) (*model.ManagedThread, error) {
	data, err := impl.ManagedThreadDao.GetByThreadRootID(ctx, impl.DB, threadRootID)
	return managedThreadOrNotFound(data, err, "task of thread "+threadRootID)
}

func (impl *ManagedThreadRepoImpl) GetBySessionID(ctx context.Context, sessionID string) (*model.ManagedThread, error) {
	data, err := impl.ManagedThreadDao.GetBySessionID(ctx, impl.DB, sessionID)
	return managedThreadOrNotFound(data, err, "task of session "+sessionID)
}

func (impl *ManagedThreadRepoImpl) List(ctx context.Context, query *model.ManagedThreadQuery) ([]*model.ManagedThread, error) {
	list, err := impl.ManagedThreadDao.List(ctx, impl.DB, &dal.ManagedThreadQuery{
		DirectionID: query.DirectionID,
		Statuses:    xslices.Map(query.Statuses, func(status model.ManagedThreadStatus) string { return string(status) }),
		Unclaimed:   query.Unclaimed,
	})
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return xslices.Map(list, ManagedThread), nil
}

func managedThreadOrNotFound(data *dal.ManagedThread, err error, what string) (*model.ManagedThread, error) {
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	if data == nil {
		return nil, fmt.Errorf("%s: %w", what, model.ErrNotFound)
	}
	return ManagedThread(data), nil
}

type BotProfileRepoImpl struct {
	BotProfilesDao *dal.BotProfilesDao
}

func (impl *BotProfileRepoImpl) List(ctx context.Context) ([]*model.BotProfile, error) {
	list, err := impl.BotProfilesDao.Read()
	if err != nil {
		return nil, err
	}
	return xslices.Map(list, BotProfile), nil
}
