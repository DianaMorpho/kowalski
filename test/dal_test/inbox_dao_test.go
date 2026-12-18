package dal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
)

func newReceived(id string) *dal.InboxMessage {
	return &dal.InboxMessage{
		Kind: dal.InboxReceived, MessageID: id, SessionID: "a1", Sender: "human", SenderOpenID: "ou_user", SenderType: "user",
		SentAt: time.UnixMilli(1796077140930).UTC(), Text: "后续文档可以直接给这个群开权限",
	}
}

func newSent(id string) *dal.InboxMessage {
	return &dal.InboxMessage{
		Kind: dal.InboxSent, MessageID: id, SessionID: "a1", Sender: "session", SentAt: time.UnixMilli(1796077150000).UTC(),
		Text: "MR 已提，等你 review", ExternalMessageID: "om_sent", MentionOpenIDs: []string{"ou_user"}, MentionBack: true,
		ResponseKind: "final", ContentFile: "/tmp/body.md", Needs: "review", RaisedHand: true,
	}
}

func inboxMessageIDs(list []*dal.InboxMessage) []string {
	ids := []string{}
	for _, data := range list {
		ids = append(ids, data.MessageID)
	}
	return ids
}

// TestInboxDao covers:
// - when messages are appended, reads them back in order with every field
// - when several messages are appended together, reads them back in order
// - when a line has no kind, reads it as received, and a sent line as sent
// - when a sent line an older kow wrote keeps its message id under larkMessageId, reads it as the external message id
// - when reading from an offset, returns only the messages after it and the offset after the last one
// - when the last line is not finished, leaves it and returns the offset before it
// - when a line is not JSON, skips it
// - when nothing was appended under the key, returns no messages and the same offset
// - when many writers append at once, keeps every line whole
// - when many writers each append several messages together, keeps the messages of each writer next to each other
// - when the key could name another path, refuses it
func TestInboxDao(t *testing.T) {
	t.Run("when messages are appended, reads them back in order with every field", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: filepath.Join(t.TempDir(), "inbox")}
		opening := &dal.InboxMessage{Kind: dal.InboxReceived, MessageID: "om_root", OpensSession: true, Sender: "human", SenderOpenID: "ou_user", SentAt: time.UnixMilli(1796076616186).UTC(), Text: "开工"}
		require.NoError(t, dao.Append("a1", opening))
		require.NoError(t, dao.Append("a1", newReceived("om_2")))
		require.NoError(t, dao.Append("a1", newSent("call1:0")))

		list, offset, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		assert.Equal(t, []*dal.InboxMessage{opening, newReceived("om_2"), newSent("call1:0")}, list)
		info, err := os.Stat(filepath.Join(dao.Dir, "a1.jsonl"))
		require.NoError(t, err)
		assert.Equal(t, info.Size(), offset)
	})
	t.Run("when several messages are appended together, reads them back in order", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		require.NoError(t, dao.Append("a1", newReceived("om_1")))
		require.NoError(t, dao.Append("a1", newSent("call1:0"), newSent("call1:1"), newSent("call1:2")))

		list, offset, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		assert.Equal(t, []string{"om_1", "call1:0", "call1:1", "call1:2"}, inboxMessageIDs(list))
		assert.Equal(t, newSent("call1:2"), list[3])
		info, err := os.Stat(filepath.Join(dao.Dir, "a1.jsonl"))
		require.NoError(t, err)
		assert.Equal(t, info.Size(), offset)
	})
	t.Run("when a line has no kind, reads it as received, and a sent line as sent", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		oldLine := `{"messageId":"om_old","sessionId":"a1","senderOpenId":"ou_user","sentAt":"2026-11-29T08:00:00Z","text":"旧消息"}` + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(dao.Dir, "a1.jsonl"), []byte(oldLine), 0o600))
		require.NoError(t, dao.Append("a1", newSent("call1:0")))

		list, _, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Empty(t, list[0].Kind)
		assert.False(t, list[0].IsSent())
		assert.Equal(t, "旧消息", list[0].Text)
		assert.True(t, list[1].IsSent())
	})
	t.Run("when a sent line an older kow wrote keeps its message id under larkMessageId, reads it as the external message id", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		oldLine := `{"kind":"sent","messageId":"call1:0","sessionId":"a1","sentAt":"2026-11-29T08:00:00Z","text":"MR 已提","larkMessageId":"om_sent"}` + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(dao.Dir, "a1.jsonl"), []byte(oldLine), 0o600))

		list, _, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "om_sent", list[0].ExternalMessageID)
		assert.Equal(t, "MR 已提", list[0].Text)
	})
	t.Run("when reading from an offset, returns only the messages after it and the offset after the last one", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		require.NoError(t, dao.Append("a1", newReceived("om_1")))
		_, first, err := dao.ReadFrom("a1", 0)
		require.NoError(t, err)
		require.NoError(t, dao.Append("a1", newReceived("om_2")))

		list, offset, err := dao.ReadFrom("a1", first)

		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "om_2", list[0].MessageID)
		assert.Greater(t, offset, first)
	})
	t.Run("when the last line is not finished, leaves it and returns the offset before it", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		require.NoError(t, dao.Append("a1", newReceived("om_1")))
		_, complete, err := dao.ReadFrom("a1", 0)
		require.NoError(t, err)
		appendRaw(t, filepath.Join(dao.Dir, "a1.jsonl"), `{"messageId":"om_2"`)

		list, offset, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		assert.Len(t, list, 1)
		assert.Equal(t, complete, offset)
	})
	t.Run("when a line is not JSON, skips it", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		require.NoError(t, os.WriteFile(filepath.Join(dao.Dir, "a1.jsonl"), []byte("not json\n"), 0o600))
		require.NoError(t, dao.Append("a1", newReceived("om_1")))

		list, _, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "om_1", list[0].MessageID)
	})
	t.Run("when nothing was appended under the key, returns no messages and the same offset", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}

		list, offset, err := dao.ReadFrom("a1", 42)

		require.NoError(t, err)
		assert.Empty(t, list)
		assert.Equal(t, int64(42), offset)
	})
	t.Run("when many writers append at once, keeps every line whole", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Go(func() { assert.NoError(t, dao.Append("a1", newReceived(fmt.Sprintf("om_%d", i)))) })
		}
		wg.Wait()

		list, _, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		assert.Len(t, list, 50)
	})
	t.Run("when many writers each append several messages together, keeps the messages of each writer next to each other", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				callID := fmt.Sprintf("call%d", i)
				assert.NoError(t, dao.Append("a1", newSent(callID+":0"), newSent(callID+":1"), newSent(callID+":2")))
			})
		}
		wg.Wait()

		list, _, err := dao.ReadFrom("a1", 0)

		require.NoError(t, err)
		require.Len(t, list, 60)
		for start := 0; start < len(list); start += 3 {
			callID, _, _ := strings.Cut(list[start].MessageID, ":")
			assert.Equal(t, []string{callID + ":0", callID + ":1", callID + ":2"}, inboxMessageIDs(list[start:start+3]))
		}
	})
	t.Run("when the key could name another path, refuses it", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}

		assert.Error(t, dao.Append("../a1", newReceived("om_1")))
		_, _, err := dao.ReadFrom("", 0)
		assert.Error(t, err)
	})
}

func appendRaw(t *testing.T, path, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	defer file.Close()
	_, err = file.WriteString(text)
	require.NoError(t, err)
}

// TestInboxDaoCopyTo covers:
// - when the inbox has files, copies each to the same name in the dir, with only its complete lines, and returns how many
// - when the inbox does not exist, copies nothing and creates no dir
func TestInboxDaoCopyTo(t *testing.T) {
	t.Run("when the inbox has files, copies each to the same name in the dir, with only its complete lines, and returns how many", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: t.TempDir()}
		require.NoError(t, dao.Append("a1", newReceived("om_1")))
		require.NoError(t, dao.Append("a2", newSent("call1:0")))
		file, err := os.OpenFile(filepath.Join(dao.Dir, "a2.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		_, err = file.WriteString(`{"kind":"sent","messageId":"half`)
		require.NoError(t, err)
		require.NoError(t, file.Close())
		dir := filepath.Join(t.TempDir(), "inbox")

		copied, err := dao.CopyTo(dir)

		require.NoError(t, err)
		assert.Equal(t, 2, copied)
		list, _, err := (&dal.InboxDao{Dir: dir}).ReadFrom("a1", 0)
		require.NoError(t, err)
		assert.Equal(t, []string{"om_1"}, inboxMessageIDs(list))
		data, err := os.ReadFile(filepath.Join(dir, "a2.jsonl"))
		require.NoError(t, err)
		assert.NotContains(t, string(data), "half")
		assert.True(t, strings.HasSuffix(string(data), "\n"))
	})
	t.Run("when the inbox does not exist, copies nothing and creates no dir", func(t *testing.T) {
		dao := &dal.InboxDao{Dir: filepath.Join(t.TempDir(), "missing")}
		dir := filepath.Join(t.TempDir(), "inbox")

		copied, err := dao.CopyTo(dir)

		require.NoError(t, err)
		assert.Zero(t, copied)
		assert.NoDirExists(t, dir)
	})
}
