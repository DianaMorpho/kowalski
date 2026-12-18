package model

import "regexp"

var (
	markdownLinkRegexp = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	markupTagRegexp    = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	bareURLRegexp      = regexp.MustCompile(`https?://[^\s)）]+`)
	blankLinesRegexp   = regexp.MustCompile(`\n\s*\n\s*\n`)
)

func TruncateText(text string, limit int) string {
	letters := []rune(text)
	if len(letters) <= limit {
		return text
	}
	return string(letters[:limit])
}

func AbbreviateText(text string, limit int) string {
	truncated := TruncateText(text, limit)
	if truncated == text {
		return text
	}
	return truncated + "..."
}

func RemoveLinksAndTags(text string) string {
	text = markdownLinkRegexp.ReplaceAllString(text, "$1")
	text = markupTagRegexp.ReplaceAllString(text, "")
	text = bareURLRegexp.ReplaceAllString(text, "")
	return blankLinesRegexp.ReplaceAllString(text, "\n\n")
}
