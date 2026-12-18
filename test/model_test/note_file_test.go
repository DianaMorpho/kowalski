package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestNoteFile covers:
// - when a file is written and read back, keeps the frontmatter fields and the body
// - when the user added frontmatter properties, keeps them after Kowalski's fields
// - when the text has no frontmatter, all of it is the body
// - when the frontmatter is not closed, all of the text is the body
// - when two texts differ, their revisions differ
func TestNoteFile(t *testing.T) {
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	t.Run("when a file is written and read back, keeps the frontmatter fields and the body", func(t *testing.T) {
		file := &model.NoteFile{DirectionID: 3, Direction: `Billing "合规"`, UpdatedAt: at, CoveredUntil: at.Add(-time.Hour), Body: "# proj\n\n正文"}

		got := model.ParseNoteFile(file.Text())

		assert.Equal(t, int64(3), got.DirectionID)
		assert.Equal(t, `Billing "合规"`, got.Direction)
		assert.True(t, got.UpdatedAt.Equal(at))
		assert.True(t, got.CoveredUntil.Equal(at.Add(-time.Hour)))
		assert.Equal(t, "# proj\n\n正文\n", got.Body)
		assert.Empty(t, got.ExtraFrontmatter)
	})
	t.Run("when the user added frontmatter properties, keeps them after Kowalski's fields", func(t *testing.T) {
		text := "---\ntags:\n  - billing\nkowalski_direction_id: 3\ndirection: proj\naliases: [p]\n---\n\n# proj\n"

		file := model.ParseNoteFile(text)

		assert.Equal(t, "tags:\n  - billing\naliases: [p]", file.ExtraFrontmatter)
		assert.Equal(t, "---\nkowalski_direction_id: 3\ndirection: \"proj\"\ntags:\n  - billing\naliases: [p]\n---\n\n# proj\n", file.Text())
	})
	t.Run("when the text has no frontmatter, all of it is the body", func(t *testing.T) {
		file := model.ParseNoteFile("# proj\n")

		assert.Equal(t, "# proj\n", file.Body)
		assert.Zero(t, file.DirectionID)
	})
	t.Run("when the frontmatter is not closed, all of the text is the body", func(t *testing.T) {
		assert.Equal(t, "---\ndirection: x\n", model.ParseNoteFile("---\ndirection: x\n").Body)
	})
	t.Run("when two texts differ, their revisions differ", func(t *testing.T) {
		assert.NotEqual(t, model.NoteRevision("a"), model.NoteRevision("b"))
		assert.Equal(t, model.ParseNoteFile("a").Revision, model.NoteRevision("a"))
	})
}

// TestNotesSlug covers:
// - when the name has spaces, punctuation and upper case, joins the words with dashes in lower case
// - when the name has Chinese, keeps it
// - when the name has no letter or digit, falls back to direction
func TestNotesSlug(t *testing.T) {
	t.Run("when the name has spaces, punctuation and upper case, joins the words with dashes in lower case", func(t *testing.T) {
		assert.Equal(t, "billing-v2-eu", model.NotesSlug("  Billing V2 / EU! "))
	})
	t.Run("when the name has Chinese, keeps it", func(t *testing.T) {
		assert.Equal(t, "billing-合规", model.NotesSlug("Billing 合规"))
	})
	t.Run("when the name has no letter or digit, falls back to direction", func(t *testing.T) {
		assert.Equal(t, "direction", model.NotesSlug("/// ..."))
	})
}

// TestRenderNotesIndex covers:
// - when directions have notes, links each with a wikilink and its description, and lists the others apart
func TestRenderNotesIndex(t *testing.T) {
	t.Run("when directions have notes, links each with a wikilink and its description, and lists the others apart", func(t *testing.T) {
		directions := []*model.Direction{
			{Name: "Billing 合规", Description: "数据合规\n主线", NotesFile: "billing-合规"},
			{Name: "新方向"},
		}

		index := model.RenderNotesIndex(directions, time.Now())

		assert.Contains(t, index, "- [[directions/billing-合规|Billing 合规]] — 数据合规 主线\n")
		assert.Contains(t, index, "## 尚无笔记\n\n- 新方向\n")
	})
}

// TestNoteComment covers:
// - when the body is blank, returns ErrEmptyComment
// - when a callout becomes a comment, comes from Obsidian about the callout's section
// - when the same callout is read twice, the comments are the same
// - when resolved, records the reply and the time, and reopening clears the time
// - when the quote comes with the words around it, keeps the 80 characters of each side nearest to the quote, trimmed
// - when there is no quote, drops the words around it
// - when an open comment is edited, keeps the trimmed body
// - when the edited body is blank, returns ErrEmptyComment and keeps the body
// - when a resolved comment is edited, returns ErrCommentResolved and keeps the body
func TestNoteComment(t *testing.T) {
	t.Run("when the body is blank, returns ErrEmptyComment", func(t *testing.T) {
		_, err := model.NewNoteComment(1, model.NoteCommentFromCLI, model.NoteQuote{}, " \n")

		assert.ErrorIs(t, err, model.ErrEmptyComment)
	})
	t.Run("when a callout becomes a comment, comes from Obsidian about the callout's section", func(t *testing.T) {
		comment, err := model.NewCalloutComment(1, &model.KowalskiCallout{Section: "值守", Text: "删掉"})

		assert.NoError(t, err)
		assert.Equal(t, model.NoteCommentFromObsidian, comment.Source)
		assert.Equal(t, "值守", comment.Quote)
		assert.True(t, comment.IsOpen())
	})
	t.Run("when the same callout is read twice, the comments are the same", func(t *testing.T) {
		callout := &model.KowalskiCallout{Section: "值守", Text: "删掉"}
		first, _ := model.NewCalloutComment(1, callout)
		second, _ := model.NewCalloutComment(1, callout)
		first.ID = 5

		assert.True(t, second.SameAs(first))
		assert.Equal(t, "c5", first.PromptID())
	})
	t.Run("when resolved, records the reply and the time, and reopening clears the time", func(t *testing.T) {
		comment, _ := model.NewNoteComment(1, model.NoteCommentFromCLI, model.NoteQuote{}, "改")

		comment.Resolve(" 改好了 ")
		resolvedAt := comment.ResolvedAt
		comment.Reopen()

		assert.Equal(t, "改好了", comment.Reply)
		assert.False(t, resolvedAt.IsZero())
		assert.True(t, comment.IsOpen())
		assert.True(t, comment.ResolvedAt.IsZero())
	})
	t.Run("when the quote comes with the words around it, keeps the 80 characters of each side nearest to the quote, trimmed", func(t *testing.T) {
		prefix := " " + strings.Repeat("前", 100) + "紧挨着 \n"
		suffix := " 紧随" + strings.Repeat("后", 100) + " "

		comment, err := model.NewNoteComment(1, model.NoteCommentFromDashboard, model.NoteQuote{Text: " 告警 ", Prefix: prefix, Suffix: suffix}, "改")

		require.NoError(t, err)
		assert.Equal(t, "告警", comment.Quote)
		assert.Equal(t, strings.Repeat("前", 77)+"紧挨着", comment.QuotePrefix)
		assert.Equal(t, "紧随"+strings.Repeat("后", 78), comment.QuoteSuffix)
	})
	t.Run("when there is no quote, drops the words around it", func(t *testing.T) {
		comment, err := model.NewNoteComment(1, model.NoteCommentFromDashboard, model.NoteQuote{Text: " ", Prefix: "前", Suffix: "后"}, "改")

		require.NoError(t, err)
		assert.Equal(t, []string{"", "", ""}, []string{comment.Quote, comment.QuotePrefix, comment.QuoteSuffix})
	})
	t.Run("when an open comment is edited, keeps the trimmed body", func(t *testing.T) {
		comment, _ := model.NewNoteComment(1, model.NoteCommentFromCLI, model.NoteQuote{}, "改")

		require.NoError(t, comment.Edit(" 改成这样 "))

		assert.Equal(t, "改成这样", comment.Body)
	})
	t.Run("when the edited body is blank, returns ErrEmptyComment and keeps the body", func(t *testing.T) {
		comment, _ := model.NewNoteComment(1, model.NoteCommentFromCLI, model.NoteQuote{}, "改")

		assert.ErrorIs(t, comment.Edit(" \n"), model.ErrEmptyComment)
		assert.Equal(t, "改", comment.Body)
	})
	t.Run("when a resolved comment is edited, returns ErrCommentResolved and keeps the body", func(t *testing.T) {
		comment, _ := model.NewNoteComment(1, model.NoteCommentFromCLI, model.NoteQuote{}, "改")
		comment.Resolve("")

		assert.ErrorIs(t, comment.Edit("别的"), model.ErrCommentResolved)
		assert.Equal(t, "改", comment.Body)
	})
}
