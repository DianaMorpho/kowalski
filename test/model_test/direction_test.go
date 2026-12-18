package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

var longAgo = time.Unix(0, 0)

// TestNewDirection covers:
// - when the name is valid, keeps it with the description
// - when the name is empty, returns an error
// - when created, has no sessions and the same created and updated time
func TestNewDirection(t *testing.T) {
	t.Run("when the name is valid, keeps it with the description", func(t *testing.T) {
		d, err := model.NewDirection("billing", "money flows")

		require.NoError(t, err)
		assert.Equal(t, "billing", d.Name)
		assert.Equal(t, "money flows", d.Description)
	})
	t.Run("when the name is empty, returns an error", func(t *testing.T) {
		_, err := model.NewDirection("", "")

		assert.ErrorIs(t, err, model.ErrEmptyName)
	})
	t.Run("when created, has no sessions and the same created and updated time", func(t *testing.T) {
		d, err := model.NewDirection("billing", "")

		require.NoError(t, err)
		assert.Equal(t, []string{}, d.SessionIDs)
		assert.False(t, d.CreatedAt.IsZero())
		assert.Equal(t, d.CreatedAt, d.UpdatedAt)
	})
}

// TestDirectionRename covers:
// - when the name is valid, replaces it and moves the updated time
// - when the name is empty, returns an error and keeps the old name
func TestDirectionRename(t *testing.T) {
	t.Run("when the name is valid, replaces it and moves the updated time", func(t *testing.T) {
		d := &model.Direction{Name: "billing", UpdatedAt: longAgo}

		err := d.Rename("payments")

		require.NoError(t, err)
		assert.Equal(t, "payments", d.Name)
		assert.True(t, d.UpdatedAt.After(longAgo))
	})
	t.Run("when the name is empty, returns an error and keeps the old name", func(t *testing.T) {
		d := &model.Direction{Name: "billing", UpdatedAt: longAgo}

		err := d.Rename("")

		assert.ErrorIs(t, err, model.ErrEmptyName)
		assert.Equal(t, "billing", d.Name)
		assert.Equal(t, longAgo, d.UpdatedAt)
	})
}

// TestDirectionDescribe covers:
// - when called, replaces the description and moves the updated time
func TestDirectionDescribe(t *testing.T) {
	t.Run("when called, replaces the description and moves the updated time", func(t *testing.T) {
		d := &model.Direction{Description: "old", UpdatedAt: longAgo}

		d.Describe("new")

		assert.Equal(t, "new", d.Description)
		assert.True(t, d.UpdatedAt.After(longAgo))
	})
}

// TestDirectionAssign covers:
// - when the ids are new, adds them in sorted order and moves the updated time
// - when an id is already assigned, keeps one copy
func TestDirectionAssign(t *testing.T) {
	t.Run("when the ids are new, adds them in sorted order and moves the updated time", func(t *testing.T) {
		d := &model.Direction{SessionIDs: []string{"sess-2"}, UpdatedAt: longAgo}

		d.Assign("sess-3", "sess-1")

		assert.Equal(t, []string{"sess-1", "sess-2", "sess-3"}, d.SessionIDs)
		assert.True(t, d.UpdatedAt.After(longAgo))
	})
	t.Run("when an id is already assigned, keeps one copy", func(t *testing.T) {
		d := &model.Direction{SessionIDs: []string{"sess-1"}}

		d.Assign("sess-1", "sess-1")

		assert.Equal(t, []string{"sess-1"}, d.SessionIDs)
	})
}

// TestDirectionUnassign covers:
// - when an id is assigned, removes it and moves the updated time
// - when an id is not assigned, keeps the other ids
func TestDirectionUnassign(t *testing.T) {
	t.Run("when an id is assigned, removes it and moves the updated time", func(t *testing.T) {
		d := &model.Direction{SessionIDs: []string{"sess-1", "sess-2"}, UpdatedAt: longAgo}

		d.Unassign("sess-1")

		assert.Equal(t, []string{"sess-2"}, d.SessionIDs)
		assert.True(t, d.UpdatedAt.After(longAgo))
	})
	t.Run("when an id is not assigned, keeps the other ids", func(t *testing.T) {
		d := &model.Direction{SessionIDs: []string{"sess-1"}}

		d.Unassign("sess-9")

		assert.Equal(t, []string{"sess-1"}, d.SessionIDs)
	})
}

// TestMoveSessions covers:
// - when a session is in another direction, removes it there, adds it to the target and returns the move
// - when a session is in no direction, adds it to the target without a move
// - when a session is already in the target, keeps it there without a move
// - when called, returns the target and the directions that lost sessions as changed
func TestMoveSessions(t *testing.T) {
	t.Run("when a session is in another direction, removes it there, adds it to the target and returns the move", func(t *testing.T) {
		target := &model.Direction{ID: 1, Name: "billing"}
		other := &model.Direction{ID: 2, Name: "infra", SessionIDs: []string{"s1", "s2"}}

		got := model.MoveSessions([]string{"s1"}, []*model.Direction{other}, target)

		assert.Equal(t, []string{"s1"}, target.SessionIDs)
		assert.Equal(t, []string{"s2"}, other.SessionIDs)
		assert.Equal(t, []*model.SessionMove{{SessionID: "s1", FromDirection: "infra"}}, got.MovedSessions)
	})
	t.Run("when a session is in no direction, adds it to the target without a move", func(t *testing.T) {
		target := &model.Direction{ID: 1, Name: "billing"}

		got := model.MoveSessions([]string{"s1"}, nil, target)

		assert.Equal(t, []string{"s1"}, target.SessionIDs)
		assert.Empty(t, got.MovedSessions)
	})
	t.Run("when a session is already in the target, keeps it there without a move", func(t *testing.T) {
		target := &model.Direction{ID: 1, Name: "billing", SessionIDs: []string{"s1"}}
		loaded := &model.Direction{ID: 1, Name: "billing", SessionIDs: []string{"s1"}}

		got := model.MoveSessions([]string{"s1"}, []*model.Direction{loaded}, target)

		assert.Equal(t, []string{"s1"}, target.SessionIDs)
		assert.Empty(t, got.MovedSessions)
	})
	t.Run("when called, returns the target and the directions that lost sessions as changed", func(t *testing.T) {
		target := &model.Direction{ID: 1, Name: "billing"}
		lost := &model.Direction{ID: 2, Name: "infra", SessionIDs: []string{"s1"}}
		kept := &model.Direction{ID: 3, Name: "audit", SessionIDs: []string{"s9"}}

		got := model.MoveSessions([]string{"s1"}, []*model.Direction{lost, kept}, target)

		assert.Same(t, target, got.Direction)
		assert.Equal(t, []*model.Direction{target, lost}, got.ChangedDirections)
	})
}

// TestDirectionNotesMessageQuery covers:
// - when built, asks for messages of the direction's sessions newer than its notes, at most 60
func TestDirectionNotesMessageQuery(t *testing.T) {
	t.Run("when built, asks for messages of the direction's sessions newer than its notes, at most 60", func(t *testing.T) {
		covered := model.MessagePosition{At: time.Unix(50, 0), SessionID: "s1", MessageID: "m9"}
		d := &model.Direction{SessionIDs: []string{"s1", "s2"}, NotesCoveredUntil: covered}

		query := d.NotesMessageQuery()

		assert.Equal(t, &model.NotesMessageQuery{SessionIDs: []string{"s1", "s2"}, After: covered, Limit: 60}, query)
	})
}

// TestDirectionRecordNotesWritten covers:
// - when called, covers up to the newest message and changes the update time
// - when messages share the newest send time, covers up to the last of them by session id and message id
// - when a message is before the covered position, keeps the covered position
func TestDirectionRecordNotesWritten(t *testing.T) {
	newMessage := func(sessionID, id string, second int64) *model.Message {
		return &model.Message{SessionID: sessionID, ID: id, At: time.Unix(second, 0)}
	}

	t.Run("when called, covers up to the newest message and changes the update time", func(t *testing.T) {
		d := &model.Direction{UpdatedAt: longAgo}

		d.RecordNotesWritten([]*model.Message{newMessage("s1", "a", 10), newMessage("s1", "b", 30), newMessage("s1", "c", 20)})

		assert.Equal(t, model.MessagePosition{At: time.Unix(30, 0), SessionID: "s1", MessageID: "b"}, d.NotesCoveredUntil)
		assert.True(t, d.UpdatedAt.After(longAgo))
	})
	t.Run("when messages share the newest send time, covers up to the last of them by session id and message id", func(t *testing.T) {
		d := &model.Direction{}

		d.RecordNotesWritten([]*model.Message{newMessage("s2", "a", 30), newMessage("s1", "z", 30), newMessage("s2", "b", 30)})

		assert.Equal(t, model.MessagePosition{At: time.Unix(30, 0), SessionID: "s2", MessageID: "b"}, d.NotesCoveredUntil)
	})
	t.Run("when a message is before the covered position, keeps the covered position", func(t *testing.T) {
		covered := model.MessagePosition{At: time.Unix(50, 0), SessionID: "s1", MessageID: "m"}
		d := &model.Direction{NotesCoveredUntil: covered}

		d.RecordNotesWritten([]*model.Message{newMessage("s1", "a", 10), newMessage("s1", "l", 50)})

		assert.Equal(t, covered, d.NotesCoveredUntil)
	})
}

// TestDirectionAssignNotesFile covers:
// - when the direction has no notes file, keeps the slug and changes the update time
// - when the direction has a notes file, keeps it, so renaming a direction does not move its notes
func TestDirectionAssignNotesFile(t *testing.T) {
	t.Run("when the direction has no notes file, keeps the slug and changes the update time", func(t *testing.T) {
		d := &model.Direction{UpdatedAt: longAgo}

		d.AssignNotesFile("proj")

		assert.Equal(t, "proj", d.NotesFile)
		assert.True(t, d.UpdatedAt.After(longAgo))
	})
	t.Run("when the direction has a notes file, keeps it, so renaming a direction does not move its notes", func(t *testing.T) {
		d := &model.Direction{NotesFile: "old"}

		d.AssignNotesFile("new")

		assert.Equal(t, "old", d.NotesFile)
	})
}
