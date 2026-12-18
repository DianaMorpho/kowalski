package repo

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

func newNoteCommentRepo(t *testing.T) *repo_impl.NoteCommentRepoImpl {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.NoteCommentRepoImpl{DB: db, NoteCommentDao: &dal.NoteCommentDao{}}
}

func createComment(t *testing.T, r *repo_impl.NoteCommentRepoImpl, quote model.NoteQuote, body string) *model.NoteComment {
	t.Helper()
	comment, err := model.NewNoteComment(1, model.NoteCommentFromDashboard, quote, body)
	require.NoError(t, err)
	require.NoError(t, r.Create(context.Background(), comment))
	return comment
}

// TestNoteCommentRepoImpl covers:
// - when a comment keeps the words around its quote, reads them back
// - when an open comment's body is updated, stores only the body
// - when a resolved comment's body is updated, returns ErrCommentResolved and keeps the body
// - when an open comment is deleted, reads it no more
// - when a resolved comment is deleted, returns ErrCommentResolved and keeps it
// - when there is no such comment, updating or deleting returns ErrNotFound
func TestNoteCommentRepoImpl(t *testing.T) {
	ctx := context.Background()

	t.Run("when a comment keeps the words around its quote, reads them back", func(t *testing.T) {
		r := newNoteCommentRepo(t)
		comment := createComment(t, r, model.NoteQuote{Text: "告警", Prefix: "第二条", Suffix: "要删"}, "改")

		got, err := r.Get(ctx, comment.ID)

		require.NoError(t, err)
		assert.Equal(t, []string{"告警", "第二条", "要删"}, []string{got.Quote, got.QuotePrefix, got.QuoteSuffix})
	})
	t.Run("when an open comment's body is updated, stores only the body", func(t *testing.T) {
		r := newNoteCommentRepo(t)
		comment := createComment(t, r, model.NoteQuote{Text: "告警", Prefix: "第二条"}, "改")
		comment.Body, comment.Quote = "改成这样", "别的"

		require.NoError(t, r.UpdateOpenBody(ctx, comment))

		got, err := r.Get(ctx, comment.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"改成这样", "告警", "第二条"}, []string{got.Body, got.Quote, got.QuotePrefix})
	})
	t.Run("when a resolved comment's body is updated, returns ErrCommentResolved and keeps the body", func(t *testing.T) {
		r := newNoteCommentRepo(t)
		comment := createComment(t, r, model.NoteQuote{}, "改")
		comment.Resolve("改好了")
		require.NoError(t, r.Update(ctx, comment))
		comment.Body = "改成这样"

		err := r.UpdateOpenBody(ctx, comment)

		assert.ErrorIs(t, err, model.ErrCommentResolved)
		got, getErr := r.Get(ctx, comment.ID)
		require.NoError(t, getErr)
		assert.Equal(t, "改", got.Body)
	})
	t.Run("when an open comment is deleted, reads it no more", func(t *testing.T) {
		r := newNoteCommentRepo(t)
		comment := createComment(t, r, model.NoteQuote{}, "写错了")
		kept := createComment(t, r, model.NoteQuote{}, "留着")

		require.NoError(t, r.DeleteOpen(ctx, comment.ID))

		_, err := r.Get(ctx, comment.ID)
		assert.ErrorIs(t, err, model.ErrNotFound)
		list, err := r.List(ctx, 1)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, kept.ID, list[0].ID)
	})
	t.Run("when a resolved comment is deleted, returns ErrCommentResolved and keeps it", func(t *testing.T) {
		r := newNoteCommentRepo(t)
		comment := createComment(t, r, model.NoteQuote{}, "改")
		comment.Resolve("改好了")
		require.NoError(t, r.Update(ctx, comment))

		err := r.DeleteOpen(ctx, comment.ID)

		assert.ErrorIs(t, err, model.ErrCommentResolved)
		_, getErr := r.Get(ctx, comment.ID)
		assert.NoError(t, getErr)
	})
	t.Run("when there is no such comment, updating or deleting returns ErrNotFound", func(t *testing.T) {
		r := newNoteCommentRepo(t)

		updateErr := r.UpdateOpenBody(ctx, &model.NoteComment{ID: 42, Body: "改"})
		deleteErr := r.DeleteOpen(ctx, 42)

		assert.ErrorIs(t, updateErr, model.ErrNotFound)
		assert.ErrorIs(t, deleteErr, model.ErrNotFound)
	})
}
