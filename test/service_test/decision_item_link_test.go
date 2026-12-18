package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeMessageLinkResolver struct {
	links map[string]string
	err   error
	// onResolve runs while the command runs, as when the user acts on the dashboard meanwhile.
	onResolve func()
	calls     [][]string
}

func (r *fakeMessageLinkResolver) ResolveLinks(ctx context.Context, messageIDs []string) (map[string]string, error) {
	r.calls = append(r.calls, messageIDs)
	if r.onResolve != nil {
		r.onResolve()
	}
	if r.err != nil {
		return nil, r.err
	}
	found := map[string]string{}
	for _, id := range messageIDs {
		if link, ok := r.links[id]; ok {
			found[id] = link
		}
	}
	return found, nil
}

// addUnlinkedItem adds a pending item without a message link, whose message the chat app knows by externalID; an empty
// externalID is a message the chat app gave no id.
func (f *itemFixture) addUnlinkedItem(sessionID, messageID, externalID string) {
	f.addPendingItem(sessionID, messageID, model.NeedsDecide)
	f.itemRepo.items[sessionID+"/"+messageID].MessageLink = ""
	f.itemRepo.items[sessionID+"/"+messageID].SessionLink = "https://chat.example.com/session/" + sessionID
	f.messageRepo.sessionMessages[len(f.messageRepo.sessionMessages)-1].ExternalMessageID = externalID
}

func (f *itemFixture) withLinks(links map[string]string) *fakeMessageLinkResolver {
	resolver := &fakeMessageLinkResolver{links: links}
	f.service.MessageLinkResolver = resolver
	return resolver
}

// TestDecisionItemServiceImplLinkMessages covers:
// - when no message link command is configured, links nothing and changes no item
// - when pending items have no message link, asks the command once for their messages by the chat app's ids, keeps the slimmed links on the items, and asks the next round only about a message it found no link for
// - when an item is handled, already has a link or its message has no id of the chat app, the command is not asked about it, and with nothing to ask it does not run
// - when the command fails or times out, returns its error and changes no item
// - when the command returns a link that is not http or https, leaves it out, keeps the other links and returns an error naming the message
// - when the user handles an item while the command runs, the item keeps the user's status and gets no link
// - when an urgent item got its message link, its urgent notice opens the message
func TestDecisionItemServiceImplLinkMessages(t *testing.T) {
	ctx := context.Background()

	t.Run("when no message link command is configured, links nothing and changes no item", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "a", "om_a")

		linked, err := f.service.LinkMessages(ctx)

		require.NoError(t, err)
		assert.Zero(t, linked)
		assert.Empty(t, f.itemRepo.items["s1/a"].MessageLink)
	})
	t.Run("when pending items have no message link, asks the command once for their messages by the chat app's ids, keeps the slimmed links on the items, and asks the next round only about a message it found no link for", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "a", "om_a")
		f.addUnlinkedItem("s2", "b", "om_b")
		f.addUnlinkedItem("s2", "c", "om_c")
		resolver := f.withLinks(map[string]string{
			"om_a": "https://chat.example.com/open?chat_id=c1&chatid=c1&position=3",
			"om_b": " https://chat.example.com/message/om_b ",
		})

		linked, err := f.service.LinkMessages(ctx)
		require.NoError(t, err)
		again, err := f.service.LinkMessages(ctx)
		require.NoError(t, err)

		assert.Equal(t, 2, linked)
		assert.Zero(t, again)
		assert.Equal(t, [][]string{{"om_a", "om_b", "om_c"}, {"om_c"}}, resolver.calls)
		assert.Equal(t, "https://chat.example.com/open?chat_id=c1&position=3", f.itemRepo.items["s1/a"].MessageLink)
		assert.Equal(t, "https://chat.example.com/message/om_b", f.itemRepo.items["s2/b"].MessageLink)
		assert.Empty(t, f.itemRepo.items["s2/c"].MessageLink)
		assert.Equal(t, "https://chat.example.com/open?chat_id=c1&position=3", f.itemRepo.items["s1/a"].SourceLink())
		assert.Equal(t, "https://chat.example.com/session/s2", f.itemRepo.items["s2/c"].SourceLink())
	})
	t.Run("when an item is handled, already has a link or its message has no id of the chat app, the command is not asked about it, and with nothing to ask it does not run", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "handled", "om_handled")
		f.itemRepo.items["s1/handled"].Status = model.DecisionItemHandled
		f.addPendingItem("s1", "linked", model.NeedsDecide)
		f.addUnlinkedItem("s1", "local", "")
		resolver := f.withLinks(map[string]string{"om_handled": "https://chat.example.com/message/om_handled"})

		linked, err := f.service.LinkMessages(ctx)

		require.NoError(t, err)
		assert.Zero(t, linked)
		assert.Empty(t, resolver.calls)
		assert.Empty(t, f.itemRepo.items["s1/handled"].MessageLink)
		assert.Equal(t, "https://example.com/message/linked", f.itemRepo.items["s1/linked"].MessageLink)
	})
	t.Run("when the command fails or times out, returns its error and changes no item", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "a", "om_a")
		resolver := f.withLinks(nil)
		resolver.err = errors.New("message link command links did not finish within 15s")

		linked, err := f.service.LinkMessages(ctx)

		assert.ErrorContains(t, err, "did not finish within 15s")
		assert.Zero(t, linked)
		assert.Empty(t, f.itemRepo.items["s1/a"].MessageLink)
		assert.Equal(t, model.DecisionItemPending, f.status("s1", "a"))
	})
	t.Run("when the command returns a link that is not http or https, leaves it out, keeps the other links and returns an error naming the message", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "a", "om_a")
		f.addUnlinkedItem("s1", "b", "om_b")
		f.addUnlinkedItem("s1", "c", "om_c")
		f.withLinks(map[string]string{
			"om_a": "javascript:alert(1)",
			"om_b": "https://chat.example.com/message/om_b",
			"om_c": "file:///etc/passwd",
		})

		linked, err := f.service.LinkMessages(ctx)

		assert.Equal(t, 1, linked)
		assert.ErrorIs(t, err, model.ErrUnsafeMessageLink)
		assert.ErrorContains(t, err, "message om_a")
		assert.ErrorContains(t, err, "message om_c")
		assert.Empty(t, f.itemRepo.items["s1/a"].MessageLink)
		assert.Empty(t, f.itemRepo.items["s1/c"].MessageLink)
		assert.Equal(t, "https://chat.example.com/message/om_b", f.itemRepo.items["s1/b"].MessageLink)
	})
	t.Run("when the user handles an item while the command runs, the item keeps the user's status and gets no link", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "a", "om_a")
		resolver := f.withLinks(map[string]string{"om_a": "https://chat.example.com/message/om_a"})
		resolver.onResolve = func() {
			_, err := f.service.SetStatus(ctx, "s1", "a", model.DecisionItemHandled)
			require.NoError(t, err)
		}

		linked, err := f.service.LinkMessages(ctx)

		require.NoError(t, err)
		assert.Zero(t, linked)
		assert.Equal(t, model.DecisionItemHandled, f.status("s1", "a"))
		assert.Empty(t, f.itemRepo.items["s1/a"].MessageLink)
	})
	t.Run("when an urgent item got its message link, its urgent notice opens the message", func(t *testing.T) {
		f := newItemFixture()
		f.addUnlinkedItem("s1", "a", "om_a")
		item := f.itemRepo.items["s1/a"]
		item.Urgent, item.MessageAt = true, time.Now().Add(-time.Minute)
		f.withLinks(map[string]string{"om_a": "https://chat.example.com/message/om_a"})

		_, err := f.service.LinkMessages(ctx)
		require.NoError(t, err)
		sent, err := f.service.SendUrgentMessages(ctx)

		require.NoError(t, err)
		assert.Equal(t, 1, sent)
		require.Len(t, f.desktop.notices, 1)
		assert.Equal(t, "https://chat.example.com/message/om_a", f.desktop.notices[0].Link)
	})
}
