package repo_impl

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type NoteCommentRepoImpl struct {
	DB             *gorm.DB
	NoteCommentDao *dal.NoteCommentDao
}

func (impl *NoteCommentRepoImpl) Create(ctx context.Context, comment *model.NoteComment) error {
	data := NoteCommentDO(comment)
	if err := impl.NoteCommentDao.Create(ctx, impl.DB, data); err != nil {
		return fmt.Errorf("create comment on direction %d: %w", comment.DirectionID, err)
	}
	comment.ID = data.ID
	return nil
}

func (impl *NoteCommentRepoImpl) Update(ctx context.Context, comment *model.NoteComment) error {
	updated, err := impl.NoteCommentDao.Update(ctx, impl.DB, NoteCommentDO(comment))
	if err != nil {
		return fmt.Errorf("update comment %d: %w", comment.ID, err)
	}
	if !updated {
		return fmt.Errorf("comment %d: %w", comment.ID, model.ErrNotFound)
	}
	return nil
}

func (impl *NoteCommentRepoImpl) UpdateOpenBody(ctx context.Context, comment *model.NoteComment) error {
	updated, err := impl.NoteCommentDao.UpdateBody(ctx, impl.DB, NoteCommentDO(comment), string(model.NoteCommentOpen))
	if err != nil {
		return fmt.Errorf("update comment %d: %w", comment.ID, err)
	}
	if !updated {
		return impl.whyNotOpen(ctx, comment.ID)
	}
	return nil
}

func (impl *NoteCommentRepoImpl) DeleteOpen(ctx context.Context, id int64) error {
	deleted, err := impl.NoteCommentDao.Delete(ctx, impl.DB, id, string(model.NoteCommentOpen))
	if err != nil {
		return fmt.Errorf("delete comment %d: %w", id, err)
	}
	if !deleted {
		return impl.whyNotOpen(ctx, id)
	}
	return nil
}

// whyNotOpen tells why no open comment has the id: there is no such comment, or it is resolved.
func (impl *NoteCommentRepoImpl) whyNotOpen(ctx context.Context, id int64) error {
	if _, err := impl.Get(ctx, id); err != nil {
		return err
	}
	return fmt.Errorf("comment %d: %w", id, model.ErrCommentResolved)
}

func (impl *NoteCommentRepoImpl) Get(ctx context.Context, id int64) (*model.NoteComment, error) {
	data, err := impl.NoteCommentDao.Get(ctx, impl.DB, id)
	if err != nil {
		return nil, fmt.Errorf("get comment %d: %w", id, err)
	}
	if data == nil {
		return nil, fmt.Errorf("comment %d: %w", id, model.ErrNotFound)
	}
	return NoteComment(data), nil
}

func (impl *NoteCommentRepoImpl) ListOpen(ctx context.Context, directionID int64) ([]*model.NoteComment, error) {
	return impl.list(ctx, directionID, string(model.NoteCommentOpen))
}

func (impl *NoteCommentRepoImpl) List(ctx context.Context, directionID int64) ([]*model.NoteComment, error) {
	return impl.list(ctx, directionID, "")
}

func (impl *NoteCommentRepoImpl) list(ctx context.Context, directionID int64, status string) ([]*model.NoteComment, error) {
	list, err := impl.NoteCommentDao.List(ctx, impl.DB, directionID, status)
	if err != nil {
		return nil, fmt.Errorf("list comments on direction %d: %w", directionID, err)
	}
	return xslices.Map(list, NoteComment), nil
}

func NoteCommentDO(comment *model.NoteComment) *dal.NoteComment {
	return &dal.NoteComment{
		ID:          comment.ID,
		DirectionID: comment.DirectionID,
		Source:      string(comment.Source),
		Quote:       comment.Quote,
		QuotePrefix: comment.QuotePrefix,
		QuoteSuffix: comment.QuoteSuffix,
		Body:        comment.Body,
		Status:      string(comment.Status),
		Reply:       comment.Reply,
		GmtCreated:  comment.CreatedAt,
		GmtResolved: comment.ResolvedAt,
	}
}

func NoteComment(data *dal.NoteComment) *model.NoteComment {
	return &model.NoteComment{
		ID:          data.ID,
		DirectionID: data.DirectionID,
		Source:      model.NoteCommentSource(data.Source),
		Quote:       data.Quote,
		QuotePrefix: data.QuotePrefix,
		QuoteSuffix: data.QuoteSuffix,
		Body:        data.Body,
		Status:      model.NoteCommentStatus(data.Status),
		Reply:       data.Reply,
		CreatedAt:   data.GmtCreated,
		ResolvedAt:  data.GmtResolved,
	}
}
