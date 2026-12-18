package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const rulesNotes = "# proj\n\n正文\n\n---\n\n## 笔记规则\n\n### 骨架\n\n- 主线一\n\n### 写法\n\n- 只写结论"

// TestParseDirectionNotes covers:
// - when the notes have no 笔记规则 section, all of them are the body
// - when the notes end with 笔记规则, splits off the skeleton and the writing rules and drops the rule line before it
// - when 笔记规则 text comes before any sub-heading, counts it as writing rules
// - when a heading sits inside a code block, does not treat it as a heading
func TestParseDirectionNotes(t *testing.T) {
	t.Run("when the notes have no 笔记规则 section, all of them are the body", func(t *testing.T) {
		notes := model.ParseDirectionNotes("# proj\n\n正文\n")

		assert.Equal(t, &model.DirectionNotes{Body: "# proj\n\n正文"}, notes)
	})
	t.Run("when the notes end with 笔记规则, splits off the skeleton and the writing rules and drops the rule line before it", func(t *testing.T) {
		notes := model.ParseDirectionNotes(rulesNotes)

		assert.Equal(t, &model.DirectionNotes{Body: "# proj\n\n正文", Skeleton: "- 主线一", Rules: "- 只写结论"}, notes)
	})
	t.Run("when 笔记规则 text comes before any sub-heading, counts it as writing rules", func(t *testing.T) {
		notes := model.ParseDirectionNotes("# proj\n\n## 笔记规则\n\n- 少用表格")

		assert.Equal(t, "- 少用表格", notes.Rules)
	})
	t.Run("when a heading sits inside a code block, does not treat it as a heading", func(t *testing.T) {
		notes := model.ParseDirectionNotes("# proj\n\n```\n## 笔记规则\n```\n")

		assert.Empty(t, notes.Rules)
		assert.Contains(t, notes.Body, "## 笔记规则")
	})
}

// TestDirectionNotesMarkdown covers:
// - when the notes have rules, writes them after the body and a rule line, and parsing gives the same notes back
// - when the notes have no skeleton and no rules, writes only the body
// - when an answer revises the notes, takes its body and skeleton and keeps the user's rules
// - when the answer has no skeleton, keeps the old skeleton
func TestDirectionNotesMarkdown(t *testing.T) {
	t.Run("when the notes have rules, writes them after the body and a rule line, and parsing gives the same notes back", func(t *testing.T) {
		notes := model.ParseDirectionNotes(rulesNotes)

		assert.Equal(t, rulesNotes+"\n", notes.Markdown())
	})
	t.Run("when the notes have no skeleton and no rules, writes only the body", func(t *testing.T) {
		assert.Equal(t, "# proj\n", (&model.DirectionNotes{Body: "# proj"}).Markdown())
	})
	t.Run("when an answer revises the notes, takes its body and skeleton and keeps the user's rules", func(t *testing.T) {
		current := &model.DirectionNotes{Body: "旧", Skeleton: "- 旧", Rules: "- 规则"}

		revised := current.Revise(&model.DirectionNotes{Body: "新", Skeleton: "- 新", Rules: "- 模型写的"})

		assert.Equal(t, &model.DirectionNotes{Body: "新", Skeleton: "- 新", Rules: "- 规则"}, revised)
	})
	t.Run("when the answer has no skeleton, keeps the old skeleton", func(t *testing.T) {
		current := &model.DirectionNotes{Body: "旧", Skeleton: "- 旧"}

		assert.Equal(t, "- 旧", current.Revise(&model.DirectionNotes{Body: "新"}).Skeleton)
	})
}

// TestDirectionNotesAddRule covers:
// - when the notes have no rules, the rule becomes the first bullet
// - when the notes have rules, appends the rule as a bullet on one line
// - when the rules already hold the rule, adds nothing
func TestDirectionNotesAddRule(t *testing.T) {
	t.Run("when the notes have no rules, the rule becomes the first bullet", func(t *testing.T) {
		notes := &model.DirectionNotes{}

		notes.AddRule(" 只写结论 ")

		assert.Equal(t, "- 只写结论", notes.Rules)
	})
	t.Run("when the notes have rules, appends the rule as a bullet on one line", func(t *testing.T) {
		notes := &model.DirectionNotes{Rules: "- 少用表格"}

		notes.AddRule("只写结论\n不写过程")

		assert.Equal(t, "- 少用表格\n- 只写结论 不写过程", notes.Rules)
	})
	t.Run("when the rules already hold the rule, adds nothing", func(t *testing.T) {
		notes := &model.DirectionNotes{Rules: "- 只写结论"}

		notes.AddRule("只写结论")

		assert.Equal(t, "- 只写结论", notes.Rules)
	})
}

// TestDirectionNotesBodyTextChars covers:
// - when the body has markup and a code block, counts only the letters outside the code block
// - when the body is longer than the trigger, needs compaction
func TestDirectionNotesBodyTextChars(t *testing.T) {
	t.Run("when the body has markup and a code block, counts only the letters outside the code block", func(t *testing.T) {
		notes := &model.DirectionNotes{Body: "# 标题\n\n| **甲** | 乙 |\n\n```mermaid\nflowchart LR\n```"}

		assert.Equal(t, 4, notes.BodyTextChars())
	})
	t.Run("when the body is longer than the trigger, needs compaction", func(t *testing.T) {
		assert.False(t, (&model.DirectionNotes{Body: strings.Repeat("字", 4000)}).NeedsCompaction())
		assert.True(t, (&model.DirectionNotes{Body: strings.Repeat("字", 4001)}).NeedsCompaction())
	})
}

// TestParseNotesAnswer covers:
// - when the answer wraps the notes in <notes>, reads them from the first level-1 heading
// - when the answer has no level-1 heading, returns ErrEmptyNotes
// - when the answer has replies, reads each non-empty reply with its comment id
// - when a reply is marked as a rule, says the comment sets a rule
// - when the model wraps the notes in a markdown fence, drops the fence
// - when the answer has no <notes> tag, reads the whole answer without the replies
func TestParseNotesAnswer(t *testing.T) {
	t.Run("when the answer wraps the notes in <notes>, reads them from the first level-1 heading", func(t *testing.T) {
		answer, err := model.ParseNotesAnswer("好的\n<notes>\n前言\n# proj\n\n正文\n</notes>")

		require.NoError(t, err)
		assert.Equal(t, "# proj\n\n正文", answer.Notes.Body)
	})
	t.Run("when the answer has no level-1 heading, returns ErrEmptyNotes", func(t *testing.T) {
		_, err := model.ParseNotesAnswer("<notes>## 只有二级</notes>")

		assert.ErrorIs(t, err, model.ErrEmptyNotes)
	})
	t.Run("when the answer has replies, reads each non-empty reply with its comment id", func(t *testing.T) {
		answer, err := model.ParseNotesAnswer("<notes># proj</notes><replies><reply comment=\"c1\">改了</reply><reply comment=\"c2\"> </reply></replies>")

		require.NoError(t, err)
		assert.Equal(t, []*model.CommentAnswer{{CommentID: "c1", Text: "改了"}}, answer.Answers)
	})
	t.Run("when a reply is marked as a rule, says the comment sets a rule", func(t *testing.T) {
		answer, err := model.ParseNotesAnswer(`<notes># proj</notes><replies><reply comment="c3" rule="true">记下了</reply></replies>`)

		require.NoError(t, err)
		assert.Equal(t, []*model.CommentAnswer{{CommentID: "c3", Text: "记下了", SetsRule: true}}, answer.Answers)
	})
	t.Run("when the model wraps the notes in a markdown fence, drops the fence", func(t *testing.T) {
		answer, err := model.ParseNotesAnswer("<notes>\n```markdown\n# proj\n\n正文\n```\n</notes>")

		require.NoError(t, err)
		assert.Equal(t, "# proj\n\n正文", answer.Notes.Body)
	})
	t.Run("when the answer has no <notes> tag, reads the whole answer without the replies", func(t *testing.T) {
		answer, err := model.ParseNotesAnswer("# proj\n\n正文\n<replies><reply comment=\"c1\">好</reply></replies>")

		require.NoError(t, err)
		assert.Equal(t, "# proj\n\n正文", answer.Notes.Body)
		assert.Len(t, answer.Answers, 1)
	})
}

// TestNotesRefs covers:
// - when a message gets a ref twice, gives it the same ref
// - when markdown has message links, Shorten writes them as refs and Expand writes them back as links
// - when a ref was never given out, Expand drops it
// - when a ref sits inside a code block, leaves it as it is
// - when a ref follows a letter, Expand puts a space before the link
func TestNotesRefs(t *testing.T) {
	message := model.MessageRef{SessionID: "s1", MessageID: "m 1"}
	t.Run("when a message gets a ref twice, gives it the same ref", func(t *testing.T) {
		refs := model.NewNotesRefs()

		assert.Equal(t, "m1", refs.Ref(message))
		assert.Equal(t, "m2", refs.Ref(model.MessageRef{SessionID: "s2", MessageID: "x"}))
		assert.Equal(t, "m1", refs.Ref(message))
	})
	t.Run("when markdown has message links, Shorten writes them as refs and Expand writes them back as links", func(t *testing.T) {
		refs := model.NewNotesRefs()
		markdown := "| **甲** | [m7](" + message.URL() + ") |"

		shortened := refs.Shorten(markdown)

		assert.Equal(t, "| **甲** | [m1] |", shortened)
		assert.Equal(t, "| **甲** | [m1](kowalski://message/s1/m%201) |", refs.Expand(shortened))
	})
	t.Run("when a ref was never given out, Expand drops it", func(t *testing.T) {
		assert.Equal(t, "见 ", model.NewNotesRefs().Expand("见 [m9]"))
	})
	t.Run("when a ref sits inside a code block, leaves it as it is", func(t *testing.T) {
		refs := model.NewNotesRefs()
		refs.Ref(message)

		assert.Equal(t, "```\n[m1]\n```", refs.Expand("```\n[m1]\n```"))
	})
	t.Run("when a ref follows a letter, Expand puts a space before the link", func(t *testing.T) {
		refs := model.NewNotesRefs()
		refs.Ref(message)

		assert.Equal(t, "完成 [m1](kowalski://message/s1/m%201)", refs.Expand("完成[m1]"))
	})
}

// TestTakeKowalskiCallouts covers:
// - when the markdown has a callout with body lines, removes it and returns its text under its section
// - when a callout sits inside a code block, keeps it
// - when other callouts are next to it, keeps them
// - when a callout is empty, drops it without returning it
func TestTakeKowalskiCallouts(t *testing.T) {
	t.Run("when the markdown has a callout with body lines, removes it and returns its text under its section", func(t *testing.T) {
		rest, callouts := model.TakeKowalskiCallouts("# proj\n\n## 值守\n\n> [!Kowalski] 只管 P0\n> 别写 P2\n正文")

		assert.Equal(t, "# proj\n\n## 值守\n\n正文", rest)
		assert.Equal(t, []*model.KowalskiCallout{{Section: "值守", Text: "只管 P0\n别写 P2"}}, callouts)
	})
	t.Run("when a callout sits inside a code block, keeps it", func(t *testing.T) {
		markdown := "```\n> [!kowalski] 示例\n```"

		rest, callouts := model.TakeKowalskiCallouts(markdown)

		assert.Equal(t, markdown, rest)
		assert.Empty(t, callouts)
	})
	t.Run("when other callouts are next to it, keeps them", func(t *testing.T) {
		rest, callouts := model.TakeKowalskiCallouts("> [!warning] 卡住了\n\n> [!kowalski] 删掉\n")

		assert.Equal(t, "> [!warning] 卡住了\n\n", rest)
		assert.Len(t, callouts, 1)
	})
	t.Run("when a callout is empty, drops it without returning it", func(t *testing.T) {
		rest, callouts := model.TakeKowalskiCallouts("正文\n> [!kowalski]\n")

		assert.Equal(t, "正文\n", rest)
		assert.Empty(t, callouts)
	})
}

// TestNotesPlainText covers:
// - when the notes have a diagram and links, keeps the prose without the diagram and the link targets
func TestNotesPlainText(t *testing.T) {
	t.Run("when the notes have a diagram and links, keeps the prose without the diagram and the link targets", func(t *testing.T) {
		text := model.NotesPlainText("# proj\n```mermaid\nflowchart LR\n```\n完成 [m1](kowalski://message/s1/m1)")

		assert.Equal(t, "# proj\n完成 m1", text)
	})
}
