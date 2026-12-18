package model

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const nodeSessionID = "77777777-8888-4999-8aaa-bbbbbbbbbbbb"

// TestValidateNodeID covers:
// - when the id is letters, digits, dots, underscores or dashes, at most 64, takes it
// - when the id is empty, too long or has other characters, returns ErrBadNodeID
func TestValidateNodeID(t *testing.T) {
	t.Run("when the id is letters, digits, dots, underscores or dashes, at most 64, takes it", func(t *testing.T) {
		for _, id := range []string{"devbox", "dev-box_01.lan", strings.Repeat("a", 64)} {
			assert.NoError(t, model.ValidateNodeID(id), id)
		}
	})
	t.Run("when the id is empty, too long or has other characters, returns ErrBadNodeID", func(t *testing.T) {
		for _, id := range []string{"", strings.Repeat("a", 65), "dev box", "dev/box", "开发机"} {
			assert.ErrorIs(t, model.ValidateNodeID(id), model.ErrBadNodeID, id)
		}
	})
}

// TestNodeReport covers:
// - when the report lists its sessions and their transcripts, validates and assigns them to the node, keeping the first of a session listed twice
// - when a transcript is of a session the report does not list, or a session has no id, refuses the report
// - when sessions are gone from the report, drops them, but keeps those of the bots the node could not reach
// - when the node is made from the report, lists each bot of its sessions once, then the bots it could not reach
func TestNodeReport(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("when the report lists its sessions and their transcripts, validates and assigns them to the node, keeping the first of a session listed twice", func(t *testing.T) {
		report := &model.NodeReport{
			NodeID:   "devbox",
			Sessions: []*model.Session{{ID: "b", Title: "first"}, {ID: "a"}, {ID: "b", Title: "second"}},
			Transcripts: map[string]*model.Transcript{
				"a": {HumanMessages: []*model.HumanMessage{{Message: model.Message{SessionID: "spoofed", ID: "h1"}}}},
				"b": nil,
			},
		}

		require.NoError(t, report.Validate())
		report.AssignToNode()

		require.Len(t, report.Sessions, 2)
		assert.Equal(t, "first", report.Sessions[0].Title)
		assert.Equal(t, "devbox", report.Sessions[1].NodeID)
		assert.Equal(t, "a", report.Transcripts["a"].HumanMessages[0].SessionID)
		assert.NotContains(t, report.Transcripts, "b")
	})
	t.Run("when a transcript is of a session the report does not list, or a session has no id, refuses the report", func(t *testing.T) {
		foreign := &model.NodeReport{NodeID: "devbox", Sessions: []*model.Session{{ID: "a"}}, Transcripts: map[string]*model.Transcript{"z": {}}}
		blank := &model.NodeReport{NodeID: "devbox", Sessions: []*model.Session{{ID: ""}}}

		assert.ErrorIs(t, foreign.Validate(), model.ErrForeignTranscript)
		assert.ErrorIs(t, blank.Validate(), model.ErrBadRemoteSession)
	})
	t.Run("when sessions are gone from the report, drops them, but keeps those of the bots the node could not reach", func(t *testing.T) {
		report := &model.NodeReport{NodeID: "devbox", UnreachableBotAppIDs: []string{"cli_cursor"}, Sessions: []*model.Session{{ID: "kept", BotAppID: "cli_codex"}}}
		stored := []*model.Session{{ID: "kept", BotAppID: "cli_codex"}, {ID: "gone", BotAppID: "cli_codex"}, {ID: "unseen", BotAppID: "cli_cursor"}}

		assert.Equal(t, []string{"gone"}, report.DroppedSessionIDs(stored))
	})
	t.Run("when the node is made from the report, lists each bot of its sessions once, then the bots it could not reach", func(t *testing.T) {
		report := &model.NodeReport{
			NodeID: "devbox", Hostname: "devbox-01", UnreachableBotAppIDs: []string{"cli_cursor"},
			Sessions: []*model.Session{{ID: "a", BotAppID: "cli_codex", BotName: "Codex"}, {ID: "b", BotAppID: "cli_codex", BotName: "Codex"}},
		}

		node := report.Node(now)

		assert.Equal(t, []model.NodeBot{{AppID: "cli_codex", Name: "Codex", Reachable: true}, {AppID: "cli_cursor"}}, node.Bots)
		assert.Equal(t, []string{"cli_cursor"}, node.UnreachableBotAppIDs())
		assert.True(t, node.Online(now.Add(2*time.Minute)))
		assert.False(t, node.Online(now.Add(2*time.Minute+time.Second)))
		assert.True(t, node.Listed(now.Add(24*time.Hour)))
		assert.False(t, node.Listed(now.Add(25*time.Hour)))
	})
}

// TestMergeSessions covers:
// - when this machine and a node list the same session, keeps this machine's and adds the node's others after its own
func TestMergeSessions(t *testing.T) {
	t.Run("when this machine and a node list the same session, keeps this machine's and adds the node's others after its own", func(t *testing.T) {
		local := []*model.Session{{ID: "a"}, {ID: "b"}}
		remote := []*model.Session{{ID: "b", NodeID: "devbox"}, {ID: "c", NodeID: "devbox"}}

		merged := model.MergeSessions(local, remote)

		require.Len(t, merged, 3)
		assert.Empty(t, merged[1].NodeID)
		assert.Equal(t, "c", merged[2].ID)
	})
}

// TestNodeCommand covers:
// - when made for a bad node, kind or session id, refuses it
// - when the node of the command gives a result, completes it once: done with what botmux did, or failed with botmux's error
// - when another node gives the result, refuses it and leaves the command pending
// - when the command is still pending, its outcome says the node has not run it yet
func TestNodeCommand(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	newCommand := func(t *testing.T) *model.NodeCommand {
		command, err := model.NewNodeCommand("devbox", model.NodeCommandCloseSession, nodeSessionID, now)
		require.NoError(t, err)
		return command
	}

	t.Run("when made for a bad node, kind or session id, refuses it", func(t *testing.T) {
		_, err := model.NewNodeCommand("dev box", model.NodeCommandCloseSession, nodeSessionID, now)
		assert.ErrorIs(t, err, model.ErrBadNodeID)
		_, err = model.NewNodeCommand("devbox", "reboot", nodeSessionID, now)
		assert.ErrorIs(t, err, model.ErrUnknownNodeCommand)
		_, err = model.NewNodeCommand("devbox", model.NodeCommandResumeSession, "7777", now)
		assert.ErrorIs(t, err, model.ErrBadSessionID)
	})
	t.Run("when the node of the command gives a result, completes it once: done with what botmux did, or failed with botmux's error", func(t *testing.T) {
		done, failed := newCommand(t), newCommand(t)

		require.NoError(t, done.Complete(&model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: true}, now))
		require.NoError(t, failed.Complete(&model.NodeCommandResult{NodeID: "devbox", OK: false, Acted: true, Error: "exit 1"}, now))

		acted, err := done.Outcome()
		require.NoError(t, err)
		assert.True(t, acted)
		acted, err = failed.Outcome()
		assert.False(t, acted)
		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "exit 1")
		assert.ErrorIs(t, done.Complete(&model.NodeCommandResult{NodeID: "devbox", OK: true}, now), model.ErrNodeCommandFinished)
	})
	t.Run("when another node gives the result, refuses it and leaves the command pending", func(t *testing.T) {
		command := newCommand(t)

		assert.ErrorIs(t, command.Complete(&model.NodeCommandResult{NodeID: "gpu", OK: true}, now), model.ErrNodeCommandOfOther)
		assert.Equal(t, model.NodeCommandPending, command.Status)
	})
	t.Run("when the command is still pending, its outcome says the node has not run it yet", func(t *testing.T) {
		_, err := newCommand(t).Outcome()

		assert.ErrorIs(t, err, model.ErrNodeCommandNotRunYet)
	})
}

// TestSessionNeedsTokenReadAfterClose covers:
// - when a session closed after its tokens were read at work, or was active since the read, needs one more read
// - when a closed session was never read, was read after its last activity, or botmux counts its tokens, needs none; an open session needs none of these
func TestSessionNeedsTokenReadAfterClose(t *testing.T) {
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("when a session closed after its tokens were read at work, or was active since the read, needs one more read", func(t *testing.T) {
		closed := &model.Session{Closed: true, LastActivityAt: at}

		assert.True(t, closed.NeedsTokenReadAfterClose(&model.TokenRead{ActivityAt: at, Working: true}))
		assert.True(t, closed.NeedsTokenReadAfterClose(&model.TokenRead{ActivityAt: at.Add(-time.Minute)}))
	})
	t.Run("when a closed session was never read, was read after its last activity, or botmux counts its tokens, needs none; an open session needs none of these", func(t *testing.T) {
		closed := &model.Session{Closed: true, LastActivityAt: at}
		counted := &model.Session{Closed: true, LastActivityAt: at, TokenUsage: &model.SessionTokenUsage{}}
		open := &model.Session{LastActivityAt: at}

		assert.False(t, closed.NeedsTokenReadAfterClose(nil))
		assert.False(t, closed.NeedsTokenReadAfterClose(&model.TokenRead{ActivityAt: at}))
		assert.False(t, counted.NeedsTokenReadAfterClose(&model.TokenRead{ActivityAt: at, Working: true}))
		assert.False(t, open.NeedsTokenReadAfterClose(&model.TokenRead{ActivityAt: at.Add(-time.Minute)}))
	})
}

// TestNodeState covers:
// - when the state is cloned, a change to the clone's cursors leaves the state as it was
// - when botmux no longer lists a session, drops its cursor
func TestNodeState(t *testing.T) {
	t.Run("when the state is cloned, a change to the clone's cursors leaves the state as it was", func(t *testing.T) {
		state := model.NewNodeState()
		state.Cursors["a"] = &model.NodeSessionCursor{Transcript: &model.TranscriptCursor{SessionID: "a", Offset: 10}, TokenRead: &model.TokenRead{}}

		clone := state.Clone()
		clone.Cursors["a"].Transcript.Offset = 99
		clone.Cursors["a"].TokenRead.Working = true
		clone.Cursors["b"] = &model.NodeSessionCursor{}

		assert.Equal(t, int64(10), state.Cursors["a"].Transcript.Offset)
		assert.False(t, state.Cursors["a"].TokenRead.Working)
		assert.NotContains(t, state.Cursors, "b")
	})
	t.Run("when botmux no longer lists a session, drops its cursor", func(t *testing.T) {
		state := model.NewNodeState()
		state.Cursors["kept"], state.Cursors["gone"] = &model.NodeSessionCursor{}, &model.NodeSessionCursor{}

		state.KeepSessions([]*model.Session{{ID: "kept"}})

		assert.Contains(t, state.Cursors, "kept")
		assert.NotContains(t, state.Cursors, "gone")
	})
}
