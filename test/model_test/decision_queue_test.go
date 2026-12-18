package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

func newQueueEntry(messageID, needs, status string, urgent bool, direction string) *model.QueueEntry {
	entry := &model.QueueEntry{
		Item:         &model.DecisionItem{SessionID: "s-" + messageID, MessageID: messageID, Needs: needs, Status: status, Urgent: urgent},
		MessageText:  "message " + messageID,
		SessionTitle: "title " + messageID,
	}
	if direction != "" {
		entry.Direction = &model.Direction{Name: direction}
	}
	return entry
}

func entryIDs(queue *model.DecisionQueue) []string {
	return xslices.Map(queue.Entries, func(entry *model.QueueEntry) string { return entry.Item.MessageID })
}

// TestNewQueueQuery covers:
// - when the status is empty, picks the pending items
// - when the status is done, picks the handled and closed items
// - when the status is all, picks every status
// - when the status or the group is unknown, returns ErrUnknownFilter
func TestNewQueueQuery(t *testing.T) {
	t.Run("when the status is empty, picks the pending items", func(t *testing.T) {
		query, err := model.NewQueueQuery("", "", "", false, "")

		require.NoError(t, err)
		assert.Equal(t, []string{model.DecisionItemPending}, query.Statuses)
	})
	t.Run("when the status is done, picks the handled and closed items", func(t *testing.T) {
		query, err := model.NewQueueQuery("done", "", "", false, "")

		require.NoError(t, err)
		assert.Equal(t, []string{model.DecisionItemHandled, model.DecisionItemClosed}, query.Statuses)
	})
	t.Run("when the status is all, picks every status", func(t *testing.T) {
		query, err := model.NewQueueQuery("all", "urgent", " proj ", false, " x ")

		require.NoError(t, err)
		assert.Len(t, query.Statuses, 3)
		assert.Equal(t, "proj", query.Direction)
		assert.Equal(t, "x", query.Text)
	})
	t.Run("when the status or the group is unknown, returns ErrUnknownFilter", func(t *testing.T) {
		_, statusErr := model.NewQueueQuery("open", "", "", false, "")
		_, groupErr := model.NewQueueQuery("", "info", "", false, "")

		assert.ErrorIs(t, statusErr, model.ErrUnknownFilter)
		assert.ErrorIs(t, groupErr, model.ErrUnknownFilter)
	})
}

// TestNewDecisionQueue covers:
// - when an item is urgent, puts it in the urgent group whatever it needs
// - when the query names a group, keeps its entries and still counts every group
// - when the query names a direction, keeps its entries and still counts every direction, the empty name for none
// - when the query asks for the unassigned items, keeps only the items of sessions in no direction
// - when the query has text, keeps the entries whose message, title, direction or summary has it, ignoring case
// - when an entry has another status than the query picks, leaves it out of the entries and the counts
func TestNewDecisionQueue(t *testing.T) {
	entries := func() []*model.QueueEntry {
		return []*model.QueueEntry{
			newQueueEntry("m1", model.NeedsDecide, model.DecisionItemPending, true, "proj"),
			newQueueEntry("m2", model.NeedsReview, model.DecisionItemPending, false, "proj"),
			newQueueEntry("m3", model.NeedsDecide, model.DecisionItemPending, false, ""),
			newQueueEntry("m4", model.NeedsTrack, model.DecisionItemHandled, false, "ops"),
		}
	}
	pending := []string{model.DecisionItemPending}

	t.Run("when an item is urgent, puts it in the urgent group whatever it needs", func(t *testing.T) {
		queue := model.NewDecisionQueue(entries(), &model.QueueQuery{Statuses: pending, Group: model.QueueGroupUrgent})

		assert.Equal(t, []string{"m1"}, entryIDs(queue))
	})
	t.Run("when the query names a group, keeps its entries and still counts every group", func(t *testing.T) {
		queue := model.NewDecisionQueue(entries(), &model.QueueQuery{Statuses: pending, Group: model.NeedsDecide})

		assert.Equal(t, []string{"m3"}, entryIDs(queue))
		assert.Equal(t, map[string]int{"urgent": 1, "review": 1, "decide": 1}, queue.GroupCounts)
	})
	t.Run("when the query names a direction, keeps its entries and still counts every direction, the empty name for none", func(t *testing.T) {
		queue := model.NewDecisionQueue(entries(), &model.QueueQuery{Statuses: pending, Direction: "proj"})

		assert.Equal(t, []string{"m1", "m2"}, entryIDs(queue))
		assert.Equal(t, map[string]int{"proj": 2, "": 1}, queue.DirectionCounts)
		assert.Equal(t, map[string]int{"urgent": 1, "review": 1}, queue.GroupCounts)
	})
	t.Run("when the query asks for the unassigned items, keeps only the items of sessions in no direction", func(t *testing.T) {
		queue := model.NewDecisionQueue(entries(), &model.QueueQuery{Statuses: pending, Unassigned: true})

		assert.Equal(t, []string{"m3"}, entryIDs(queue))
	})
	t.Run("when the query has text, keeps the entries whose message, title, direction or summary has it, ignoring case", func(t *testing.T) {
		list := entries()
		list[1].Item.Summary = &model.DecisionSummary{DecisionSummaryContent: model.DecisionSummaryContent{Title: "Ship it", Ask: "Merge MR?"}}

		byMessage := model.NewDecisionQueue(list, &model.QueueQuery{Statuses: pending, Text: "MESSAGE M3"})
		bySummary := model.NewDecisionQueue(list, &model.QueueQuery{Statuses: pending, Text: "merge mr"})
		byDirection := model.NewDecisionQueue(list, &model.QueueQuery{Statuses: pending, Text: "PROJ"})

		assert.Equal(t, []string{"m3"}, entryIDs(byMessage))
		assert.Equal(t, []string{"m2"}, entryIDs(bySummary))
		assert.Equal(t, []string{"m1", "m2"}, entryIDs(byDirection))
	})
	t.Run("when an entry has another status than the query picks, leaves it out of the entries and the counts", func(t *testing.T) {
		queue := model.NewDecisionQueue(entries(), &model.QueueQuery{Statuses: pending})

		assert.NotContains(t, entryIDs(queue), "m4")
		assert.Zero(t, queue.GroupCounts[model.NeedsTrack])
		assert.Zero(t, queue.DirectionCounts["ops"])
	})
}

// TestDecisionItemSetStatusByUser covers:
// - when the user marks a pending item handled or closed, takes the status
// - when the user puts a handled item back, makes it pending and records when
// - when the status is unknown, returns ErrUnknownStatus and keeps the item
// - when the item already has the status, changes nothing
func TestDecisionItemSetStatusByUser(t *testing.T) {
	t.Run("when the user marks a pending item handled or closed, takes the status", func(t *testing.T) {
		handled := &model.DecisionItem{Status: model.DecisionItemPending}
		closed := &model.DecisionItem{Status: model.DecisionItemPending}

		require.NoError(t, handled.SetStatusByUser(model.DecisionItemHandled))
		require.NoError(t, closed.SetStatusByUser(model.DecisionItemClosed))

		assert.Equal(t, model.DecisionItemHandled, handled.Status)
		assert.Equal(t, model.DecisionItemClosed, closed.Status)
		assert.False(t, handled.UpdatedAt.IsZero())
	})
	t.Run("when the user puts a handled item back, makes it pending and records when", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemHandled}

		require.NoError(t, item.SetStatusByUser(model.DecisionItemPending))

		assert.Equal(t, model.DecisionItemPending, item.Status)
		assert.WithinDuration(t, time.Now(), item.ReopenedAt, time.Second)
	})
	t.Run("when the status is unknown, returns ErrUnknownStatus and keeps the item", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending}

		err := item.SetStatusByUser("done")

		assert.ErrorIs(t, err, model.ErrUnknownStatus)
		assert.Equal(t, model.DecisionItemPending, item.Status)
	})
	t.Run("when the item already has the status, changes nothing", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending}

		require.NoError(t, item.SetStatusByUser(model.DecisionItemPending))

		assert.True(t, item.ReopenedAt.IsZero())
		assert.True(t, item.UpdatedAt.IsZero())
	})
}

// TestDecisionItemUpdateStatusAfterReopen covers:
// - when the user wrote only before the item was reopened, keeps it pending
// - when the user wrote after the item was reopened, marks it handled
// - when the session closed, keeps a reopened item pending
func TestDecisionItemUpdateStatusAfterReopen(t *testing.T) {
	reopened := func() *model.DecisionItem {
		return &model.DecisionItem{Status: model.DecisionItemPending, MessageAt: time.Unix(100, 0), ReopenedAt: time.Unix(300, 0)}
	}

	t.Run("when the user wrote only before the item was reopened, keeps it pending", func(t *testing.T) {
		item := reopened()

		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(200, 0)})

		assert.Equal(t, model.DecisionItemPending, item.Status)
	})
	t.Run("when the user wrote after the item was reopened, marks it handled", func(t *testing.T) {
		item := reopened()

		item.UpdateStatus(model.SessionActivity{LastHumanAt: time.Unix(400, 0)})

		assert.Equal(t, model.DecisionItemHandled, item.Status)
	})
	t.Run("when the session closed, keeps a reopened item pending", func(t *testing.T) {
		item := reopened()

		item.UpdateStatus(model.SessionActivity{Closed: true})

		assert.Equal(t, model.DecisionItemPending, item.Status)
	})
}

// TestDecisionItemWaiting covers:
// - when the item is pending, counts from its message to now
// - when the item left the queue, counts from its message to when it left
func TestDecisionItemWaiting(t *testing.T) {
	t.Run("when the item is pending, counts from its message to now", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemPending, MessageAt: time.Unix(100, 0), UpdatedAt: time.Unix(150, 0)}

		assert.Equal(t, 200*time.Second, item.Waiting(time.Unix(300, 0)))
	})
	t.Run("when the item left the queue, counts from its message to when it left", func(t *testing.T) {
		item := &model.DecisionItem{Status: model.DecisionItemHandled, MessageAt: time.Unix(100, 0), UpdatedAt: time.Unix(150, 0)}

		assert.Equal(t, 50*time.Second, item.Waiting(time.Unix(300, 0)))
	})
}

// TestObsidianNoteURL covers:
// - when the vault and the slug are set, opens directions/<slug> in the vault, escaping spaces as %20 and slashes
// - when the direction has no notes file yet, returns empty
func TestObsidianNoteURL(t *testing.T) {
	t.Run("when the vault and the slug are set, opens directions/<slug> in the vault, escaping spaces as %20 and slashes", func(t *testing.T) {
		assert.Equal(t, "obsidian://open?vault=My%20Notes&file=directions%2Fbilling-%E6%8E%A5%E5%85%A5", model.ObsidianNoteURL("My Notes", "billing-接入"))
	})
	t.Run("when the direction has no notes file yet, returns empty", func(t *testing.T) {
		assert.Empty(t, model.ObsidianNoteURL("notes", ""))
	})
}

// TestConfigObsidianVaultName covers:
// - when the config names the vault, returns that name
// - when the config does not name the vault, returns the folder name of the notes vault
func TestConfigObsidianVaultName(t *testing.T) {
	t.Run("when the config names the vault, returns that name", func(t *testing.T) {
		assert.Equal(t, "Work", (&model.Config{ObsidianVault: "Work", NotesDir: "/x/notes"}).ObsidianVaultName("/home"))
	})
	t.Run("when the config does not name the vault, returns the folder name of the notes vault", func(t *testing.T) {
		assert.Equal(t, "kow-notes", (&model.Config{NotesDir: "/x/kow-notes"}).ObsidianVaultName("/home"))
		assert.Equal(t, "notes", (&model.Config{}).ObsidianVaultName("/home"))
	})
}

// TestQueueEntryReplyChannel covers:
// - when the session runs an open task, the dashboard answers through Kowalski in the task's thread and can reply
// - when the session's task is closed or it runs none, the dashboard answers as the session allows
func TestQueueEntryReplyChannel(t *testing.T) {
	chat := &model.Session{ID: "s1", ChatType: "group"}
	t.Run("when the session runs an open task, the dashboard answers through Kowalski in the task's thread and can reply", func(t *testing.T) {
		entry := &model.QueueEntry{Item: &model.DecisionItem{}, Session: chat, Task: &model.ManagedThread{Status: model.ManagedThreadWaitingUser}}

		channel := entry.ReplyChannel()

		assert.Equal(t, model.ReplyManagedThread, channel.Mode)
		assert.True(t, channel.CanReply())
	})
	t.Run("when the session's task is closed or it runs none, the dashboard answers as the session allows", func(t *testing.T) {
		closed := &model.QueueEntry{Item: &model.DecisionItem{}, Session: chat, Task: &model.ManagedThread{Status: model.ManagedThreadClosed}}
		none := &model.QueueEntry{Item: &model.DecisionItem{}, Session: chat}

		assert.Equal(t, model.ReplyOpenOnly, closed.ReplyChannel().Mode)
		assert.Equal(t, model.ReplyOpenOnly, none.ReplyChannel().Mode)
		assert.False(t, none.ReplyChannel().CanReply())
	})
}
