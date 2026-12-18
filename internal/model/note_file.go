package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	frontmatterDelimiter   = "---"
	frontmatterDirectionID = "kowalski_direction_id"
	frontmatterDirection   = "direction"
	frontmatterUpdatedAt   = "updated_at"
	frontmatterCovered     = "covered_until"
	notesSlugMaxRunes      = 60
	notesIndexTitle        = "# Kowalski 方向笔记"
)

var (
	frontmatterKeys       = []string{frontmatterDirectionID, frontmatterDirection, frontmatterUpdatedAt, frontmatterCovered}
	frontmatterKeyRegexp  = regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*:\s*(.*)$`)
	notesSlugDashesRegexp = regexp.MustCompile(`-{2,}`)
)

// NoteFile is a direction's notes file: YAML frontmatter Kowalski keeps, the user's own frontmatter properties kept as
// written, and the Markdown body.
type NoteFile struct {
	DirectionID  int64
	Direction    string
	UpdatedAt    time.Time
	CoveredUntil time.Time
	// ExtraFrontmatter holds the frontmatter lines the user added, such as tags or aliases.
	ExtraFrontmatter string
	Body             string
	// Revision fingerprints the file as it was read, and is empty for a file that did not exist.
	Revision string
}

func ParseNoteFile(text string) *NoteFile {
	file := &NoteFile{Revision: NoteRevision(text)}
	front, body, found := splitFrontmatter(text)
	if !found {
		file.Body = text
		return file
	}
	file.Body = body
	var extra []string
	key := ""
	for _, line := range strings.Split(front, "\n") {
		if match := frontmatterKeyRegexp.FindStringSubmatch(line); match != nil {
			key = match[1]
			file.setProperty(key, unquoteYAML(match[2]))
		}
		if !slices.Contains(frontmatterKeys, key) && strings.TrimSpace(line) != "" {
			extra = append(extra, line)
		}
	}
	file.ExtraFrontmatter = strings.Join(extra, "\n")
	return file
}

func (f *NoteFile) setProperty(key, value string) {
	switch key {
	case frontmatterDirectionID:
		f.DirectionID, _ = strconv.ParseInt(value, 10, 64)
	case frontmatterDirection:
		f.Direction = value
	case frontmatterUpdatedAt:
		f.UpdatedAt, _ = time.Parse(time.RFC3339, value)
	case frontmatterCovered:
		f.CoveredUntil, _ = time.Parse(time.RFC3339, value)
	}
}

// StripFrontmatter returns the body of a Markdown text, without the frontmatter it may start with.
func StripFrontmatter(text string) string {
	if _, body, found := splitFrontmatter(text); found {
		return body
	}
	return text
}

func splitFrontmatter(text string) (string, string, bool) {
	text = strings.TrimPrefix(text, "\uFEFF")
	first, rest, found := strings.Cut(text, "\n")
	if !found || strings.TrimSpace(first) != frontmatterDelimiter {
		return "", text, false
	}
	lines := strings.Split(rest, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == frontmatterDelimiter {
			return strings.Join(lines[:i], "\n"), strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n"), true
		}
	}
	return "", text, false
}

func (f *NoteFile) Text() string {
	var b strings.Builder
	b.WriteString(frontmatterDelimiter + "\n")
	fmt.Fprintf(&b, "%s: %d\n", frontmatterDirectionID, f.DirectionID)
	fmt.Fprintf(&b, "%s: %s\n", frontmatterDirection, quoteYAML(f.Direction))
	if !f.UpdatedAt.IsZero() {
		fmt.Fprintf(&b, "%s: %s\n", frontmatterUpdatedAt, f.UpdatedAt.Format(time.RFC3339))
	}
	if !f.CoveredUntil.IsZero() {
		fmt.Fprintf(&b, "%s: %s\n", frontmatterCovered, f.CoveredUntil.Format(time.RFC3339))
	}
	if f.ExtraFrontmatter != "" {
		b.WriteString(strings.TrimRight(f.ExtraFrontmatter, "\n") + "\n")
	}
	b.WriteString(frontmatterDelimiter + "\n\n")
	b.WriteString(strings.TrimSpace(f.Body) + "\n")
	return b.String()
}

func NoteRevision(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func quoteYAML(value string) string {
	return strconv.Quote(value)
}

func unquoteYAML(value string) string {
	value = strings.TrimSpace(value)
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return strings.Trim(value, `'"`)
}

// NotesSlug turns a direction name into the file name of its notes: letters and digits in any script, other runs
// of characters as one dash, and ASCII letters in lower case.
func NotesSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(notesSlugDashesRegexp.ReplaceAllString(b.String(), "-"), "-")
	if runes := []rune(slug); len(runes) > notesSlugMaxRunes {
		slug = strings.Trim(string(runes[:notesSlugMaxRunes]), "-")
	}
	if slug == "" {
		return "direction"
	}
	return slug
}

// NoteCommit is one commit of the notes vault that changed a notes file.
type NoteCommit struct {
	Hash       string
	Author     string
	At         time.Time
	Subject    string
	ByKowalski bool
}

// RenderNotesIndex writes INDEX.md: a wikilink to the notes of each direction that has notes, then the directions
// that have none yet.
func RenderNotesIndex(directions []*Direction, now time.Time) string {
	var b strings.Builder
	b.WriteString(notesIndexTitle + "\n\n")
	fmt.Fprintf(&b, "Kowalski 维护本页，%s 更新。\n\n", now.Local().Format("2006-01-02 15:04"))
	var waiting []string
	for _, direction := range directions {
		if direction.NotesFile == "" {
			waiting = append(waiting, direction.Name)
			continue
		}
		fmt.Fprintf(&b, "- [[directions/%s|%s]]", direction.NotesFile, direction.Name)
		if description := strings.TrimSpace(direction.Description); description != "" {
			b.WriteString(" — " + strings.ReplaceAll(description, "\n", " "))
		}
		b.WriteString("\n")
	}
	if len(waiting) > 0 {
		b.WriteString("\n## 尚无笔记\n\n")
		for _, name := range waiting {
			b.WriteString("- " + name + "\n")
		}
	}
	return b.String()
}

// NotesSnapshot is a direction's notes as they are now: the file, nil when Kowalski has not written it yet, and the
// comments Kowalski has yet to apply.
type NotesSnapshot struct {
	Direction *Direction
	Path      string
	// ObsidianURL opens the notes in Obsidian; empty until Kowalski first writes them.
	ObsidianURL  string
	File         *NoteFile
	OpenComments []*NoteComment
}

// ObsidianNoteURL opens the notes file of the slug in the vault Obsidian knows by that name; it is empty when the
// direction has no notes file yet.
func ObsidianNoteURL(vault, slug string) string {
	if vault == "" || slug == "" {
		return ""
	}
	return "obsidian://open?vault=" + encodeURIComponent(vault) + "&file=" + encodeURIComponent("directions/"+slug)
}

// encodeURIComponent escapes a space as %20, as Obsidian reads it, where url.QueryEscape writes +.
func encodeURIComponent(text string) string {
	return strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}
