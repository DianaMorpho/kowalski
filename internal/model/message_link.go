package model

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

var messageLinkSchemes = []string{"http", "https"}

// NewMessageLink takes a link the message link command found for a message: only an http or https link with a host,
// so that the dashboard and the notices open nothing but a web page or the app it hands over to, slimmed.
func NewMessageLink(raw string) (string, error) {
	link := strings.TrimSpace(raw)
	parsed, err := url.Parse(link)
	if err != nil || parsed.Host == "" || !slices.Contains(messageLinkSchemes, parsed.Scheme) {
		return "", fmt.Errorf("%w: %q", ErrUnsafeMessageLink, AbbreviateText(link, headlineMaxLetters))
	}
	return SlimMessageLink(link), nil
}

// SlimMessageLink drops each query parameter that repeats an earlier one, the same value under a name that differs only
// in case, "_" or "-", as some chat apps spell a parameter both ways in one link.
func SlimMessageLink(link string) string {
	base, rawQuery, found := strings.Cut(link, "?")
	if !found {
		return link
	}
	rawQuery, fragment, hasFragment := strings.Cut(rawQuery, "#")
	seen := map[string]bool{}
	var kept []string
	for _, param := range strings.Split(rawQuery, "&") {
		name, value, _ := strings.Cut(param, "=")
		key := queryParamKey(name) + "=" + queryParamValue(value)
		if param != "" && seen[key] {
			continue
		}
		seen[key] = true
		kept = append(kept, param)
	}
	slim := base + "?" + strings.Join(kept, "&")
	if hasFragment {
		slim += "#" + fragment
	}
	return slim
}

func queryParamKey(name string) string {
	return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(queryParamValue(name)))
}

func queryParamValue(value string) string {
	if unescaped, err := url.QueryUnescape(value); err == nil {
		return unescaped
	}
	return value
}
