package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
)

const (
	remoteSessionA = "11111111-1111-4111-8111-111111111111"
	remoteSessionB = "22222222-2222-4222-8222-222222222222"
)

func newRemoteNodeRepos(t *testing.T) (*repo_impl.RemoteNodeRepoImpl, *repo_impl.NodeCommandRepoImpl) {
	t.Helper()
	db, err := dal.Open(filepath.Join(t.TempDir(), "kowalski.db"))
	require.NoError(t, err)
	require.NoError(t, dal.Migrate(db))
	return &repo_impl.RemoteNodeRepoImpl{DB: db, RemoteNodeDao: &dal.RemoteNodeDao{}},
		&repo_impl.NodeCommandRepoImpl{DB: db, RemoteNodeCommandDao: &dal.RemoteNodeCommandDao{}}
}

func remoteSession(id, nodeID string, lastActivityAt time.Time) *model.Session {
	return &model.Session{
		ID: id, NodeID: nodeID, CLI: "codex-wrapper", BotAppID: "cli_codex", BotName: "Codex", ChatID: "oc_work", ChatType: "group",
		RootMessageID: "om_root", Title: "补单测", Link: "https://chat.example.com/thread", WorkingDirectory: "/work/repo", Liveness: "alive",
		LastActivityAt: lastActivityAt, Task: model.Task{Kind: "working", At: lastActivityAt}, SpawnedAt: lastActivityAt.Add(-time.Hour),
		TokenUsage: &model.SessionTokenUsage{Model: "gpt-5", Totals: model.TokenCounts{Input: 10}},
	}
}

// TestRemoteNodeRepoImpl covers:
// - when a report is saved, lists the node with its bots and the sessions with every field but the tokens
// - when the node reports again, replaces its sessions, keeps when it was first stored, and deletes the dropped ones
// - when sessions of two nodes are stored, lists only those of the nodes asked for and counts each node's
// - when a session was reported, finds its node; for any other session, says not found
// - when a report failed, keeps the error on the node, and the next report clears it
func TestRemoteNodeRepoImpl(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	devbox := func(at time.Time) *model.RemoteNode {
		return &model.RemoteNode{
			ID: "devbox", Hostname: "devbox-01", BotmuxVersion: "3.59.19", LastSeenAt: at, CreatedAt: at, UpdatedAt: at,
			Bots: []model.NodeBot{{AppID: "cli_codex", Name: "Codex", Reachable: true}, {AppID: "cli_cursor"}},
		}
	}

	t.Run("when a report is saved, lists the node with its bots and the sessions with every field but the tokens", func(t *testing.T) {
		nodes, _ := newRemoteNodeRepos(t)

		require.NoError(t, nodes.SaveReport(ctx, devbox(now), []*model.Session{remoteSession(remoteSessionA, "devbox", now)}, nil))

		listed, err := nodes.ListNodes(ctx)
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, "devbox-01", listed[0].Hostname)
		assert.Equal(t, "3.59.19", listed[0].BotmuxVersion)
		assert.Equal(t, []model.NodeBot{{AppID: "cli_codex", Name: "Codex", Reachable: true}, {AppID: "cli_cursor"}}, listed[0].Bots)
		assert.True(t, listed[0].LastSeenAt.Equal(now))
		sessions, err := nodes.ListSessions(ctx, "devbox")
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		want := remoteSession(remoteSessionA, "devbox", now)
		want.TokenUsage = nil
		got := sessions[0]
		assert.True(t, got.LastActivityAt.Equal(want.LastActivityAt))
		assert.True(t, got.SpawnedAt.Equal(want.SpawnedAt))
		assert.True(t, got.Task.At.Equal(want.Task.At))
		got.LastActivityAt, got.SpawnedAt, got.Task.At = want.LastActivityAt, want.SpawnedAt, want.Task.At
		assert.Equal(t, want, got)
	})
	t.Run("when the node reports again, replaces its sessions, keeps when it was first stored, and deletes the dropped ones", func(t *testing.T) {
		nodes, _ := newRemoteNodeRepos(t)
		require.NoError(t, nodes.SaveReport(ctx, devbox(now), []*model.Session{remoteSession(remoteSessionA, "devbox", now), remoteSession(remoteSessionB, "devbox", now)}, nil))
		later := now.Add(time.Minute)
		changed := remoteSession(remoteSessionA, "devbox", later)
		changed.Closed = true

		require.NoError(t, nodes.SaveReport(ctx, devbox(later), []*model.Session{changed}, []string{remoteSessionB}))

		sessions, err := nodes.ListSessions(ctx, "devbox")
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		assert.True(t, sessions[0].Closed)
		listed, err := nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.True(t, listed[0].CreatedAt.Equal(now))
		assert.True(t, listed[0].LastSeenAt.Equal(later))
	})
	t.Run("when sessions of two nodes are stored, lists only those of the nodes asked for and counts each node's", func(t *testing.T) {
		nodes, _ := newRemoteNodeRepos(t)
		require.NoError(t, nodes.SaveReport(ctx, devbox(now), []*model.Session{remoteSession(remoteSessionA, "devbox", now)}, nil))
		other := &model.RemoteNode{ID: "gpu", LastSeenAt: now, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, nodes.SaveReport(ctx, other, []*model.Session{remoteSession(remoteSessionB, "gpu", now)}, nil))

		sessions, err := nodes.ListSessions(ctx, "gpu")
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		assert.Equal(t, "gpu", sessions[0].NodeID)
		none, err := nodes.ListSessions(ctx)
		require.NoError(t, err)
		assert.Empty(t, none)
		counts, err := nodes.CountSessions(ctx)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"devbox": 1, "gpu": 1}, counts)
	})
	t.Run("when a session was reported, finds its node; for any other session, says not found", func(t *testing.T) {
		nodes, _ := newRemoteNodeRepos(t)
		require.NoError(t, nodes.SaveReport(ctx, devbox(now), []*model.Session{remoteSession(remoteSessionA, "devbox", now)}, nil))

		nodeID, err := nodes.FindSessionNode(ctx, remoteSessionA)
		require.NoError(t, err)
		assert.Equal(t, "devbox", nodeID)
		_, err = nodes.FindSessionNode(ctx, remoteSessionB)
		assert.ErrorIs(t, err, model.ErrNotFound)
	})
	t.Run("when a report failed, keeps the error on the node, and the next report clears it", func(t *testing.T) {
		nodes, _ := newRemoteNodeRepos(t)
		require.NoError(t, nodes.SaveReport(ctx, devbox(now), nil, nil))

		require.NoError(t, nodes.SaveError(ctx, "devbox", errors.New("disk full")))

		listed, err := nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.Equal(t, "disk full", listed[0].LastError)
		require.NoError(t, nodes.SaveReport(ctx, devbox(now.Add(time.Minute)), nil, nil))
		listed, err = nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.Empty(t, listed[0].LastError)
	})
}

// TestNodeCommandRepoImpl covers:
// - when a command is queued, lists it as pending for its node only
// - when the same command is queued while one is pending, returns the pending one
// - when a command completed, is no longer pending and keeps its result; queuing it again makes a new one
// - when a second result comes for a completed command, refuses it
// - when the command does not exist, says not found
func TestNodeCommandRepoImpl(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	newCommand := func(t *testing.T, nodeID string, kind model.NodeCommandKind) *model.NodeCommand {
		command, err := model.NewNodeCommand(nodeID, kind, remoteSessionA, now)
		require.NoError(t, err)
		return command
	}

	t.Run("when a command is queued, lists it as pending for its node only", func(t *testing.T) {
		_, commands := newRemoteNodeRepos(t)

		queued, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandCloseSession))

		require.NoError(t, err)
		assert.NotZero(t, queued.ID)
		pending, err := commands.ListPending(ctx, "devbox")
		require.NoError(t, err)
		require.Len(t, pending, 1)
		assert.Equal(t, model.NodeCommandCloseSession, pending[0].Kind)
		assert.Equal(t, remoteSessionA, pending[0].SessionID)
		others, err := commands.ListPending(ctx, "gpu")
		require.NoError(t, err)
		assert.Empty(t, others)
	})
	t.Run("when the same command is queued while one is pending, returns the pending one", func(t *testing.T) {
		_, commands := newRemoteNodeRepos(t)
		first, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandCloseSession))
		require.NoError(t, err)

		second, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandCloseSession))
		require.NoError(t, err)
		resume, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandResumeSession))
		require.NoError(t, err)

		assert.Equal(t, first.ID, second.ID)
		assert.NotEqual(t, first.ID, resume.ID)
	})
	t.Run("when a command completed, is no longer pending and keeps its result; queuing it again makes a new one", func(t *testing.T) {
		_, commands := newRemoteNodeRepos(t)
		queued, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandCloseSession))
		require.NoError(t, err)
		require.NoError(t, queued.Complete(&model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: true}, now.Add(time.Second)))

		require.NoError(t, commands.Complete(ctx, queued))

		stored, err := commands.Get(ctx, queued.ID)
		require.NoError(t, err)
		assert.Equal(t, model.NodeCommandDone, stored.Status)
		assert.True(t, stored.Acted)
		assert.True(t, stored.CompletedAt.Equal(now.Add(time.Second)))
		pending, err := commands.ListPending(ctx, "devbox")
		require.NoError(t, err)
		assert.Empty(t, pending)
		again, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandCloseSession))
		require.NoError(t, err)
		assert.NotEqual(t, queued.ID, again.ID)
	})
	t.Run("when a second result comes for a completed command, refuses it", func(t *testing.T) {
		_, commands := newRemoteNodeRepos(t)
		queued, err := commands.Enqueue(ctx, newCommand(t, "devbox", model.NodeCommandCloseSession))
		require.NoError(t, err)
		first := *queued
		require.NoError(t, first.Complete(&model.NodeCommandResult{NodeID: "devbox", OK: true}, now))
		require.NoError(t, commands.Complete(ctx, &first))
		second := *queued
		require.NoError(t, second.Complete(&model.NodeCommandResult{NodeID: "devbox", OK: false, Error: "late"}, now))

		err = commands.Complete(ctx, &second)

		assert.ErrorIs(t, err, model.ErrNodeCommandFinished)
		stored, err := commands.Get(ctx, queued.ID)
		require.NoError(t, err)
		assert.Equal(t, model.NodeCommandDone, stored.Status)
	})
	t.Run("when the command does not exist, says not found", func(t *testing.T) {
		_, commands := newRemoteNodeRepos(t)

		_, err := commands.Get(ctx, 42)

		assert.ErrorIs(t, err, model.ErrNotFound)
	})
}

// TestNodeStateRepoImpl covers:
// - when the node stored no state, loads an empty one
// - when a state was saved, loads its cursors, last inputs, token reads and pending results, in a file only the user reads
func TestNodeStateRepoImpl(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("when the node stored no state, loads an empty one", func(t *testing.T) {
		state := &repo_impl.NodeStateRepoImpl{NodeStateDao: &dal.NodeStateDao{Path: filepath.Join(t.TempDir(), "node", "cursors.json")}}

		loaded, err := state.Load()

		require.NoError(t, err)
		assert.Empty(t, loaded.Cursors)
		assert.Empty(t, loaded.PendingAcks)
	})
	t.Run("when a state was saved, loads its cursors, last inputs, token reads and pending results, in a file only the user reads", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "node", "cursors.json")
		state := &repo_impl.NodeStateRepoImpl{NodeStateDao: &dal.NodeStateDao{Path: path}}
		saved := model.NewNodeState()
		saved.Cursors[remoteSessionA] = &model.NodeSessionCursor{
			Transcript:  &model.TranscriptCursor{SessionID: remoteSessionA, Offset: 120, InboxOffset: 7, Title: "补单测", FinalSynced: true, UpdatedAt: now},
			LastInputAt: now.Add(-time.Minute),
			TokenRead:   &model.TokenRead{ActivityAt: now.Add(-2 * time.Minute), Working: true},
		}
		saved.Cursors[remoteSessionB] = &model.NodeSessionCursor{Transcript: &model.TranscriptCursor{SessionID: remoteSessionB, Offset: 3, UpdatedAt: now}}
		saved.PendingAcks = []*model.NodeAck{{CommandID: 9, Result: &model.NodeCommandResult{OK: false, Error: "botmux down"}}}

		require.NoError(t, state.Save(saved))
		loaded, err := state.Load()

		require.NoError(t, err)
		a := loaded.Cursors[remoteSessionA]
		assert.Equal(t, int64(120), a.Transcript.Offset)
		assert.Equal(t, int64(7), a.Transcript.InboxOffset)
		assert.Equal(t, "补单测", a.Transcript.Title)
		assert.True(t, a.Transcript.FinalSynced)
		assert.True(t, a.LastInputAt.Equal(now.Add(-time.Minute)))
		require.NotNil(t, a.TokenRead)
		assert.True(t, a.TokenRead.ActivityAt.Equal(now.Add(-2*time.Minute)))
		assert.True(t, a.TokenRead.Working)
		b := loaded.Cursors[remoteSessionB]
		assert.Nil(t, b.TokenRead)
		assert.True(t, b.LastInputAt.IsZero())
		require.Len(t, loaded.PendingAcks, 1)
		assert.Equal(t, int64(9), loaded.PendingAcks[0].CommandID)
		assert.Equal(t, "botmux down", loaded.PendingAcks[0].Result.Error)
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
}
