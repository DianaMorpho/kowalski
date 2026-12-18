package model

import (
	"strconv"
	"strings"
	"time"
)

type NoteCommentStatus string

const (
	NoteCommentOpen     NoteCommentStatus = "open"
	NoteCommentResolved NoteCommentStatus = "resolved"
)

// NoteCommentSource says where the user wrote a comment.
type NoteCommentSource string

const (
	NoteCommentFromCLI       NoteCommentSource = "cli"
	NoteCommentFromDashboard NoteCommentSource = "dashboard"
	NoteCommentFromObsidian  NoteCommentSource = "obsidian"
)

const (
	noteCommentPromptPrefix = "c"
	// maxQuoteContextRunes is how much of the words around a quote a comment keeps on each side.
	maxQuoteContextRunes = 80
)

// NoteQuote is the words of the notes a comment is about, with the words right before and after them as the user read
// them, so the words can be found again where they occur more than once.
type NoteQuote struct {
	Text   string
	Prefix string
	Suffix string
}

// NoteComment is what the user asks of a direction's notes; Kowalski applies it on the next notes write and resolves it
// with a reply.
type NoteComment struct {
	ID          int64
	DirectionID int64
	Source      NoteCommentSource
	// Quote is the words or the section of the notes the comment is about; empty means the whole notes.
	Quote string
	// QuotePrefix and QuoteSuffix are up to 80 characters right before and after the quoted words, empty when the
	// comment came without them.
	QuotePrefix string
	QuoteSuffix string
	Body        string
	Status      NoteCommentStatus
	Reply       string
	CreatedAt   time.Time
	ResolvedAt  time.Time
}

// NewNoteComment keeps the words around the quote only when there is a quote, and only the 80 characters of each side
// nearest to it.
func NewNoteComment(directionID int64, source NoteCommentSource, quote NoteQuote, body string) (*NoteComment, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, ErrEmptyComment
	}
	comment := &NoteComment{
		DirectionID: directionID,
		Source:      source,
		Quote:       strings.TrimSpace(quote.Text),
		Body:        body,
		Status:      NoteCommentOpen,
		CreatedAt:   time.Now(),
	}
	if comment.Quote != "" {
		comment.QuotePrefix = strings.TrimSpace(lastRunes(strings.TrimSpace(quote.Prefix), maxQuoteContextRunes))
		comment.QuoteSuffix = strings.TrimSpace(TruncateText(strings.TrimSpace(quote.Suffix), maxQuoteContextRunes))
	}
	return comment, nil
}

// NewCalloutComment turns a `> [!kowalski]` callout of the notes file into a comment on the section it sat under.
func NewCalloutComment(directionID int64, callout *KowalskiCallout) (*NoteComment, error) {
	return NewNoteComment(directionID, NoteCommentFromObsidian, NoteQuote{Text: callout.Section}, callout.Text)
}

func lastRunes(text string, limit int) string {
	letters := []rune(text)
	if len(letters) <= limit {
		return text
	}
	return string(letters[len(letters)-limit:])
}

func (c *NoteComment) IsOpen() bool {
	return c.Status == NoteCommentOpen
}

// SameAs tells whether the comment asks the same as another open comment, so a callout read again is not added twice.
func (c *NoteComment) SameAs(other *NoteComment) bool {
	return c.DirectionID == other.DirectionID && c.Source == other.Source && c.Quote == other.Quote && c.Body == other.Body
}

// PromptID is how the notes prompt names the comment, and how the model names it in a reply.
func (c *NoteComment) PromptID() string {
	return noteCommentPromptPrefix + strconv.FormatInt(c.ID, 10)
}

// Edit changes what the comment asks, which only an open comment can.
func (c *NoteComment) Edit(body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return ErrEmptyComment
	}
	if !c.IsOpen() {
		return ErrCommentResolved
	}
	c.Body = body
	return nil
}

func (c *NoteComment) Resolve(reply string) {
	c.Status = NoteCommentResolved
	c.Reply = strings.TrimSpace(reply)
	c.ResolvedAt = time.Now()
}

func (c *NoteComment) Reopen() {
	c.Status = NoteCommentOpen
	c.ResolvedAt = time.Time{}
}

// CommentAnswer is the model's reply to one comment.
type CommentAnswer struct {
	CommentID string
	Text      string
	// SetsRule says the comment is a lasting writing rule, which then joins the user's rules in the user's words.
	SetsRule bool
}
