package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestNewMessageLink covers:
// - when the command found an http or https link, takes it trimmed and slimmed, whatever the case of its scheme
// - when the link has another scheme, no host or does not parse, returns ErrUnsafeMessageLink
func TestNewMessageLink(t *testing.T) {
	t.Run("when the command found an http or https link, takes it trimmed and slimmed, whatever the case of its scheme", func(t *testing.T) {
		for raw, want := range map[string]string{
			" https://chat.example.com/message/m1 ":                      "https://chat.example.com/message/m1",
			"http://localhost:8080/m/1":                                  "http://localhost:8080/m/1",
			"HTTPS://chat.example.com/open?room_id=r1&roomid=r1&pos=200": "HTTPS://chat.example.com/open?room_id=r1&pos=200",
		} {
			link, err := model.NewMessageLink(raw)

			require.NoError(t, err, raw)
			assert.Equal(t, want, link)
		}
	})
	t.Run("when the link has another scheme, no host or does not parse, returns ErrUnsafeMessageLink", func(t *testing.T) {
		for _, raw := range []string{
			"javascript:alert(1)",
			"JavaScript:alert(1)",
			"data:text/html,<script>alert(1)</script>",
			"file:///etc/passwd",
			"vbscript:msgbox",
			"chatapp://message/m1",
			"https:///message/m1",
			"/message/m1",
			"http://[::1",
			"",
		} {
			_, err := model.NewMessageLink(raw)

			assert.ErrorIs(t, err, model.ErrUnsafeMessageLink, raw)
		}
	})
}

// TestSlimMessageLink covers:
// - when a query parameter repeats an earlier one under a name that differs only in case, "_" or "-", drops it
// - when the names or the values differ, keeps every parameter and the fragment
// - when the link has no query, returns it as it is
func TestSlimMessageLink(t *testing.T) {
	t.Run(`when a query parameter repeats an earlier one under a name that differs only in case, "_" or "-", drops it`, func(t *testing.T) {
		link := "https://chat.example.com/open?room_id=r1&thread-id=t1&roomid=r1&ThreadID=t1&room_id=r1&pos=25"

		assert.Equal(t, "https://chat.example.com/open?room_id=r1&thread-id=t1&pos=25", model.SlimMessageLink(link))
	})
	t.Run("when the names or the values differ, keeps every parameter and the fragment", func(t *testing.T) {
		link := "https://chat.example.com/open?roomid=r1&room_id=r2&page=1&pages=1#m1"

		assert.Equal(t, link, model.SlimMessageLink(link))
	})
	t.Run("when the link has no query, returns it as it is", func(t *testing.T) {
		assert.Equal(t, "https://chat.example.com/message/m1", model.SlimMessageLink("https://chat.example.com/message/m1"))
	})
}
