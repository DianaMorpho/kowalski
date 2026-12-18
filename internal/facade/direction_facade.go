package facade

import (
	"context"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type DirectionView struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	SessionIDs  []string  `json:"sessionIds"`
	NotesFile   string    `json:"notesFile,omitempty"`
	ExternalRef string    `json:"externalRef,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type SessionMoveView struct {
	SessionID     string `json:"sessionId"`
	FromDirection string `json:"fromDirection"`
}

type AssignmentView struct {
	*DirectionView
	MovedSessions []*SessionMoveView `json:"movedSessions"`
}

type StartedSessionView struct {
	SessionID  string `json:"sessionId"`
	HeadlessID string `json:"headlessId"`
	TriggerID  string `json:"triggerId"`
	Direction  string `json:"direction"`
	Title      string `json:"title"`
}

type DirectionFacade struct {
	DirectionService service.DirectionService
}

func (f *DirectionFacade) Add(ctx context.Context, name, description string) (*DirectionView, error) {
	direction, err := f.DirectionService.Add(ctx, strings.TrimSpace(name), description)
	return directionView(direction, err)
}

func (f *DirectionFacade) Rename(ctx context.Context, name, newName string) (*DirectionView, error) {
	direction, err := f.DirectionService.Rename(ctx, strings.TrimSpace(name), strings.TrimSpace(newName))
	return directionView(direction, err)
}

func (f *DirectionFacade) Describe(ctx context.Context, name, description string) (*DirectionView, error) {
	direction, err := f.DirectionService.Describe(ctx, strings.TrimSpace(name), description)
	return directionView(direction, err)
}

// Refer ties the direction to an item outside Kowalski, such as PROJ-123 or a link to it; an empty ref clears it.
func (f *DirectionFacade) Refer(ctx context.Context, name, ref string) (*DirectionView, error) {
	parsed, err := model.ParseExternalRef(ref)
	if err != nil {
		return nil, err
	}
	direction, err := f.DirectionService.Refer(ctx, strings.TrimSpace(name), parsed)
	return directionView(direction, err)
}

func (f *DirectionFacade) Remove(ctx context.Context, name string) error {
	return f.DirectionService.Remove(ctx, strings.TrimSpace(name))
}

func (f *DirectionFacade) Assign(ctx context.Context, name string, sessionIDs []string) (*AssignmentView, error) {
	assignment, err := f.DirectionService.Assign(ctx, strings.TrimSpace(name), trimAndDedupe(sessionIDs)...)
	if err != nil {
		return nil, err
	}
	return toAssignmentView(assignment), nil
}

// StartSession starts a headless session of the bot in the working directory on the task, assigned to the direction.
func (f *DirectionFacade) StartSession(ctx context.Context, name, botAppID, workingDir, title, task string) (*StartedSessionView, error) {
	start, err := model.NewSessionStart(botAppID, workingDir, title, task)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	started, err := f.DirectionService.StartSession(ctx, name, start)
	if err != nil {
		return nil, err
	}
	return &StartedSessionView{SessionID: started.SessionID, HeadlessID: started.HeadlessID, TriggerID: started.TriggerID, Direction: name, Title: start.Title}, nil
}

func (f *DirectionFacade) Unassign(ctx context.Context, name string, sessionIDs []string) (*DirectionView, error) {
	direction, err := f.DirectionService.Unassign(ctx, strings.TrimSpace(name), trimAndDedupe(sessionIDs)...)
	return directionView(direction, err)
}

func (f *DirectionFacade) Get(ctx context.Context, name string) (*DirectionView, error) {
	direction, err := f.DirectionService.Get(ctx, strings.TrimSpace(name))
	return directionView(direction, err)
}

func (f *DirectionFacade) List(ctx context.Context) ([]*DirectionView, error) {
	directions, err := f.DirectionService.List(ctx)
	if err != nil {
		return nil, err
	}
	return xslices.Map(directions, toDirectionView), nil
}

func directionView(direction *model.Direction, err error) (*DirectionView, error) {
	if err != nil {
		return nil, err
	}
	return toDirectionView(direction), nil
}

func toDirectionView(direction *model.Direction) *DirectionView {
	return &DirectionView{
		Name:        direction.Name,
		Description: direction.Description,
		SessionIDs:  direction.SessionIDs,
		NotesFile:   direction.NotesFile,
		ExternalRef: string(direction.ExternalRef),
		CreatedAt:   direction.CreatedAt,
		UpdatedAt:   direction.UpdatedAt,
	}
}

func toAssignmentView(assignment *model.Assignment) *AssignmentView {
	return &AssignmentView{
		DirectionView: toDirectionView(assignment.Direction),
		MovedSessions: xslices.Map(assignment.MovedSessions, func(move *model.SessionMove) *SessionMoveView {
			return &SessionMoveView{SessionID: move.SessionID, FromDirection: move.FromDirection}
		}),
	}
}

const defaultNotesHistoryLimit = 20

type NotesUpdateView struct {
	Direction       string `json:"direction"`
	Items           int    `json:"items"`
	Written         bool   `json:"written"`
	NotesPath       string `json:"notesPath,omitempty"`
	RepliedComments int    `json:"repliedComments"`
	Error           string `json:"error,omitempty"`
}

type NotesView struct {
	Direction    string    `json:"direction"`
	Path         string    `json:"path,omitempty"`
	ObsidianURL  string    `json:"obsidianUrl,omitempty"`
	Written      bool      `json:"written"`
	DirectionID  int64     `json:"directionId,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt,omitzero"`
	CoveredUntil time.Time `json:"coveredUntil,omitzero"`
	// ExtraFrontmatter is the frontmatter the user added to the file, such as tags or aliases.
	ExtraFrontmatter string             `json:"extraFrontmatter,omitempty"`
	Markdown         string             `json:"markdown"`
	OpenComments     []*NoteCommentView `json:"openComments"`
}

type NoteCommentView struct {
	ID          int64     `json:"id"`
	Source      string    `json:"source"`
	Quote       string    `json:"quote,omitempty"`
	QuotePrefix string    `json:"quotePrefix,omitempty"`
	QuoteSuffix string    `json:"quoteSuffix,omitempty"`
	Body        string    `json:"body"`
	Status      string    `json:"status"`
	Reply       string    `json:"reply,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	ResolvedAt  time.Time `json:"resolvedAt,omitzero"`
}

// NoteQuoteInput is the words a comment is about, with up to 80 characters right before and after them, which tell the
// words apart where they occur more than once; empty Text means the whole notes.
type NoteQuoteInput struct {
	Text   string
	Prefix string
	Suffix string
}

type NoteCommitView struct {
	Hash       string    `json:"hash"`
	Author     string    `json:"author"`
	At         time.Time `json:"at"`
	Subject    string    `json:"subject"`
	ByKowalski bool      `json:"byKowalski"`
}

func (f *DirectionFacade) UpdateNotes(ctx context.Context, name string) (*NotesUpdateView, error) {
	update, err := f.DirectionService.UpdateNotes(ctx, strings.TrimSpace(name))
	if err != nil {
		return nil, err
	}
	return toNotesUpdateView(update), nil
}

func (f *DirectionFacade) UpdateAllNotes(ctx context.Context) ([]*NotesUpdateView, error) {
	updates, err := f.DirectionService.UpdateAllNotes(ctx)
	return xslices.Map(updates, toNotesUpdateView), err
}

func (f *DirectionFacade) CompactNotes(ctx context.Context, name string) (*NotesUpdateView, error) {
	update, err := f.DirectionService.CompactNotes(ctx, strings.TrimSpace(name))
	if err != nil {
		return nil, err
	}
	return toNotesUpdateView(update), nil
}

func (f *DirectionFacade) Notes(ctx context.Context, name string) (*NotesView, error) {
	snapshot, err := f.DirectionService.Notes(ctx, strings.TrimSpace(name))
	if err != nil {
		return nil, err
	}
	return toNotesView(snapshot), nil
}

func (f *DirectionFacade) ImportNotes(ctx context.Context, name, markdown string) (*NotesView, error) {
	snapshot, err := f.DirectionService.ImportNotes(ctx, strings.TrimSpace(name), markdown)
	if err != nil {
		return nil, err
	}
	return toNotesView(snapshot), nil
}

func (f *DirectionFacade) NotesHistory(ctx context.Context, name string, limit int) ([]*NoteCommitView, error) {
	if limit <= 0 {
		limit = defaultNotesHistoryLimit
	}
	commits, err := f.DirectionService.NotesHistory(ctx, strings.TrimSpace(name), limit)
	if err != nil {
		return nil, err
	}
	return xslices.Map(commits, func(commit *model.NoteCommit) *NoteCommitView {
		return &NoteCommitView{Hash: commit.Hash, Author: commit.Author, At: commit.At, Subject: commit.Subject, ByKowalski: commit.ByKowalski}
	}), nil
}

func (f *DirectionFacade) NotesDiff(ctx context.Context, name, commitHash string) (string, error) {
	return f.DirectionService.NotesDiff(ctx, strings.TrimSpace(name), strings.TrimSpace(commitHash))
}

func (f *DirectionFacade) AddNoteComment(ctx context.Context, name, source string, quote NoteQuoteInput, body string) (*NoteCommentView, error) {
	noteQuote := model.NoteQuote{Text: quote.Text, Prefix: quote.Prefix, Suffix: quote.Suffix}
	comment, err := f.DirectionService.AddNoteComment(ctx, strings.TrimSpace(name), model.NoteCommentSource(source), noteQuote, body)
	if err != nil {
		return nil, err
	}
	return toNoteCommentView(comment), nil
}

// EditNoteComment changes what an open comment asks.
func (f *DirectionFacade) EditNoteComment(ctx context.Context, id int64, body string) (*NoteCommentView, error) {
	comment, err := f.DirectionService.EditNoteComment(ctx, id, body)
	if err != nil {
		return nil, err
	}
	return toNoteCommentView(comment), nil
}

// DeleteNoteComment deletes an open comment, such as one the user wrote by mistake.
func (f *DirectionFacade) DeleteNoteComment(ctx context.Context, id int64) error {
	return f.DirectionService.DeleteNoteComment(ctx, id)
}

func (f *DirectionFacade) ListNoteComments(ctx context.Context, name string, withResolved bool) ([]*NoteCommentView, error) {
	comments, err := f.DirectionService.ListNoteComments(ctx, strings.TrimSpace(name), withResolved)
	if err != nil {
		return nil, err
	}
	return xslices.Map(comments, toNoteCommentView), nil
}

func (f *DirectionFacade) ResolveNoteComment(ctx context.Context, id int64, reply string) (*NoteCommentView, error) {
	comment, err := f.DirectionService.ResolveNoteComment(ctx, id, reply)
	if err != nil {
		return nil, err
	}
	return toNoteCommentView(comment), nil
}

func toNotesUpdateView(update *model.NotesUpdate) *NotesUpdateView {
	view := &NotesUpdateView{
		Direction:       update.DirectionName,
		Items:           update.Items,
		Written:         update.Written,
		NotesPath:       update.NotesPath,
		RepliedComments: update.RepliedComments,
	}
	if update.Err != nil {
		view.Error = update.Err.Error()
	}
	return view
}

func toNotesView(snapshot *model.NotesSnapshot) *NotesView {
	view := &NotesView{
		Direction:    snapshot.Direction.Name,
		Path:         snapshot.Path,
		ObsidianURL:  snapshot.ObsidianURL,
		OpenComments: xslices.Map(snapshot.OpenComments, toNoteCommentView),
	}
	if snapshot.File != nil {
		view.Written = true
		view.DirectionID = snapshot.File.DirectionID
		view.UpdatedAt = snapshot.File.UpdatedAt
		view.CoveredUntil = snapshot.File.CoveredUntil
		view.ExtraFrontmatter = snapshot.File.ExtraFrontmatter
		view.Markdown = snapshot.File.Body
	}
	return view
}

func toNoteCommentView(comment *model.NoteComment) *NoteCommentView {
	return &NoteCommentView{
		ID:          comment.ID,
		Source:      string(comment.Source),
		Quote:       comment.Quote,
		QuotePrefix: comment.QuotePrefix,
		QuoteSuffix: comment.QuoteSuffix,
		Body:        comment.Body,
		Status:      string(comment.Status),
		Reply:       comment.Reply,
		CreatedAt:   comment.CreatedAt,
		ResolvedAt:  comment.ResolvedAt,
	}
}
