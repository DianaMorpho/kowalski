package botmux

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	sentOutput1 = "✓ 已发送 om_1 ｜ 未引用 ｜ @ou_user1\n" + `{"success":true,"messageId":"om_1","quotedMessageId":null}` + "\n"
	sentOutput2 = "✓ 已发送 om_2 ｜ 未引用 ｜ 未@任何人\n" + `{"success":true,"messageId":"om_2","quotedMessageId":null}` + "\n"
)

func sentMessageIDs(messages []*model.SessionMessage) []string {
	ids := []string{}
	for _, message := range messages {
		ids = append(ids, message.ID)
	}
	return ids
}

// TestSendCommandReaderListSendNeeds covers:
// - when the command has botmux sends, returns the USER_ACTION value of each, empty when missing
// - when a send asks for help, leaves it out
// - when a send has an empty heredoc, still returns its USER_ACTION value
// - when the command has no botmux send or cannot be parsed, returns nothing
func TestSendCommandReaderListSendNeeds(t *testing.T) {
	reader := botmux.SendCommandReader{}

	t.Run("when the command has botmux sends, returns the USER_ACTION value of each, empty when missing", func(t *testing.T) {
		values := reader.ListSendNeeds("USER_ACTION=info botmux send a; (cd /x && botmux send b); USER_ACTION=later ~/bin/botmux send c")

		assert.Equal(t, []string{"info", "", "later"}, values)
	})
	t.Run("when a send asks for help, leaves it out", func(t *testing.T) {
		assert.Empty(t, reader.ListSendNeeds("botmux send --help"))
	})
	t.Run("when a send has an empty heredoc, still returns its USER_ACTION value", func(t *testing.T) {
		assert.Equal(t, []string{"info"}, reader.ListSendNeeds("USER_ACTION=info botmux send <<'EOF'\nEOF"))
	})
	t.Run("when the command has no botmux send or cannot be parsed, returns nothing", func(t *testing.T) {
		assert.Empty(t, reader.ListSendNeeds("ls -la && echo botmux send"))
		assert.Empty(t, reader.ListSendNeeds(`botmux send "unterminated`))
	})
}

// TestSendCommandReaderListSentMessages covers:
// - when a send went out, returns it with its needs, mentions, raised hand, response kind, text, the call id and the external message id
// - when a send went out, gives it the current time in UTC
// - when the command has several sends, numbers them from the call id and gives them the external message ids in order
// - when the send uses a heredoc, takes its body as the text
// - when the send has a relative --content-file and no text, reads the file from the working directory
// - when the send has an absolute --content-file and no text, reads that file
// - when the content file cannot be read, keeps its path and leaves the text empty
// - when the CLI gives no output, takes every send as sent without a external message id
// - when a hook blocked the command, returns nothing
// - when botmux refused a send, keeps only the sends that got a external message id
// - when the command has no botmux send or only asks for help, returns nothing
// - when the command reports to the bot that dispatched the work with botmux report, returns nothing
func TestSendCommandReaderListSentMessages(t *testing.T) {
	reader := botmux.SendCommandReader{}

	t.Run("when a send went out, returns it with its needs, mentions, raised hand, response kind, text, the call id and the external message id", func(t *testing.T) {
		call := &model.ShellCall{
			ID:      "call1",
			Command: `USER_ACTION=decide botmux send --mention ou_user1:Fake --mention-back --attention --response-kind final "pick one"`,
			Output:  sentOutput1,
		}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 1)
		message := messages[0]
		assert.Equal(t, &model.SessionMessage{
			Message: model.Message{
				ID:                "call1:0",
				Sender:            model.SenderSession,
				At:                message.At,
				Text:              "pick one",
				ExternalMessageID: "om_1",
			},
			MentionOpenIDs: []string{"ou_user1"},
			MentionBack:    true,
			ResponseKind:   "final",
			Needs:          "decide",
			RaisedHand:     true,
		}, message)
	})
	t.Run("when a send went out, gives it the current time in UTC", func(t *testing.T) {
		before := time.Now()

		messages := reader.ListSentMessages(&model.ShellCall{ID: "call1", Command: "botmux send hi", Output: sentOutput1})

		after := time.Now()
		require.Len(t, messages, 1)
		assert.Equal(t, time.UTC, messages[0].At.Location())
		assert.False(t, messages[0].At.Before(before))
		assert.False(t, messages[0].At.After(after))
	})
	t.Run("when the command has several sends, numbers them from the call id and gives them the external message ids in order", func(t *testing.T) {
		call := &model.ShellCall{ID: "call1", Command: "botmux send one && botmux send two", Output: sentOutput1 + sentOutput2}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 2)
		assert.Equal(t, []string{"call1:0", "call1:1"}, sentMessageIDs(messages))
		assert.Equal(t, []string{"om_1", "om_2"}, []string{messages[0].ExternalMessageID, messages[1].ExternalMessageID})
		assert.Equal(t, []string{"one", "two"}, []string{messages[0].Text, messages[1].Text})
	})
	t.Run("when the send uses a heredoc, takes its body as the text", func(t *testing.T) {
		call := &model.ShellCall{ID: "call1", Command: "USER_ACTION=review botmux send --no-mention <<'EOF'\nMR 已提\n$notexpanded\nEOF", Output: sentOutput1}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 1)
		assert.Equal(t, "MR 已提\n$notexpanded\n", messages[0].Text)
		assert.Equal(t, "review", messages[0].Needs)
	})
	t.Run("when the send has a relative --content-file and no text, reads the file from the working directory", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "body.md"), []byte("文件里的正文\n"), 0o600))
		call := &model.ShellCall{ID: "call1", Command: "botmux send --content-file body.md", Output: sentOutput1, WorkingDirectory: dir}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 1)
		assert.Equal(t, "文件里的正文\n", messages[0].Text)
		assert.Equal(t, "body.md", messages[0].ContentFile)
	})
	t.Run("when the send has an absolute --content-file and no text, reads that file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "body.md")
		require.NoError(t, os.WriteFile(path, []byte("absolute body"), 0o600))
		call := &model.ShellCall{ID: "call1", Command: "botmux send --content-file=" + path, Output: sentOutput1, WorkingDirectory: t.TempDir()}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 1)
		assert.Equal(t, "absolute body", messages[0].Text)
	})
	t.Run("when the content file cannot be read, keeps its path and leaves the text empty", func(t *testing.T) {
		call := &model.ShellCall{ID: "call1", Command: "botmux send --content-file missing.md", Output: sentOutput1, WorkingDirectory: t.TempDir()}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 1)
		assert.Empty(t, messages[0].Text)
		assert.Equal(t, "missing.md", messages[0].ContentFile)
	})
	t.Run("when the CLI gives no output, takes every send as sent without a external message id", func(t *testing.T) {
		call := &model.ShellCall{ID: "call1", Command: "botmux send one; botmux send two"}

		messages := reader.ListSentMessages(call)

		require.Len(t, messages, 2)
		assert.Equal(t, []string{"call1:0", "call1:1"}, sentMessageIDs(messages))
		assert.Empty(t, messages[0].ExternalMessageID)
		assert.Empty(t, messages[1].ExternalMessageID)
	})
	t.Run("when a hook blocked the command, returns nothing", func(t *testing.T) {
		call := &model.ShellCall{ID: "call1", Command: "botmux send one; botmux send two", Output: "PreToolUse:Bash hook error: [kow check-send]: blocked"}

		assert.Empty(t, reader.ListSentMessages(call))
	})
	t.Run("when botmux refused a send, keeps only the sends that got a external message id", func(t *testing.T) {
		refused := &model.ShellCall{ID: "call1", Command: "botmux send one; botmux send two",
			Output: sentOutput1 + "botmux send refused: 本轮 final 已完成，不能再发送 progress\n"}
		nobodyToMention := &model.ShellCall{ID: "call2", Command: "botmux send --mention-back one", Output: "无可 @ 对象\n"}

		refusedMessages := reader.ListSentMessages(refused)
		nobodyMessages := reader.ListSentMessages(nobodyToMention)

		assert.Equal(t, []string{"call1:0"}, sentMessageIDs(refusedMessages))
		assert.Empty(t, nobodyMessages)
	})
	t.Run("when the command has no botmux send or only asks for help, returns nothing", func(t *testing.T) {
		assert.Empty(t, reader.ListSentMessages(&model.ShellCall{ID: "call1", Command: "ls && echo botmux send hi", Output: "ok"}))
		assert.Empty(t, reader.ListSentMessages(&model.ShellCall{ID: "call2", Command: "botmux send --help"}))
	})
	t.Run("when the command reports to the bot that dispatched the work with botmux report, returns nothing", func(t *testing.T) {
		command := "USER_ACTION=info botmux report --dispatch-root om_root --content-file /tmp/report.md"

		assert.Empty(t, reader.ListSentMessages(&model.ShellCall{ID: "call1", Command: command, Output: "ok"}))
	})
}

// TestSendCommandReaderListSends covers:
// - when the command sends with mentions, returns each send with whom it mentions
func TestSendCommandReaderListSends(t *testing.T) {
	t.Run("when the command sends with mentions, returns each send with whom it mentions", func(t *testing.T) {
		sends := botmux.SendCommandReader{}.ListSends(`USER_ACTION=info botmux send --mention-back a && botmux send --mention ou_a:Name --mention=ou_b b; botmux send --no-mention c`)

		require.Len(t, sends, 3)
		assert.True(t, sends[0].MentionBack)
		assert.Equal(t, []string{"ou_a", "ou_b"}, sends[1].MentionOpenIDs)
		assert.False(t, sends[2].Mentions())
	})
}
