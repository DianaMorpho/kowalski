package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	notesAnswer     = "<notes>\n# proj\n\n目标 [m1]\n\n---\n\n## 笔记规则\n\n### 骨架\n\n- 主线一\n</notes>"
	notesFileHeader = "---\nkowalski_direction_id: 1\ndirection: \"proj\"\n---\n\n"
)

type notesFixture struct {
	messageRepo   *fakeMessageRepo
	directionRepo *fakeDirectionRepo
	commentRepo   *fakeNoteCommentRepo
	asker         *fakeAsker
	store         *fakeNotesStore
	service       *service_impl.DirectionServiceImpl
}

func newNotesFixture(t *testing.T, messages ...*model.Message) *notesFixture {
	t.Helper()
	f := &notesFixture{
		messageRepo:   newFakeMessageRepo(),
		directionRepo: &fakeDirectionRepo{},
		commentRepo:   &fakeNoteCommentRepo{},
		asker:         &fakeAsker{answer: notesAnswer},
		store:         newFakeNotesStore(),
	}
	for _, m := range messages {
		if m.Sender == model.SenderHuman {
			f.messageRepo.humanMessages = append(f.messageRepo.humanMessages, &model.HumanMessage{Message: *m})
		} else {
			f.messageRepo.sessionMessages = append(f.messageRepo.sessionMessages, &model.SessionMessage{Message: *m})
		}
	}
	f.messageRepo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Title: "title one"}
	f.service = &service_impl.DirectionServiceImpl{
		DirectionRepo:   f.directionRepo,
		MessageRepo:     f.messageRepo,
		NoteCommentRepo: f.commentRepo,
		Asker:           f.asker,
		NotesStore:      f.store,
	}
	addNotesDirection(t, f, "proj", "s1", "s2")
	return f
}

func addNotesDirection(t *testing.T, f *notesFixture, name string, sessionIDs ...string) {
	t.Helper()
	direction, err := model.NewDirection(name, "")
	require.NoError(t, err)
	direction.Assign(sessionIDs...)
	require.NoError(t, f.directionRepo.Create(context.Background(), direction))
}

func addNotesFile(f *notesFixture, body string) {
	f.directionRepo.stored[0].NotesFile = "proj"
	f.store.fileMap["proj"] = notesFileHeader + body
}

func storedDirection(t *testing.T, f *notesFixture, name string) *model.Direction {
	t.Helper()
	direction, err := f.directionRepo.GetByName(context.Background(), name)
	require.NoError(t, err)
	return direction
}

func lastWrite(t *testing.T, f *notesFixture) *model.NoteFile {
	t.Helper()
	require.NotEmpty(t, f.store.writes)
	return f.store.writes[len(f.store.writes)-1]
}

func newHumanMessage(sessionID, id string, second int, text string) *model.Message {
	return &model.Message{SessionID: sessionID, ID: id, Sender: model.SenderHuman, At: time.Unix(int64(second), 0), Text: text}
}

func newNotesSessionMessage(sessionID, id string, second int, text string) *model.Message {
	return &model.Message{SessionID: sessionID, ID: id, Sender: model.SenderSession, At: time.Unix(int64(second), 0), Text: text}
}

// TestDirectionServiceImplUpdateNotes covers:
// - when the direction does not exist, returns ErrNotFound
// - when there are no new messages, makes no call and writes nothing
// - when there are no new messages but an open comment, asks the model to answer it, resolves it and keeps the covered time
// - when there are no new messages but the file has a `> [!kowalski]` callout, asks the model to answer it and leaves it out of the file
// - when the direction has no notes file, names one after the direction, writes the answer with frontmatter and message links, and stores the covered time
// - when the direction has open tasks Kowalski handed to bots, sends them to the model as work in progress, without the closed ones
// - when another direction already has the slug of the name, adds the direction id to the slug
// - when the notes file ends with the user's rules, sends them apart from the notes and keeps them even if the answer writes rules of its own
// - when the user edited the file by hand, sends the diff to the model as edits to keep
// - when the file has `> [!kowalski]` callouts, stores each as an open comment once, sends them to the model and leaves them out of the file
// - when the model replies to a comment, resolves the comment with the reply
// - when a comment quotes words with the words around them, sends those words to the model as before and after
// - when the user deletes a comment while the model writes, writes the notes and resolves the other comments
// - when the model answers a comment as a lasting rule, adds the comment's words to the user's rules in the file
// - when the user changes the file while the model writes, writes again from the changed file
// - when the model fails, keeps the covered time and writes nothing
// - when more messages wait than one write takes, writes again until they are all in
// - when the notes are written, rewrites INDEX.md with a wikilink to them
func TestDirectionServiceImplUpdateNotes(t *testing.T) {
	ctx := context.Background()
	t.Run("when the direction does not exist, returns ErrNotFound", func(t *testing.T) {
		f := newNotesFixture(t)

		_, err := f.service.UpdateNotes(ctx, "missing")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when there are no new messages, makes no call and writes nothing", func(t *testing.T) {
		f := newNotesFixture(t)

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.False(t, update.Written)
		assert.Empty(t, f.asker.prompts)
		assert.Empty(t, f.store.writes)
	})
	t.Run("when there are no new messages but an open comment, asks the model to answer it, resolves it and keeps the covered time", func(t *testing.T) {
		f := newNotesFixture(t)
		addNotesFile(f, "# proj\n\n旧内容")
		covered := model.MessagePosition{At: time.Unix(50, 0), SessionID: "s1", MessageID: "m9"}
		f.directionRepo.stored[0].NotesCoveredUntil = covered
		_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, "删掉旧告警")
		require.NoError(t, err)
		f.asker.answer = notesAnswer + `<replies><reply comment="c1">已删掉</reply></replies>`

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.True(t, update.Written)
		assert.Equal(t, 0, update.Items)
		assert.Equal(t, 1, update.RepliedComments)
		assert.Contains(t, f.asker.prompt, "删掉旧告警")
		assert.Contains(t, f.asker.prompt, "No new items this round: handle every comment")
		assert.Equal(t, model.NoteCommentResolved, f.commentRepo.stored[0].Status)
		assert.Equal(t, []string{"Answer the comments on the notes of proj"}, f.store.messages)
		assert.True(t, lastWrite(t, f).CoveredUntil.Equal(time.Unix(50, 0)))
		assert.Equal(t, covered, storedDirection(t, f, "proj").NotesCoveredUntil)
	})
	t.Run("when there are no new messages but the file has a `> [!kowalski]` callout, asks the model to answer it and leaves it out of the file", func(t *testing.T) {
		f := newNotesFixture(t)
		addNotesFile(f, "# proj\n\n## 值守\n\n> [!kowalski] 值守只管 P0\n\n正文")

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.True(t, update.Written)
		require.Len(t, f.commentRepo.stored, 1)
		assert.Contains(t, f.asker.prompt, `<comment id="c1" source="obsidian" about="值守">`)
		assert.NotContains(t, lastWrite(t, f).Body, "[!kowalski]")
	})
	t.Run("when the direction has no notes file, names one after the direction, writes the answer with frontmatter and message links, and stores the covered time", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.True(t, update.Written)
		assert.Equal(t, 1, update.Items)
		assert.Equal(t, "/vault/directions/proj.md", update.NotesPath)
		stored := storedDirection(t, f, "proj")
		assert.Equal(t, "proj", stored.NotesFile)
		assert.Equal(t, time.Unix(10, 0), stored.NotesCoveredUntil.At)
		file := model.ParseNoteFile(f.store.fileMap["proj"])
		assert.Equal(t, stored.ID, file.DirectionID)
		assert.Equal(t, "proj", file.Direction)
		assert.True(t, file.CoveredUntil.Equal(time.Unix(10, 0)))
		assert.Contains(t, file.Body, "目标 [m1](kowalski://message/s1/m1)")
		assert.Contains(t, file.Body, "### 骨架\n\n- 主线一")
		assert.Contains(t, f.asker.prompt, `in session "title one", [m1]:`+"\n做完了")
		assert.Equal(t, []llm.CallScope{{DirectionID: stored.ID}}, f.asker.scopes, "the call is about the direction")
	})
	t.Run("when the direction has open tasks Kowalski handed to bots, sends them to the model as work in progress, without the closed ones", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		threads := &fakeManagedThreadRepo{}
		created := time.Date(2026, 12, 14, 8, 0, 0, 0, time.Local)
		for _, task := range []*model.ManagedThread{
			{DirectionID: f.directionRepo.stored[0].ID, ThreadRootID: "om_1", TaskTitle: "补单测", WorkerBotName: "Claude", Status: model.ManagedThreadWaitingUser, CreatedAt: created},
			{DirectionID: f.directionRepo.stored[0].ID, ThreadRootID: "om_2", TaskTitle: "旧任务", WorkerBotName: "Codex", Status: model.ManagedThreadClosed, CreatedAt: created},
		} {
			require.NoError(t, threads.Create(ctx, task))
		}
		f.service.ManagedThreadRepo = threads

		_, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "<managed-tasks>\n- #1 补单测 (bot Claude, waiting_user since 2026-12-14)\n</managed-tasks>")
		assert.NotContains(t, f.asker.prompt, "旧任务")
	})
	t.Run("when another direction already has the slug of the name, adds the direction id to the slug", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s3", "m1", 10, "做完了"))
		f.directionRepo.stored[0].NotesFile = "other"
		f.store.fileMap["other-dir"] = notesFileHeader + "# other"
		addNotesDirection(t, f, "Other Dir", "s3")

		_, err := f.service.UpdateNotes(ctx, "Other Dir")

		require.NoError(t, err)
		assert.Equal(t, "other-dir-2", storedDirection(t, f, "Other Dir").NotesFile)
	})
	t.Run("when the notes file ends with the user's rules, sends them apart from the notes and keeps them even if the answer writes rules of its own", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		addNotesFile(f, "# proj\n\n旧内容\n\n---\n\n## 笔记规则\n\n### 骨架\n\n- 旧主线\n\n### 写法\n\n- 只写结论")
		f.asker.answer = "<notes>\n# proj\n\n新内容\n\n## 笔记规则\n\n### 骨架\n\n- 新主线\n\n### 写法\n\n- 模型自己写的\n</notes>"

		_, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "<rules>\n- 只写结论\n</rules>")
		assert.Contains(t, f.asker.prompt, "<skeleton>\n- 旧主线\n</skeleton>")
		assert.Contains(t, f.asker.prompt, "<notes>\n# proj\n\n旧内容\n</notes>")
		body := lastWrite(t, f).Body
		assert.Contains(t, body, "- 新主线")
		assert.Contains(t, body, "### 写法\n\n- 只写结论")
		assert.NotContains(t, body, "模型自己写的")
	})
	t.Run("when the user edited the file by hand, sends the diff to the model as edits to keep", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		addNotesFile(f, "# proj\n\n用户改的")
		f.store.diffMap["proj"] = "-旧的\n+用户改的"

		_, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, "<manual-edits>\n-旧的\n+用户改的\n</manual-edits>")
	})
	t.Run("when the file has `> [!kowalski]` callouts, stores each as an open comment once, sends them to the model and leaves them out of the file", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		addNotesFile(f, "# proj\n\n## 值守\n\n> [!kowalski] 值守只管 P0\n> 别写 P2\n\n正文")
		f.asker.err = errors.New("model down")
		_, err := f.service.UpdateNotes(ctx, "proj")
		require.Error(t, err)
		f.asker.err = nil

		_, err = f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		require.Len(t, f.commentRepo.stored, 1)
		comment := f.commentRepo.stored[0]
		assert.Equal(t, model.NoteCommentFromObsidian, comment.Source)
		assert.Equal(t, "值守", comment.Quote)
		assert.Equal(t, "值守只管 P0\n别写 P2", comment.Body)
		assert.Contains(t, f.asker.prompt, `<comment id="c1" source="obsidian" about="值守">`+"\n值守只管 P0\n别写 P2\n</comment>")
		assert.NotContains(t, f.asker.prompt, "> [!kowalski] 值守只管 P0")
		assert.NotContains(t, lastWrite(t, f).Body, "[!kowalski]")
	})
	t.Run("when the model replies to a comment, resolves the comment with the reply", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromCLI, model.NoteQuote{}, "删掉旧告警")
		require.NoError(t, err)
		f.asker.answer = notesAnswer + `<replies><reply comment="c1">已删掉 [m1]</reply><reply comment="c9">不存在</reply></replies>`

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Equal(t, 1, update.RepliedComments)
		assert.Equal(t, model.NoteCommentResolved, f.commentRepo.stored[0].Status)
		assert.Equal(t, "已删掉 [m1](kowalski://message/s1/m1)", f.commentRepo.stored[0].Reply)
	})
	t.Run("when a comment quotes words with the words around them, sends those words to the model as before and after", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{Text: "告警", Prefix: "第二条", Suffix: "要删"}, "改")
		require.NoError(t, err)
		_, err = f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromCLI, model.NoteQuote{Text: "值守"}, "删掉")
		require.NoError(t, err)

		_, err = f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Contains(t, f.asker.prompt, `<comment id="c1" source="dashboard" about="告警" before="第二条" after="要删">`)
		assert.Contains(t, f.asker.prompt, `<comment id="c2" source="cli" about="值守">`)
	})
	t.Run("when the user deletes a comment while the model writes, writes the notes and resolves the other comments", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		for _, body := range []string{"删掉旧告警", "写错了"} {
			_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, body)
			require.NoError(t, err)
		}
		f.asker.reply = func(string) string {
			require.NoError(t, f.service.DeleteNoteComment(ctx, 2))
			return notesAnswer + `<replies><reply comment="c1">已删</reply><reply comment="c2">好</reply></replies>`
		}

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.True(t, update.Written)
		assert.Equal(t, 1, update.RepliedComments)
		require.Len(t, f.commentRepo.stored, 1)
		assert.Equal(t, model.NoteCommentResolved, f.commentRepo.stored[0].Status)
	})
	t.Run("when the model answers a comment as a lasting rule, adds the comment's words to the user's rules in the file", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromCLI, model.NoteQuote{}, "以后只写结论")
		require.NoError(t, err)
		f.asker.answer = notesAnswer + `<replies><reply comment="c1" rule="true">记下了</reply></replies>`

		_, err = f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Contains(t, lastWrite(t, f).Body, "### 写法\n\n- 以后只写结论")
		assert.Equal(t, model.NoteCommentResolved, f.commentRepo.stored[0].Status)
	})
	t.Run("when the user changes the file while the model writes, writes again from the changed file", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		addNotesFile(f, "# proj\n\n旧内容")
		f.store.beforeWrite = func(slug string) {
			f.store.fileMap[slug] = notesFileHeader + "# proj\n\n用户刚改的"
			f.store.beforeWrite = nil
		}

		_, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		require.Len(t, f.asker.prompts, 2)
		assert.Contains(t, f.asker.prompts[1], "用户刚改的")
		assert.Len(t, f.store.writes, 1)
	})
	t.Run("when the model fails, keeps the covered time and writes nothing", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))
		f.asker.err = errors.New("model down")

		_, err := f.service.UpdateNotes(ctx, "proj")

		require.Error(t, err)
		assert.True(t, storedDirection(t, f, "proj").NotesCoveredUntil.At.IsZero())
		assert.Empty(t, f.store.writes)
	})
	t.Run("when more messages wait than one write takes, writes again until they are all in", func(t *testing.T) {
		var messages []*model.Message
		for i := range 61 {
			messages = append(messages, newNotesSessionMessage("s1", fmt.Sprintf("m%02d", i), 10+i, "进展"))
		}
		f := newNotesFixture(t, messages...)

		update, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Equal(t, 61, update.Items)
		assert.Len(t, f.store.writes, 2)
		assert.Equal(t, time.Unix(70, 0), storedDirection(t, f, "proj").NotesCoveredUntil.At)
	})
	t.Run("when the notes are written, rewrites INDEX.md with a wikilink to them", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "做完了"))

		_, err := f.service.UpdateNotes(ctx, "proj")

		require.NoError(t, err)
		assert.Contains(t, f.store.index, "[[directions/proj|proj]]")
	})
}

// TestDirectionServiceImplUpdateAllNotes covers:
// - when one direction fails, keeps its error on its update and still updates the others
func TestDirectionServiceImplUpdateAllNotes(t *testing.T) {
	t.Run("when one direction fails, keeps its error on its update and still updates the others", func(t *testing.T) {
		f := newNotesFixture(t, newNotesSessionMessage("s1", "m1", 10, "坏的"), newNotesSessionMessage("s3", "m2", 11, "好的"))
		addNotesDirection(t, f, "ok", "s3")
		f.asker.reply = func(prompt string) string {
			if strings.Contains(prompt, "坏的") {
				return "no notes here"
			}
			return notesAnswer
		}

		updates, err := f.service.UpdateAllNotes(context.Background())

		require.NoError(t, err)
		require.Len(t, updates, 2)
		assert.ErrorIs(t, updates[0].Err, model.ErrEmptyNotes)
		assert.True(t, updates[1].Written)
	})
}

// TestDirectionServiceImplCompactNotes covers:
// - when the direction has no notes file, returns ErrNotFound
// - when the direction has notes, asks for compaction without new items and writes the answer
func TestDirectionServiceImplCompactNotes(t *testing.T) {
	ctx := context.Background()
	t.Run("when the direction has no notes file, returns ErrNotFound", func(t *testing.T) {
		f := newNotesFixture(t)

		_, err := f.service.CompactNotes(ctx, "proj")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when the direction has notes, asks for compaction without new items and writes the answer", func(t *testing.T) {
		f := newNotesFixture(t)
		addNotesFile(f, "# proj\n\n很长的旧内容")

		update, err := f.service.CompactNotes(ctx, "proj")

		require.NoError(t, err)
		assert.True(t, update.Written)
		assert.Contains(t, f.asker.prompt, "Compaction required this round")
		assert.Contains(t, f.asker.prompt, "No new items this round")
		assert.Equal(t, []string{"Compact the notes of proj"}, f.store.messages)
	})
}

// TestDirectionServiceImplNotes covers:
// - when the direction has no notes file, returns no file and its open comments
// - when the direction has a notes file, returns it
func TestDirectionServiceImplNotes(t *testing.T) {
	ctx := context.Background()
	t.Run("when the direction has no notes file, returns no file and its open comments", func(t *testing.T) {
		f := newNotesFixture(t)
		_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromCLI, model.NoteQuote{}, "改一下")
		require.NoError(t, err)

		snapshot, err := f.service.Notes(ctx, "proj")

		require.NoError(t, err)
		assert.Nil(t, snapshot.File)
		assert.Len(t, snapshot.OpenComments, 1)
	})
	t.Run("when the direction has a notes file, returns it", func(t *testing.T) {
		f := newNotesFixture(t)
		addNotesFile(f, "# proj\n\n内容")

		snapshot, err := f.service.Notes(ctx, "proj")

		require.NoError(t, err)
		assert.Equal(t, "/vault/directions/proj.md", snapshot.Path)
		assert.Equal(t, "# proj\n\n内容", strings.TrimSpace(snapshot.File.Body))
	})
}

// TestDirectionServiceImplImportNotes covers:
// - when the markdown is empty after its frontmatter, returns ErrEmptyNotes
// - when the direction has no notes file, writes the markdown without its old frontmatter and keeps how far the notes cover
func TestDirectionServiceImplImportNotes(t *testing.T) {
	ctx := context.Background()
	t.Run("when the markdown is empty after its frontmatter, returns ErrEmptyNotes", func(t *testing.T) {
		f := newNotesFixture(t)

		_, err := f.service.ImportNotes(ctx, "proj", "---\ntitle: x\n---\n\n")

		assert.ErrorIs(t, err, model.ErrEmptyNotes)
	})
	t.Run("when the direction has no notes file, writes the markdown without its old frontmatter and keeps how far the notes cover", func(t *testing.T) {
		f := newNotesFixture(t)
		f.directionRepo.stored[0].NotesCoveredUntil = model.MessagePosition{At: time.Unix(50, 0), SessionID: "s1", MessageID: "m9"}

		snapshot, err := f.service.ImportNotes(ctx, "proj", "---\ntitle: old\n---\n# proj\n\n导入的")

		require.NoError(t, err)
		assert.Equal(t, "proj", storedDirection(t, f, "proj").NotesFile)
		assert.Equal(t, "# proj\n\n导入的", strings.TrimSpace(snapshot.File.Body))
		assert.True(t, snapshot.File.CoveredUntil.Equal(time.Unix(50, 0)))
		assert.NotContains(t, f.store.fileMap["proj"], "title: old")
	})
}

// TestDirectionServiceImplNoteComments covers:
// - when the comment is empty, returns ErrEmptyComment
// - when a comment is resolved, lists it only with the resolved ones
// - when the comment does not exist, resolving returns ErrNotFound
// - when an open comment is edited, stores the trimmed body
// - when an open comment is deleted, lists it no more
// - when the comment is resolved, editing or deleting returns ErrCommentResolved and keeps it
// - when the comment does not exist, editing or deleting returns ErrNotFound
// - when the edited body is blank, returns ErrEmptyComment and keeps the body
func TestDirectionServiceImplNoteComments(t *testing.T) {
	ctx := context.Background()
	t.Run("when the comment is empty, returns ErrEmptyComment", func(t *testing.T) {
		f := newNotesFixture(t)

		_, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromCLI, model.NoteQuote{}, "  ")

		assert.ErrorIs(t, err, model.ErrEmptyComment)
	})
	t.Run("when a comment is resolved, lists it only with the resolved ones", func(t *testing.T) {
		f := newNotesFixture(t)
		comment, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromCLI, model.NoteQuote{Text: "值守"}, "改一下")
		require.NoError(t, err)

		resolved, err := f.service.ResolveNoteComment(ctx, comment.ID, "不改了")
		require.NoError(t, err)
		open, err := f.service.ListNoteComments(ctx, "proj", false)
		require.NoError(t, err)
		all, err := f.service.ListNoteComments(ctx, "proj", true)
		require.NoError(t, err)

		assert.Equal(t, "不改了", resolved.Reply)
		assert.Empty(t, open)
		assert.Len(t, all, 1)
	})
	t.Run("when the comment does not exist, resolving returns ErrNotFound", func(t *testing.T) {
		f := newNotesFixture(t)

		_, err := f.service.ResolveNoteComment(ctx, 42, "")

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when an open comment is edited, stores the trimmed body", func(t *testing.T) {
		f := newNotesFixture(t)
		comment, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{Text: "值守"}, "改一下")
		require.NoError(t, err)

		edited, err := f.service.EditNoteComment(ctx, comment.ID, " 只列 P0 ")

		require.NoError(t, err)
		assert.Equal(t, "只列 P0", edited.Body)
		assert.Equal(t, "值守", edited.Quote)
		assert.Equal(t, "只列 P0", f.commentRepo.stored[0].Body)
	})
	t.Run("when an open comment is deleted, lists it no more", func(t *testing.T) {
		f := newNotesFixture(t)
		comment, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, "写错了")
		require.NoError(t, err)

		require.NoError(t, f.service.DeleteNoteComment(ctx, comment.ID))

		all, err := f.service.ListNoteComments(ctx, "proj", true)
		require.NoError(t, err)
		assert.Empty(t, all)
	})
	t.Run("when the comment is resolved, editing or deleting returns ErrCommentResolved and keeps it", func(t *testing.T) {
		f := newNotesFixture(t)
		comment, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, "改一下")
		require.NoError(t, err)
		_, err = f.service.ResolveNoteComment(ctx, comment.ID, "改好了")
		require.NoError(t, err)

		_, editErr := f.service.EditNoteComment(ctx, comment.ID, "别的")
		deleteErr := f.service.DeleteNoteComment(ctx, comment.ID)

		assert.ErrorIs(t, editErr, model.ErrCommentResolved)
		assert.ErrorIs(t, deleteErr, model.ErrCommentResolved)
		require.Len(t, f.commentRepo.stored, 1)
		assert.Equal(t, "改一下", f.commentRepo.stored[0].Body)
	})
	t.Run("when the comment does not exist, editing or deleting returns ErrNotFound", func(t *testing.T) {
		f := newNotesFixture(t)

		_, editErr := f.service.EditNoteComment(ctx, 42, "改")
		deleteErr := f.service.DeleteNoteComment(ctx, 42)

		assert.ErrorIs(t, editErr, model.ErrNotFound)
		assert.ErrorIs(t, deleteErr, model.ErrNotFound)
	})
	t.Run("when the edited body is blank, returns ErrEmptyComment and keeps the body", func(t *testing.T) {
		f := newNotesFixture(t)
		comment, err := f.service.AddNoteComment(ctx, "proj", model.NoteCommentFromDashboard, model.NoteQuote{}, "改一下")
		require.NoError(t, err)

		_, err = f.service.EditNoteComment(ctx, comment.ID, " ")

		assert.ErrorIs(t, err, model.ErrEmptyComment)
		assert.Equal(t, "改一下", f.commentRepo.stored[0].Body)
	})
}

// TestDirectionServiceImplRemoveArchivesNotes covers:
// - when a direction with notes is removed, archives its notes file
func TestDirectionServiceImplRemoveArchivesNotes(t *testing.T) {
	t.Run("when a direction with notes is removed, archives its notes file", func(t *testing.T) {
		f := newNotesFixture(t)
		addNotesFile(f, "# proj")

		require.NoError(t, f.service.Remove(context.Background(), "proj"))

		assert.Equal(t, []string{"proj"}, f.store.archived)
	})
}
