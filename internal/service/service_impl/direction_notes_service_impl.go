package service_impl

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const notesWriteTries = 2

//go:embed direction_notes_prompt.md
var directionNotesInstruction string

func (impl *DirectionServiceImpl) UpdateNotes(ctx context.Context, name string) (*model.NotesUpdate, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	update, err := impl.updateNotes(ctx, direction)
	if err != nil {
		return nil, err
	}
	return update, impl.writeIndex(ctx)
}

func (impl *DirectionServiceImpl) UpdateAllNotes(ctx context.Context) ([]*model.NotesUpdate, error) {
	directions, err := impl.List(ctx)
	if err != nil {
		return nil, err
	}
	updates := make([]*model.NotesUpdate, 0, len(directions))
	for _, direction := range directions {
		if err := ctx.Err(); err != nil {
			return updates, err
		}
		update, err := impl.updateNotes(ctx, direction)
		if err != nil {
			update = &model.NotesUpdate{DirectionName: direction.Name, NotesPath: impl.notesPath(direction), Err: err}
		}
		updates = append(updates, update)
	}
	return updates, impl.writeIndex(ctx)
}

func (impl *DirectionServiceImpl) CompactNotes(ctx context.Context, name string) (*model.NotesUpdate, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if direction.NotesFile == "" {
		return nil, fmt.Errorf("notes of direction %q: %w", name, model.ErrNotFound)
	}
	replied, err := impl.writeNotesWithRetry(ctx, direction, nil, direction.NotesCoveredUntil, true)
	if err != nil {
		return nil, fmt.Errorf("compact notes of direction %q: %w", direction.Name, err)
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, direction.Name))
	return &model.NotesUpdate{DirectionName: direction.Name, Written: true, NotesPath: impl.notesPath(direction), RepliedComments: replied}, nil
}

func (impl *DirectionServiceImpl) Notes(ctx context.Context, name string) (*model.NotesSnapshot, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	return impl.snapshot(ctx, direction)
}

func (impl *DirectionServiceImpl) snapshot(ctx context.Context, direction *model.Direction) (*model.NotesSnapshot, error) {
	comments, err := impl.NoteCommentRepo.ListOpen(ctx, direction.ID)
	if err != nil {
		return nil, err
	}
	snapshot := &model.NotesSnapshot{
		Direction:    direction,
		Path:         impl.notesPath(direction),
		ObsidianURL:  model.ObsidianNoteURL(impl.ObsidianVault, direction.NotesFile),
		OpenComments: comments,
	}
	if direction.NotesFile == "" {
		return snapshot, nil
	}
	snapshot.File, err = impl.NotesStore.Read(ctx, direction.NotesFile)
	if errors.Is(err, model.ErrNotFound) {
		return snapshot, nil
	}
	return snapshot, err
}

// ImportNotes makes the markdown the notes of the direction, keeping how far the notes cover, so notes written
// elsewhere carry on from where they stopped.
func (impl *DirectionServiceImpl) ImportNotes(ctx context.Context, name, markdown string) (*model.NotesSnapshot, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	body := strings.TrimSpace(model.StripFrontmatter(markdown))
	if body == "" {
		return nil, model.ErrEmptyNotes
	}
	current, err := impl.readNoteFile(ctx, direction)
	if err != nil {
		return nil, err
	}
	file := newNoteFile(direction, current, body, direction.NotesCoveredUntil)
	if err := impl.NotesStore.Write(ctx, direction.NotesFile, file, "Import the notes of "+direction.Name); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, direction.Name))
	if err := impl.writeIndex(ctx); err != nil {
		return nil, err
	}
	return impl.snapshot(ctx, direction)
}

func (impl *DirectionServiceImpl) NotesHistory(ctx context.Context, name string, limit int) ([]*model.NoteCommit, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if direction.NotesFile == "" {
		return []*model.NoteCommit{}, nil
	}
	return impl.NotesStore.ListHistory(ctx, direction.NotesFile, limit)
}

func (impl *DirectionServiceImpl) NotesDiff(ctx context.Context, name, commitHash string) (string, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return "", err
	}
	if direction.NotesFile == "" {
		return "", fmt.Errorf("notes of direction %q: %w", name, model.ErrNotFound)
	}
	return impl.NotesStore.ShowDiff(ctx, direction.NotesFile, commitHash)
}

func (impl *DirectionServiceImpl) AddNoteComment(ctx context.Context, name string, source model.NoteCommentSource, quote model.NoteQuote, body string) (*model.NoteComment, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	comment, err := model.NewNoteComment(direction.ID, source, quote, body)
	if err != nil {
		return nil, err
	}
	if err := impl.NoteCommentRepo.Create(ctx, comment); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, direction.Name))
	return comment, nil
}

func (impl *DirectionServiceImpl) EditNoteComment(ctx context.Context, id int64, body string) (*model.NoteComment, error) {
	comment, err := impl.NoteCommentRepo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := comment.Edit(body); err != nil {
		return nil, err
	}
	if err := impl.NoteCommentRepo.UpdateOpenBody(ctx, comment); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, ""))
	return comment, nil
}

func (impl *DirectionServiceImpl) DeleteNoteComment(ctx context.Context, id int64) error {
	if err := impl.NoteCommentRepo.DeleteOpen(ctx, id); err != nil {
		return err
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, ""))
	return nil
}

func (impl *DirectionServiceImpl) ListNoteComments(ctx context.Context, name string, withResolved bool) ([]*model.NoteComment, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if withResolved {
		return impl.NoteCommentRepo.List(ctx, direction.ID)
	}
	return impl.NoteCommentRepo.ListOpen(ctx, direction.ID)
}

func (impl *DirectionServiceImpl) ResolveNoteComment(ctx context.Context, id int64, reply string) (*model.NoteComment, error) {
	comment, err := impl.NoteCommentRepo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	comment.Resolve(reply)
	if err := impl.NoteCommentRepo.Update(ctx, comment); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, ""))
	return comment, nil
}

func (impl *DirectionServiceImpl) updateNotes(ctx context.Context, direction *model.Direction) (*model.NotesUpdate, error) {
	update := &model.NotesUpdate{DirectionName: direction.Name, NotesPath: impl.notesPath(direction)}
	for {
		query := direction.NotesMessageQuery()
		messages, err := impl.MessageRepo.ListNotesMessages(ctx, query)
		if err != nil {
			return nil, err
		}
		if len(messages) == 0 {
			if update.Written {
				return update, nil
			}
			return impl.answerComments(ctx, direction, update)
		}
		items, err := impl.buildNotesItems(ctx, messages)
		if err != nil {
			return nil, err
		}
		replied, err := impl.writeNotesWithRetry(ctx, direction, items, direction.NotesCoverageAfter(messages), false)
		if err != nil {
			return nil, fmt.Errorf("update notes of direction %q: %w", direction.Name, err)
		}
		direction.RecordNotesWritten(messages)
		if err := impl.DirectionRepo.UpdateNotesState(ctx, direction); err != nil {
			return nil, err
		}
		update.Items += len(messages)
		update.Written = true
		update.NotesPath = impl.notesPath(direction)
		update.RepliedComments += replied
		publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, direction.Name))
		if len(messages) < query.Limit {
			return update, nil
		}
	}
}

// answerComments writes the notes without new messages when the user left comments on them, in Kowalski's store or
// as `> [!kowalski]` callouts in the file.
func (impl *DirectionServiceImpl) answerComments(ctx context.Context, direction *model.Direction, update *model.NotesUpdate) (*model.NotesUpdate, error) {
	found, err := impl.hasComments(ctx, direction)
	if err != nil || !found {
		return update, err
	}
	replied, err := impl.writeNotesWithRetry(ctx, direction, nil, direction.NotesCoveredUntil, false)
	if err != nil {
		return nil, fmt.Errorf("answer the comments on the notes of direction %q: %w", direction.Name, err)
	}
	update.Written = true
	update.NotesPath = impl.notesPath(direction)
	update.RepliedComments = replied
	publish(impl.Events, model.NewDirectionEvent(model.EventNotesUpdated, direction.Name))
	return update, nil
}

func (impl *DirectionServiceImpl) hasComments(ctx context.Context, direction *model.Direction) (bool, error) {
	comments, err := impl.NoteCommentRepo.ListOpen(ctx, direction.ID)
	if err != nil || len(comments) > 0 {
		return len(comments) > 0, err
	}
	if direction.NotesFile == "" {
		return false, nil
	}
	file, err := impl.NotesStore.Read(ctx, direction.NotesFile)
	if errors.Is(err, model.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, callouts := model.TakeKowalskiCallouts(file.Body)
	return len(callouts) > 0, nil
}

// writeNotesWithRetry writes the notes again from the new file when the user changed it while the model was writing.
func (impl *DirectionServiceImpl) writeNotesWithRetry(ctx context.Context, direction *model.Direction, items []*model.NotesItem, coveredUntil model.MessagePosition, forceCompact bool) (int, error) {
	for try := 1; ; try++ {
		replied, err := impl.writeNotes(ctx, direction, items, coveredUntil, forceCompact)
		if errors.Is(err, model.ErrNoteChanged) && try < notesWriteTries {
			continue
		}
		return replied, err
	}
}

// writeNotes turns the `> [!kowalski]` callouts of the file into comments, asks the model for the notes with the new
// items, the open comments and the user's own edits, writes the file and resolves the comments the model answered.
// The file says the notes cover the messages up to coveredUntil. It returns how many comments it resolved.
func (impl *DirectionServiceImpl) writeNotes(ctx context.Context, direction *model.Direction, items []*model.NotesItem, coveredUntil model.MessagePosition, forceCompact bool) (int, error) {
	current, err := impl.readNoteFile(ctx, direction)
	if err != nil {
		return 0, err
	}
	body, callouts := model.TakeKowalskiCallouts(current.Body)
	comments, err := impl.addCalloutComments(ctx, direction, callouts)
	if err != nil {
		return 0, err
	}
	manualDiff := ""
	if current.Revision != "" {
		if manualDiff, err = impl.NotesStore.ManualDiff(ctx, direction.NotesFile); err != nil {
			return 0, err
		}
	}
	tasks, err := impl.openTasks(ctx, direction)
	if err != nil {
		return 0, err
	}
	prompt := &notesPrompt{
		DirectionName: direction.Name,
		Tasks:         tasks,
		Today:         time.Now(),
		Current:       model.ParseDirectionNotes(body),
		ManualDiff:    manualDiff,
		Comments:      comments,
		Items:         items,
		Refs:          model.NewNotesRefs(),
		ForceCompact:  forceCompact,
	}
	text, err := impl.Asker.AskText(llm.WithCallScope(ctx, llm.CallScope{DirectionID: direction.ID}), prompt.Render())
	if err != nil {
		return 0, err
	}
	answer, err := model.ParseNotesAnswer(text)
	if err != nil {
		return 0, err
	}
	revised := prompt.Current.Revise(answer.Notes)
	addCommentRules(revised, comments, answer.Answers)
	revisedBody, _ := model.TakeKowalskiCallouts(prompt.Refs.Expand(revised.Markdown()))
	file := newNoteFile(direction, current, revisedBody, coveredUntil)
	message := fmt.Sprintf("Update the notes of %s with %d messages", direction.Name, len(items))
	switch {
	case forceCompact:
		message = "Compact the notes of " + direction.Name
	case len(items) == 0:
		message = "Answer the comments on the notes of " + direction.Name
	}
	if err := impl.NotesStore.Write(ctx, direction.NotesFile, file, message); err != nil {
		return 0, err
	}
	return impl.resolveAnsweredComments(ctx, comments, answer.Answers, prompt.Refs)
}

// openTasks are the tasks of the direction that are not closed, which the notes tell from finished work.
func (impl *DirectionServiceImpl) openTasks(ctx context.Context, direction *model.Direction) ([]*model.ManagedThread, error) {
	if impl.ManagedThreadRepo == nil {
		return nil, nil
	}
	return impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{DirectionID: direction.ID, Statuses: model.OpenManagedThreadStatuses()})
}

// readNoteFile gives the direction its notes file the first time and returns the file, empty when it does not exist yet.
func (impl *DirectionServiceImpl) readNoteFile(ctx context.Context, direction *model.Direction) (*model.NoteFile, error) {
	if direction.NotesFile == "" {
		slug, err := impl.freeNotesSlug(ctx, direction)
		if err != nil {
			return nil, err
		}
		direction.AssignNotesFile(slug)
		if err := impl.DirectionRepo.UpdateNotesState(ctx, direction); err != nil {
			return nil, err
		}
	}
	file, err := impl.NotesStore.Read(ctx, direction.NotesFile)
	if errors.Is(err, model.ErrNotFound) {
		return &model.NoteFile{}, nil
	}
	return file, err
}

// freeNotesSlug returns the slug of the direction's name, with the direction's id added when another direction or
// a file already has it.
func (impl *DirectionServiceImpl) freeNotesSlug(ctx context.Context, direction *model.Direction) (string, error) {
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return "", err
	}
	slug := model.NotesSlug(direction.Name)
	_, takenByOther := xslices.Find(directions, func(d *model.Direction) bool { return d.ID != direction.ID && d.NotesFile == slug })
	if takenByOther || impl.NotesStore.Exists(slug) {
		slug = fmt.Sprintf("%s-%d", slug, direction.ID)
	}
	return slug, nil
}

func newNoteFile(direction *model.Direction, current *model.NoteFile, body string, coveredUntil model.MessagePosition) *model.NoteFile {
	return &model.NoteFile{
		DirectionID:      direction.ID,
		Direction:        direction.Name,
		UpdatedAt:        time.Now(),
		CoveredUntil:     coveredUntil.At,
		ExtraFrontmatter: current.ExtraFrontmatter,
		Body:             body,
		Revision:         current.Revision,
	}
}

// addCalloutComments stores each callout as an open comment, once, and returns every open comment on the direction.
func (impl *DirectionServiceImpl) addCalloutComments(ctx context.Context, direction *model.Direction, callouts []*model.KowalskiCallout) ([]*model.NoteComment, error) {
	comments, err := impl.NoteCommentRepo.ListOpen(ctx, direction.ID)
	if err != nil {
		return nil, err
	}
	for _, callout := range callouts {
		comment, err := model.NewCalloutComment(direction.ID, callout)
		if err != nil {
			continue
		}
		if _, found := xslices.Find(comments, comment.SameAs); found {
			continue
		}
		if err := impl.NoteCommentRepo.Create(ctx, comment); err != nil {
			return nil, err
		}
		comments = append(comments, comment)
	}
	return comments, nil
}

// addCommentRules adds to the user's rules each open comment the model answered as a lasting writing rule.
func addCommentRules(notes *model.DirectionNotes, comments []*model.NoteComment, answers []*model.CommentAnswer) {
	commentMap := xslices.ToMap(comments, func(comment *model.NoteComment) (string, *model.NoteComment) { return comment.PromptID(), comment })
	for _, answer := range answers {
		if comment, found := commentMap[answer.CommentID]; found && answer.SetsRule && comment.IsOpen() {
			notes.AddRule(comment.Body)
		}
	}
}

func (impl *DirectionServiceImpl) resolveAnsweredComments(ctx context.Context, comments []*model.NoteComment, answers []*model.CommentAnswer, refs *model.NotesRefs) (int, error) {
	commentMap := xslices.ToMap(comments, func(comment *model.NoteComment) (string, *model.NoteComment) { return comment.PromptID(), comment })
	resolved := 0
	for _, answer := range answers {
		comment, found := commentMap[answer.CommentID]
		if !found || !comment.IsOpen() {
			continue
		}
		comment.Resolve(refs.Expand(answer.Text))
		err := impl.NoteCommentRepo.Update(ctx, comment)
		if errors.Is(err, model.ErrNotFound) {
			// the user deleted the comment while the model wrote
			continue
		}
		if err != nil {
			return resolved, err
		}
		resolved++
	}
	return resolved, nil
}

// quoteContextAttrs gives the words right around the quote, which tell the model which place the comment means when the
// quoted words occur more than once.
func quoteContextAttrs(comment *model.NoteComment) string {
	var b strings.Builder
	if comment.QuotePrefix != "" {
		fmt.Fprintf(&b, " before=%q", comment.QuotePrefix)
	}
	if comment.QuoteSuffix != "" {
		fmt.Fprintf(&b, " after=%q", comment.QuoteSuffix)
	}
	return b.String()
}

func (impl *DirectionServiceImpl) buildNotesItems(ctx context.Context, messages []*model.Message) ([]*model.NotesItem, error) {
	titleMap := map[string]string{}
	items := make([]*model.NotesItem, 0, len(messages))
	for _, message := range messages {
		title, found := titleMap[message.SessionID]
		if !found {
			var err error
			if title, err = readSessionTitle(ctx, impl.MessageRepo, message.SessionID); err != nil {
				return nil, err
			}
			titleMap[message.SessionID] = title
		}
		items = append(items, model.NewNotesItem(message, title))
	}
	return items, nil
}

func (impl *DirectionServiceImpl) notesPath(direction *model.Direction) string {
	if direction.NotesFile == "" {
		return ""
	}
	return impl.NotesStore.Path(direction.NotesFile)
}

func (impl *DirectionServiceImpl) writeIndex(ctx context.Context) error {
	directions, err := impl.List(ctx)
	if err != nil {
		return err
	}
	return impl.NotesStore.WriteIndex(ctx, model.RenderNotesIndex(directions, time.Now()))
}

type notesPrompt struct {
	DirectionName string
	// Tasks are the direction's open tasks Kowalski handed to bots.
	Tasks        []*model.ManagedThread
	Today        time.Time
	Current      *model.DirectionNotes
	ManualDiff   string
	Comments     []*model.NoteComment
	Items        []*model.NotesItem
	Refs         *model.NotesRefs
	ForceCompact bool
}

func (p *notesPrompt) Render() string {
	var b strings.Builder
	b.WriteString(directionNotesInstruction)
	fmt.Fprintf(&b, "\nToday: %s\n", p.Today.Local().Format(time.DateOnly))
	fmt.Fprintf(&b, "\nDirection name: %s\n", p.DirectionName)
	if chars := p.Current.BodyTextChars(); chars > 0 {
		fmt.Fprintf(&b, "\nCurrent notes length: %d characters (target budget: 2000-3500)\n", chars)
	}
	if p.ForceCompact || p.Current.NeedsCompaction() {
		b.WriteString("\nCompaction required this round: bring the notes body within 2,000-3,500 characters by DROPPING operational micro-details, resolved incidents older than 7 days and low-value trivia — never by squeezing items into dense parenthesis/semicolon telegraph prose or bare error codes. Fix pyramid ownership mistakes (move line-specific rules, background and diagrams out of the root into their owning line; merge over-fragmented sub-groups), drop conflicts the human already resolved, keep the color-coded Mermaid overview at the top, bold the first column of tables, keep [mN] refs in a 溯源 column where tabular, fold items waiting over 14 days into 长期挂起, and keep every rule the human set and every manual edit.\n")
	}
	fmt.Fprintf(&b, "\nCurrent skeleton:\n<skeleton>\n%s\n</skeleton>\n", p.Refs.Shorten(p.Current.Skeleton))
	fmt.Fprintf(&b, "\nCurrent notes:\n<notes>\n%s\n</notes>\n", p.Refs.Shorten(p.Current.Body))
	if strings.TrimSpace(p.ManualDiff) != "" {
		fmt.Fprintf(&b, "\nThe human edited the notes by hand since your last write (git diff from your last version to now). These edits are the human's and win over everything else: keep them.\n<manual-edits>\n%s\n</manual-edits>\n", p.Refs.Shorten(strings.TrimSpace(p.ManualDiff)))
	}
	if len(p.Comments) > 0 {
		b.WriteString("\nThe human's open comments on the notes, oldest first:\n<comments>\n")
		for _, comment := range p.Comments {
			fmt.Fprintf(&b, "<comment id=%q source=%q about=%q%s>\n%s\n</comment>\n", comment.PromptID(), comment.Source, comment.Quote, quoteContextAttrs(comment), comment.Body)
		}
		b.WriteString("</comments>\n")
	}
	if p.Current.Rules != "" {
		fmt.Fprintf(&b, "\nThe human's writing rules for these notes:\n<rules>\n%s\n</rules>\n", p.Current.Rules)
	}
	if len(p.Tasks) > 0 {
		b.WriteString("\nOpen tasks Kowalski handed to bots in this direction, each in its own thread of the work chat:\n<managed-tasks>\n")
		for _, task := range p.Tasks {
			fmt.Fprintf(&b, "- #%d %s (bot %s, %s since %s)\n", task.ID, task.TaskTitle, task.WorkerBotName, task.Status, task.CreatedAt.Local().Format(time.DateOnly))
		}
		b.WriteString("</managed-tasks>\n")
	}
	if len(p.Items) == 0 && p.ForceCompact {
		b.WriteString("\nNo new items this round: compact the current notes into the target budget and handle every comment.\n")
		return b.String()
	}
	if len(p.Items) == 0 {
		b.WriteString("\nNo new items this round: handle every comment, and change the rest of the notes only where a comment or the compaction above asks for it.\n")
		return b.String()
	}
	b.WriteString("\nNew items, oldest first:\n")
	for _, item := range p.Items {
		fmt.Fprintf(&b, "\n[%s] %s in session %q, [%s]:\n%s\n", item.At.Local().Format("2006-01-02 15:04"), item.Sender, item.SessionTitle, p.Refs.Ref(item.Ref), item.Text)
	}
	return b.String()
}
