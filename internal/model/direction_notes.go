package model

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	notesItemLimit           = 60
	notesItemMaxLetters      = 4000
	notesCompactTriggerChars = 4000
	notesRulesTitle          = "笔记规则"
	notesSkeletonTitle       = "骨架"
	notesWritingTitle        = "写法"
	messageRefScheme         = "kowalski://message/"
)

var (
	notesAnswerRegexp  = regexp.MustCompile(`(?s)<notes>(.*)</notes>`)
	notesRepliesRegexp = regexp.MustCompile(`(?s)<replies>(.*?)</replies>`)
	notesReplyRegexp   = regexp.MustCompile(`(?s)<reply comment="([^"]+)"( rule="true")?>(.*?)</reply>`)
	notesRefRegexp     = regexp.MustCompile(`\[(m\d+)\](\([^)\s]*\))?`)
	messageLinkRegexp  = regexp.MustCompile(`\[[^\]\n]*\]\(` + regexp.QuoteMeta(messageRefScheme) + `([^/\s)]+)/([^\s)]+)\)`)
	headingRegexp      = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	horizontalRuleLine = regexp.MustCompile(`^\s*(-{3,}|\*{3,}|_{3,})\s*$`)
)

// DirectionNotes is the Markdown body of a notes file: the body, then a 笔记规则 section holding the skeleton the body
// follows, which Kowalski keeps, and the writing rules the user set, which Kowalski keeps as written.
type DirectionNotes struct {
	Body     string
	Skeleton string
	Rules    string
}

func ParseDirectionNotes(markdown string) *DirectionNotes {
	lines := strings.Split(markdown, "\n")
	rulesAt := -1
	walkMarkdownLines(lines, func(i int, line string) {
		if level, title := markdownHeading(line); rulesAt < 0 && level == 2 && title == notesRulesTitle {
			rulesAt = i
		}
	})
	if rulesAt < 0 {
		return &DirectionNotes{Body: strings.TrimSpace(markdown)}
	}
	body := lines[:rulesAt]
	for len(body) > 0 && (strings.TrimSpace(body[len(body)-1]) == "" || horizontalRuleLine.MatchString(body[len(body)-1])) {
		body = body[:len(body)-1]
	}
	notes := &DirectionNotes{Body: strings.TrimSpace(strings.Join(body, "\n"))}
	notes.Skeleton, notes.Rules = parseNotesRules(lines[rulesAt+1:])
	return notes
}

func parseNotesRules(lines []string) (string, string) {
	partMap := map[string][]string{}
	title := notesWritingTitle
	walkMarkdownLines(lines, func(_ int, line string) {
		if level, heading := markdownHeading(line); level == 3 && (heading == notesSkeletonTitle || heading == notesWritingTitle) {
			title = heading
			return
		}
		partMap[title] = append(partMap[title], line)
	})
	return strings.TrimSpace(strings.Join(partMap[notesSkeletonTitle], "\n")), strings.TrimSpace(strings.Join(partMap[notesWritingTitle], "\n"))
}

// Revise takes the body and skeleton of the answer and keeps the user's rules.
func (n *DirectionNotes) Revise(answer *DirectionNotes) *DirectionNotes {
	revised := &DirectionNotes{Body: answer.Body, Skeleton: answer.Skeleton, Rules: n.Rules}
	if revised.Skeleton == "" {
		revised.Skeleton = n.Skeleton
	}
	return revised
}

// AddRule appends a writing rule the user gave in a comment to the user's rules, in the user's words, once.
func (n *DirectionNotes) AddRule(rule string) {
	rule = strings.TrimSpace(rule)
	if rule == "" || strings.Contains(n.Rules, rule) {
		return
	}
	line := "- " + strings.ReplaceAll(rule, "\n", " ")
	if n.Rules == "" {
		n.Rules = line
		return
	}
	n.Rules += "\n" + line
}

// BodyTextChars counts the letters of the body outside code blocks, which hold diagrams rather than prose.
func (n *DirectionNotes) BodyTextChars() int {
	chars := 0
	walkMarkdownLines(strings.Split(n.Body, "\n"), func(_ int, line string) {
		for _, r := range line {
			if !unicode.IsSpace(r) && !strings.ContainsRune("#|*_`>-", r) {
				chars++
			}
		}
	})
	return chars
}

func (n *DirectionNotes) NeedsCompaction() bool {
	return n.BodyTextChars() > notesCompactTriggerChars
}

func (n *DirectionNotes) Markdown() string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(n.Body))
	if n.Skeleton == "" && n.Rules == "" {
		b.WriteString("\n")
		return b.String()
	}
	b.WriteString("\n\n---\n\n## " + notesRulesTitle + "\n")
	if n.Skeleton != "" {
		b.WriteString("\n### " + notesSkeletonTitle + "\n\n" + n.Skeleton + "\n")
	}
	if n.Rules != "" {
		b.WriteString("\n### " + notesWritingTitle + "\n\n" + n.Rules + "\n")
	}
	return b.String()
}

type NotesAnswer struct {
	Notes   *DirectionNotes
	Answers []*CommentAnswer
}

// ParseNotesAnswer reads the notes between <notes> and </notes>, from their first level-1 heading on, and the replies
// to comments.
func ParseNotesAnswer(text string) (*NotesAnswer, error) {
	notesText := notesRepliesRegexp.ReplaceAllString(text, "")
	if match := notesAnswerRegexp.FindStringSubmatch(text); match != nil {
		notesText = match[1]
	}
	notesText = stripMarkdownFence(strings.TrimSpace(notesText))
	lines := strings.Split(notesText, "\n")
	start := -1
	walkMarkdownLines(lines, func(i int, line string) {
		if level, _ := markdownHeading(line); start < 0 && level == 1 {
			start = i
		}
	})
	if start < 0 {
		return nil, ErrEmptyNotes
	}
	answer := &NotesAnswer{Notes: ParseDirectionNotes(strings.Join(lines[start:], "\n"))}
	if match := notesRepliesRegexp.FindStringSubmatch(text); match != nil {
		for _, reply := range notesReplyRegexp.FindAllStringSubmatch(match[1], -1) {
			if text := strings.TrimSpace(reply[3]); text != "" {
				answer.Answers = append(answer.Answers, &CommentAnswer{CommentID: reply[1], Text: text, SetsRule: reply[2] != ""})
			}
		}
	}
	return answer, nil
}

// stripMarkdownFence drops a ```markdown fence the model may wrap the whole notes in.
func stripMarkdownFence(text string) string {
	if !strings.HasPrefix(text, "```") || !strings.HasSuffix(text, "```") {
		return text
	}
	firstLine, rest, found := strings.Cut(text, "\n")
	if !found || strings.Contains(firstLine, "mermaid") {
		return text
	}
	return strings.TrimSpace(strings.TrimSuffix(rest, "```"))
}

// MessageRef points at one message of one session, which a notes file links to as kowalski://message/<session>/<message>.
type MessageRef struct {
	SessionID string
	MessageID string
}

func (r MessageRef) URL() string {
	return messageRefScheme + url.PathEscape(r.SessionID) + "/" + url.PathEscape(r.MessageID)
}

// NotesRefs gives each message a short ref such as [m1] for the model to read and write, and turns the refs the model
// writes back into links to the messages.
type NotesRefs struct {
	refMap     map[MessageRef]string
	messageMap map[string]MessageRef
}

func NewNotesRefs() *NotesRefs {
	return &NotesRefs{refMap: map[MessageRef]string{}, messageMap: map[string]MessageRef{}}
}

func (r *NotesRefs) Ref(message MessageRef) string {
	if ref, found := r.refMap[message]; found {
		return ref
	}
	ref := fmt.Sprintf("m%d", len(r.refMap)+1)
	r.refMap[message] = ref
	r.messageMap[ref] = message
	return ref
}

// Shorten writes each message link of the markdown as its ref, leaving code blocks as they are.
func (r *NotesRefs) Shorten(markdown string) string {
	return replaceOutsideCode(markdown, func(line string) string {
		return messageLinkRegexp.ReplaceAllStringFunc(line, func(link string) string {
			match := messageLinkRegexp.FindStringSubmatch(link)
			sessionID, err1 := url.PathUnescape(match[1])
			messageID, err2 := url.PathUnescape(match[2])
			if err1 != nil || err2 != nil {
				return link
			}
			return "[" + r.Ref(MessageRef{SessionID: sessionID, MessageID: messageID}) + "]"
		})
	})
}

// Expand writes each ref of the markdown as a link to its message, and drops a ref never given out.
func (r *NotesRefs) Expand(markdown string) string {
	return replaceOutsideCode(markdown, func(line string) string {
		var b strings.Builder
		last := 0
		for _, match := range notesRefRegexp.FindAllStringSubmatchIndex(line, -1) {
			b.WriteString(line[last:match[0]])
			last = match[1]
			ref := line[match[2]:match[3]]
			message, found := r.messageMap[ref]
			switch {
			case match[4] >= 0:
				b.WriteString(line[match[0]:match[1]])
			case found:
				if before, _ := utf8.DecodeLastRuneInString(b.String()); unicode.IsLetter(before) || unicode.IsDigit(before) {
					b.WriteByte(' ')
				}
				b.WriteString("[" + ref + "](" + message.URL() + ")")
			}
		}
		b.WriteString(line[last:])
		return b.String()
	})
}

// replaceOutsideCode applies replace to each line that is not inside a fenced code block.
func replaceOutsideCode(markdown string, replace func(line string) string) string {
	lines := strings.Split(markdown, "\n")
	walkMarkdownLines(lines, func(i int, line string) { lines[i] = replace(line) })
	return strings.Join(lines, "\n")
}

// walkMarkdownLines visits the lines outside fenced code blocks, fences included in neither.
func walkMarkdownLines(lines []string, visit func(i int, line string)) {
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		visit(i, line)
	}
}

func markdownHeading(line string) (int, string) {
	match := headingRegexp.FindStringSubmatch(line)
	if match == nil {
		return 0, ""
	}
	return len(match[1]), strings.TrimSpace(match[2])
}

// KowalskiCallout is a `> [!kowalski]` callout the user wrote in Obsidian to tell Kowalski how to change the notes.
type KowalskiCallout struct {
	// Section is the heading the callout sits under, empty above the first heading.
	Section string
	Text    string
}

var kowalskiCalloutRegexp = regexp.MustCompile(`(?i)^\s*>\s*\[!kowalski\][+-]?\s*(.*)$`)

// TakeKowalskiCallouts returns the markdown without its `> [!kowalski]` callouts, and the callouts.
func TakeKowalskiCallouts(markdown string) (string, []*KowalskiCallout) {
	lines := strings.Split(markdown, "\n")
	drop := make([]bool, len(lines))
	var callouts []*KowalskiCallout
	section := ""
	inCallout := false
	walkMarkdownLines(lines, func(i int, line string) {
		if inCallout && strings.HasPrefix(strings.TrimSpace(line), ">") {
			callout := callouts[len(callouts)-1]
			callout.Text = strings.TrimSpace(callout.Text + "\n" + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ">")))
			drop[i] = true
			return
		}
		inCallout = false
		if _, title := markdownHeading(line); title != "" {
			section = title
			return
		}
		if match := kowalskiCalloutRegexp.FindStringSubmatch(line); match != nil {
			callouts = append(callouts, &KowalskiCallout{Section: section, Text: strings.TrimSpace(match[1])})
			drop[i], inCallout = true, true
		}
	})
	kept := make([]string, 0, len(lines))
	for i, line := range lines {
		if !drop[i] {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n"), xslices.Filter(callouts, func(callout *KowalskiCallout) bool { return callout.Text != "" })
}

// NotesPlainText is the body of notes without code blocks, for a prompt that needs the facts and not the diagrams.
func NotesPlainText(markdown string) string {
	var kept []string
	walkMarkdownLines(strings.Split(markdown, "\n"), func(_ int, line string) { kept = append(kept, line) })
	return RemoveLinksAndTags(strings.Join(kept, "\n"))
}

type NotesItem struct {
	At           time.Time
	SessionTitle string
	Sender       string
	Text         string
	Ref          MessageRef
}

func NewNotesItem(message *Message, sessionTitle string) *NotesItem {
	return &NotesItem{
		At:           message.At,
		SessionTitle: sessionTitle,
		Sender:       message.Sender,
		Text:         TruncateText(message.Text, notesItemMaxLetters),
		Ref:          MessageRef{SessionID: message.SessionID, MessageID: message.ID},
	}
}

type NotesMessageQuery struct {
	SessionIDs []string
	After      MessagePosition
	Limit      int
}

type NotesUpdate struct {
	DirectionName string
	Items         int
	Written       bool
	NotesPath     string
	// RepliedComments counts the comments Kowalski answered and resolved.
	RepliedComments int
	Err             error
}
