package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestTruncateText covers:
// - when the text is not longer than the limit, returns it unchanged
// - when the text is longer than the limit, keeps the first characters, not bytes
func TestTruncateText(t *testing.T) {
	t.Run("when the text is not longer than the limit, returns it unchanged", func(t *testing.T) {
		assert.Equal(t, "abc", model.TruncateText("abc", 3))
	})
	t.Run("when the text is longer than the limit, keeps the first characters, not bytes", func(t *testing.T) {
		assert.Equal(t, strings.Repeat("字", 2), model.TruncateText(strings.Repeat("字", 5), 2))
	})
}

// TestAbbreviateText covers:
// - when the text is not longer than the limit, returns it unchanged
// - when the text is longer than the limit, keeps the first characters and adds three dots
func TestAbbreviateText(t *testing.T) {
	t.Run("when the text is not longer than the limit, returns it unchanged", func(t *testing.T) {
		assert.Equal(t, "abc", model.AbbreviateText("abc", 3))
	})
	t.Run("when the text is longer than the limit, keeps the first characters and adds three dots", func(t *testing.T) {
		assert.Equal(t, strings.Repeat("字", 2)+"...", model.AbbreviateText(strings.Repeat("字", 5), 2))
	})
}

// TestRemoveLinksAndTags covers:
// - when the text has markdown links, keeps their texts without the urls
// - when the text has bare urls, drops them
// - when the text has html tags, drops the tags and keeps their text
// - when dropping leaves runs of blank lines, keeps one blank line
func TestRemoveLinksAndTags(t *testing.T) {
	t.Run("when the text has markdown links, keeps their texts without the urls", func(t *testing.T) {
		text := "规则（[原消息](https://chat.example.com/client/thread/open?open_chat_id=oc_1&thread_position=3)）"

		assert.Equal(t, "规则（原消息）", model.RemoveLinksAndTags(text))
	})
	t.Run("when the text has bare urls, drops them", func(t *testing.T) {
		assert.Equal(t, "见  和 （）", model.RemoveLinksAndTags("见 https://example.com/a?b=1 和 （https://example.com/c）"))
	})
	t.Run("when the text has html tags, drops the tags and keeps their text", func(t *testing.T) {
		assert.Equal(t, "状态 要处理", model.RemoveLinksAndTags(`状态 <span background-color="light-red">要处理</span>`))
	})
	t.Run("when dropping leaves runs of blank lines, keeps one blank line", func(t *testing.T) {
		assert.Equal(t, "a\n\nb", model.RemoveLinksAndTags("a\n\n<br/>\n\n\nb"))
	})
}
