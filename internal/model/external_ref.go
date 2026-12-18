package model

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	externalRefMaxLetters = 512
	externalRefLinkMark   = "://"
)

var ErrBadExternalRef = errors.New("external ref must be one line of at most 512 letters, and a link must be an http or https URL")

// ExternalRef ties a direction or a task to an item outside Kowalski, such as an issue in a tracker: the item's id, as
// PROJ-123, or a link to it. Empty ties it to nothing.
type ExternalRef string

// ParseExternalRef reads a ref the user gives, trimmed; empty clears it. A ref with a scheme must be an http or https
// link with a host, and no ref holds a line break or a control character.
func ParseExternalRef(text string) (ExternalRef, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	if utf8.RuneCountInString(text) > externalRefMaxLetters || strings.ContainsFunc(text, unicode.IsControl) {
		return "", fmt.Errorf("%w: %q", ErrBadExternalRef, AbbreviateText(text, 40))
	}
	if !strings.Contains(text, externalRefLinkMark) {
		return ExternalRef(text), nil
	}
	link, err := url.Parse(text)
	if err != nil || (link.Scheme != "http" && link.Scheme != "https") || link.Host == "" || strings.ContainsFunc(text, unicode.IsSpace) {
		return "", fmt.Errorf("%w: %q", ErrBadExternalRef, AbbreviateText(text, 40))
	}
	return ExternalRef(text), nil
}

// IsLink says whether the ref is a link the dashboard can open.
func (r ExternalRef) IsLink() bool {
	return strings.HasPrefix(string(r), "http://") || strings.HasPrefix(string(r), "https://")
}
