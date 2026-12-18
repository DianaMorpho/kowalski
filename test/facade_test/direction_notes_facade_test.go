package facade

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

func newNotesService() *fakeDirectionService {
	return &fakeDirectionService{updates: []*model.NotesUpdate{
		{DirectionName: "proj", Items: 3, Written: true, NotesPath: "/vault/directions/proj.md", RepliedComments: 1},
		{DirectionName: "idle"},
	}}
}

// TestDirectionFacadeUpdateNotes covers:
// - when the name has spaces, updates the direction of the trimmed name
// - when the service returns an update, returns it as a view with camelCase keys
// - when the service fails, returns its error
func TestDirectionFacadeUpdateNotes(t *testing.T) {
	ctx := context.Background()

	t.Run("when the name has spaces, updates the direction of the trimmed name", func(t *testing.T) {
		service := newNotesService()
		f := &facade.DirectionFacade{DirectionService: service}

		_, err := f.UpdateNotes(ctx, " proj ")

		require.NoError(t, err)
		assert.Equal(t, "proj", service.name)
	})
	t.Run("when the service returns an update, returns it as a view with camelCase keys", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: newNotesService()}

		view, err := f.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"direction":"proj","items":3,"written":true,"notesPath":"/vault/directions/proj.md","repliedComments":1}`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: &fakeDirectionService{err: model.ErrNotFound}}

		_, err := f.UpdateNotes(ctx, "ghost")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionFacadeUpdateAllNotes covers:
// - when a direction failed, returns its error message on its view, in order
// - when the service fails after some directions, returns their views and the error
func TestDirectionFacadeUpdateAllNotes(t *testing.T) {
	ctx := context.Background()

	t.Run("when a direction failed, returns its error message on its view, in order", func(t *testing.T) {
		service := newNotesService()
		service.updates[0].Err = errors.New("model down")
		f := &facade.DirectionFacade{DirectionService: service}

		views, err := f.UpdateAllNotes(ctx)

		require.NoError(t, err)
		data, err := json.Marshal(views)
		require.NoError(t, err)
		assert.JSONEq(t, `[{"direction":"proj","items":3,"written":true,"notesPath":"/vault/directions/proj.md","repliedComments":1,"error":"model down"},{"direction":"idle","items":0,"written":false,"repliedComments":0}]`, string(data))
	})
	t.Run("when the service fails after some directions, returns their views and the error", func(t *testing.T) {
		errService := errors.New("boom")
		service := newNotesService()
		service.err = errService
		f := &facade.DirectionFacade{DirectionService: service}

		views, err := f.UpdateAllNotes(ctx)

		assert.ErrorIs(t, err, errService)
		assert.Len(t, views, 2)
	})
}

// TestDirectionFacadeNotes covers:
// - when the direction has a notes file, returns its path, times, markdown and open comments
// - when the direction has no notes file yet, says it is not written
// - when the service fails, returns its error
func TestDirectionFacadeNotes(t *testing.T) {
	ctx := context.Background()
	direction := &model.Direction{Name: "proj"}

	t.Run("when the direction has a notes file, returns its path, times, markdown and open comments", func(t *testing.T) {
		service := &fakeDirectionService{snapshot: &model.NotesSnapshot{
			Direction:    direction,
			Path:         "/vault/directions/proj.md",
			File:         &model.NoteFile{Body: "# proj", UpdatedAt: time.Unix(100, 0)},
			OpenComments: []*model.NoteComment{{ID: 3, Source: model.NoteCommentFromObsidian, Body: "改", Status: model.NoteCommentOpen}},
		}}
		f := &facade.DirectionFacade{DirectionService: service}

		view, err := f.Notes(ctx, " proj ")

		require.NoError(t, err)
		assert.Equal(t, "proj", service.name)
		assert.True(t, view.Written)
		assert.Equal(t, "# proj", view.Markdown)
		assert.Equal(t, time.Unix(100, 0), view.UpdatedAt)
		require.Len(t, view.OpenComments, 1)
		assert.Equal(t, "obsidian", view.OpenComments[0].Source)
	})
	t.Run("when the direction has no notes file yet, says it is not written", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: &fakeDirectionService{snapshot: &model.NotesSnapshot{Direction: direction}}}

		view, err := f.Notes(ctx, "proj")

		require.NoError(t, err)
		assert.False(t, view.Written)
		assert.Empty(t, view.OpenComments)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: &fakeDirectionService{err: model.ErrNotFound}}

		_, err := f.Notes(ctx, "ghost")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestDirectionFacadeNotesHistory covers:
// - when the limit is not positive, asks for the default 20 commits
func TestDirectionFacadeNotesHistory(t *testing.T) {
	t.Run("when the limit is not positive, asks for the default 20 commits", func(t *testing.T) {
		service := &fakeDirectionService{}
		f := &facade.DirectionFacade{DirectionService: service}

		commits, err := f.NotesHistory(context.Background(), "proj", 0)

		require.NoError(t, err)
		assert.Equal(t, 20, service.limit)
		assert.True(t, commits[0].ByKowalski)
	})
}

// TestDirectionFacadeAddNoteComment covers:
// - when a comment is added, passes the source and returns the comment as a view
// - when a comment quotes words with the words around them, passes them and returns them as quotePrefix and quoteSuffix
func TestDirectionFacadeAddNoteComment(t *testing.T) {
	t.Run("when a comment is added, passes the source and returns the comment as a view", func(t *testing.T) {
		service := &fakeDirectionService{comment: &model.NoteComment{ID: 7, Source: model.NoteCommentFromCLI, Body: "改", Status: model.NoteCommentOpen}}
		f := &facade.DirectionFacade{DirectionService: service}

		view, err := f.AddNoteComment(context.Background(), " proj ", "cli", facade.NoteQuoteInput{}, "改")

		require.NoError(t, err)
		assert.Equal(t, "proj", service.name)
		assert.Equal(t, model.NoteCommentFromCLI, service.source)
		assert.Equal(t, int64(7), view.ID)
		assert.Equal(t, "open", view.Status)
	})
	t.Run("when a comment quotes words with the words around them, passes them and returns them as quotePrefix and quoteSuffix", func(t *testing.T) {
		comment := &model.NoteComment{ID: 7, Quote: "告警", QuotePrefix: "第二条", QuoteSuffix: "要删", Body: "改", Status: model.NoteCommentOpen}
		service := &fakeDirectionService{comment: comment}
		f := &facade.DirectionFacade{DirectionService: service}

		view, err := f.AddNoteComment(context.Background(), "proj", "dashboard", facade.NoteQuoteInput{Text: "告警", Prefix: "第二条", Suffix: "要删"}, "改")

		require.NoError(t, err)
		assert.Equal(t, model.NoteQuote{Text: "告警", Prefix: "第二条", Suffix: "要删"}, service.quote)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"quote":"告警","quotePrefix":"第二条","quoteSuffix":"要删"`)
	})
}

// TestDirectionFacadeChangeNoteComment covers:
// - when an open comment is edited, passes the id and the body and returns the comment as a view
// - when a comment is deleted, passes the id
// - when the comment is resolved, returns an error the dashboard answers with 409
// - when the edited body is blank, returns an error the dashboard answers with 400
func TestDirectionFacadeChangeNoteComment(t *testing.T) {
	ctx := context.Background()
	t.Run("when an open comment is edited, passes the id and the body and returns the comment as a view", func(t *testing.T) {
		service := &fakeDirectionService{comment: &model.NoteComment{ID: 7, Body: "改成这样", Status: model.NoteCommentOpen}}
		f := &facade.DirectionFacade{DirectionService: service}

		view, err := f.EditNoteComment(ctx, 7, "改成这样")

		require.NoError(t, err)
		assert.Equal(t, []any{int64(7), "改成这样"}, []any{service.commentID, service.body})
		assert.Equal(t, "改成这样", view.Body)
	})
	t.Run("when a comment is deleted, passes the id", func(t *testing.T) {
		service := &fakeDirectionService{}
		f := &facade.DirectionFacade{DirectionService: service}

		require.NoError(t, f.DeleteNoteComment(ctx, 7))

		assert.Equal(t, int64(7), service.commentID)
	})
	t.Run("when the comment is resolved, returns an error the dashboard answers with 409", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: &fakeDirectionService{err: model.ErrCommentResolved}}

		_, editErr := f.EditNoteComment(ctx, 7, "改")
		deleteErr := f.DeleteNoteComment(ctx, 7)

		assert.Equal(t, facade.ErrorConflict, facade.KindOf(editErr))
		assert.Equal(t, facade.ErrorConflict, facade.KindOf(deleteErr))
	})
	t.Run("when the edited body is blank, returns an error the dashboard answers with 400", func(t *testing.T) {
		f := &facade.DirectionFacade{DirectionService: &fakeDirectionService{err: model.ErrEmptyComment}}

		_, err := f.EditNoteComment(ctx, 7, " ")

		assert.Equal(t, facade.ErrorBadInput, facade.KindOf(err))
	})
}
