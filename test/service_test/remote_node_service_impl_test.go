package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	remoteSessionID = "33333333-3333-4333-8333-333333333333"
	localSessionID  = "44444444-4444-4444-8444-444444444444"
)

// remoteFixture runs the hub's services for the nodes on a real database, as kow run does.
type remoteFixture struct {
	now      time.Time
	nodes    *repo_impl.RemoteNodeRepoImpl
	commands *repo_impl.NodeCommandRepoImpl
	messages *repo_impl.MessageRepoImpl
	usage    *usageFixture
	claimer  *fakeThreadClaimer
	waker    *fakeWaker
	service  *service_impl.NodeServiceImpl
}

type fakeWaker struct {
	mu    sync.Mutex
	wakes int
}

func (w *fakeWaker) Wake() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wakes++
}

func (w *fakeWaker) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wakes
}

func newRemoteFixture(t *testing.T) *remoteFixture {
	t.Helper()
	usage := newUsageFixture(t)
	db := usage.usageRepo.DB
	f := &remoteFixture{
		now:      usage.now,
		nodes:    &repo_impl.RemoteNodeRepoImpl{DB: db, RemoteNodeDao: &dal.RemoteNodeDao{}},
		commands: &repo_impl.NodeCommandRepoImpl{DB: db, RemoteNodeCommandDao: &dal.RemoteNodeCommandDao{}},
		messages: &repo_impl.MessageRepoImpl{DB: db, MessageDao: &dal.MessageDao{}},
		usage:    usage,
		claimer:  &fakeThreadClaimer{},
		waker:    &fakeWaker{},
	}
	f.service = &service_impl.NodeServiceImpl{
		RemoteNodeRepo:  f.nodes,
		NodeCommandRepo: f.commands,
		TranscriptSaver: &service_impl.MessageSyncServiceImpl{MessageRepo: f.messages, Now: func() time.Time { return f.now }},
		ThreadClaimer:   f.claimer,
		TokenRecorder:   usage.service,
		Waker:           f.waker,
		Now:             func() time.Time { return f.now },
	}
	return f
}

func codexSession(id string, at time.Time, input int64) *model.Session {
	return &model.Session{
		ID: id, CLI: "codex-wrapper", BotAppID: "cli_codex", BotName: "Codex", ChatID: "oc_work", RootMessageID: "om_root",
		Title: "补单测", Liveness: "alive", LastActivityAt: at, SpawnedAt: at.Add(time.Hour), Task: model.Task{Kind: "working"},
		TokenUsage: &model.SessionTokenUsage{Model: "gpt-5", Totals: model.TokenCounts{Input: input, Output: 10}, Turns: 1},
	}
}

func decideMessage(sessionID, id string, at time.Time) *model.Transcript {
	return &model.Transcript{
		Title: "补单测",
		SessionMessages: []*model.SessionMessage{{
			Message:      model.Message{ID: id, Sender: model.SenderSession, At: at, Text: "选 A 还是 B？", ExternalMessageID: id},
			ResponseKind: "final",
			Needs:        model.NeedsDecide,
		}},
	}
}

// TestNodeServiceImplSync covers:
// - when a node reports a session with its tokens and a message, stores the node, the session, the message and the tokens, binds the tasks, wakes kow run and returns the pending commands
// - when the node reports the same again, stores nothing twice and does not wake kow run
// - when a session is gone from the report, deletes it, unless its bot was out of the node's reach
// - when the node id is bad, a session has no id, or a transcript is of a session the report does not list, refuses the report and stores nothing
// - when storing fails, keeps the error on the node
func TestNodeServiceImplSync(t *testing.T) {
	ctx := context.Background()

	t.Run("when a node reports a session with its tokens and a message, stores the node, the session, the message and the tokens, binds the tasks, wakes kow run and returns the pending commands", func(t *testing.T) {
		f := newRemoteFixture(t)
		f.claimer.claimed = []*model.ManagedThread{{ID: 7}}
		command, err := model.NewNodeCommand("devbox", model.NodeCommandCloseSession, remoteSessionID, f.now)
		require.NoError(t, err)
		_, err = f.commands.Enqueue(ctx, command)
		require.NoError(t, err)

		result, err := f.service.Sync(ctx, &model.NodeReport{
			NodeID: "devbox", Hostname: "devbox-01", BotmuxVersion: "3.59.19",
			Sessions:    []*model.Session{codexSession(remoteSessionID, f.now, 1000)},
			Transcripts: map[string]*model.Transcript{remoteSessionID: decideMessage(remoteSessionID, "om_decide", f.now)},
		})

		require.NoError(t, err)
		assert.Equal(t, 1, result.SyncedMessages)
		assert.Len(t, result.ClaimedThreads, 1)
		require.Len(t, result.Commands, 1)
		assert.Equal(t, model.NodeCommandCloseSession, result.Commands[0].Kind)
		assert.Equal(t, 1, f.waker.count())
		stored, err := f.messages.GetSessionMessage(ctx, remoteSessionID, "om_decide")
		require.NoError(t, err)
		assert.Equal(t, model.NeedsDecide, stored.Needs)
		sessions, err := f.nodes.ListSessions(ctx, "devbox")
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		assert.Equal(t, "devbox", sessions[0].NodeID)
		require.Len(t, f.claimer.sessions, 1)
		assert.Equal(t, "devbox", f.claimer.sessions[0].NodeID)
		assert.Equal(t, int64(1010), f.usage.report(t, model.UsageWindowAll).Summary.Tokens.Total())
		nodes, err := f.service.ListNodes(ctx)
		require.NoError(t, err)
		require.Len(t, nodes, 1)
		assert.True(t, nodes[0].Online)
		assert.Equal(t, 1, nodes[0].Sessions)
		assert.Equal(t, "3.59.19", nodes[0].Node.BotmuxVersion)
	})
	t.Run("when the node reports the same again, stores nothing twice and does not wake kow run", func(t *testing.T) {
		f := newRemoteFixture(t)
		report := func() *model.NodeReport {
			return &model.NodeReport{
				NodeID:      "devbox",
				Sessions:    []*model.Session{codexSession(remoteSessionID, f.now, 1000)},
				Transcripts: map[string]*model.Transcript{remoteSessionID: decideMessage(remoteSessionID, "om_decide", f.now)},
			}
		}
		_, err := f.service.Sync(ctx, report())
		require.NoError(t, err)
		f.now = f.now.Add(10 * time.Second)

		result, err := f.service.Sync(ctx, report())

		require.NoError(t, err)
		assert.Zero(t, result.SyncedMessages)
		assert.Equal(t, 1, f.waker.count())
		assert.Equal(t, int64(1010), f.usage.report(t, model.UsageWindowAll).Summary.Tokens.Total())
	})
	t.Run("when a session is gone from the report, deletes it, unless its bot was out of the node's reach", func(t *testing.T) {
		f := newRemoteFixture(t)
		cursor := codexSession("cursor-session", f.now, 0)
		cursor.BotAppID, cursor.TokenUsage = "cli_cursor", nil
		_, err := f.service.Sync(ctx, &model.NodeReport{
			NodeID:   "devbox",
			Sessions: []*model.Session{codexSession(remoteSessionID, f.now, 1), codexSession("gone", f.now, 1), cursor},
		})
		require.NoError(t, err)

		_, err = f.service.Sync(ctx, &model.NodeReport{
			NodeID: "devbox", UnreachableBotAppIDs: []string{"cli_cursor"},
			Sessions: []*model.Session{codexSession(remoteSessionID, f.now, 1)},
		})

		require.NoError(t, err)
		sessions, err := f.nodes.ListSessions(ctx, "devbox")
		require.NoError(t, err)
		ids := []string{}
		for _, session := range sessions {
			ids = append(ids, session.ID)
		}
		assert.ElementsMatch(t, []string{remoteSessionID, "cursor-session"}, ids)
		nodes, err := f.nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{"cli_cursor"}, nodes[0].UnreachableBotAppIDs())
	})
	t.Run("when the node id is bad, a session has no id, or a transcript is of a session the report does not list, refuses the report and stores nothing", func(t *testing.T) {
		f := newRemoteFixture(t)
		for _, report := range []*model.NodeReport{
			{NodeID: "dev box"},
			{NodeID: ""},
			{NodeID: "devbox", Sessions: []*model.Session{{ID: ""}}},
			{NodeID: "devbox", Sessions: []*model.Session{codexSession(remoteSessionID, f.now, 1)},
				Transcripts: map[string]*model.Transcript{localSessionID: decideMessage(localSessionID, "om_x", f.now)}},
		} {
			_, err := f.service.Sync(ctx, report)
			assert.Error(t, err)
		}
		nodes, err := f.nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.Empty(t, nodes)
		assert.Zero(t, f.waker.count())
	})
	t.Run("when storing fails, keeps the error on the node", func(t *testing.T) {
		f := newRemoteFixture(t)
		_, err := f.service.Sync(ctx, &model.NodeReport{NodeID: "devbox"})
		require.NoError(t, err)
		f.claimer.err = errors.New("tasks table locked")

		_, err = f.service.Sync(ctx, &model.NodeReport{NodeID: "devbox", Sessions: []*model.Session{codexSession(remoteSessionID, f.now, 1)}})

		require.Error(t, err)
		nodes, err := f.nodes.ListNodes(ctx)
		require.NoError(t, err)
		assert.Contains(t, nodes[0].LastError, "tasks table locked")
	})
}

// TestNodeServiceImplAckCommand covers:
// - when the node of the command gives its result, completes the command
// - when another node gives the result, refuses it and keeps the command pending
// - when the command already has its result, refuses a second one
func TestNodeServiceImplAckCommand(t *testing.T) {
	ctx := context.Background()
	queue := func(t *testing.T, f *remoteFixture) *model.NodeCommand {
		command, err := model.NewNodeCommand("devbox", model.NodeCommandResumeSession, remoteSessionID, f.now)
		require.NoError(t, err)
		queued, err := f.commands.Enqueue(ctx, command)
		require.NoError(t, err)
		return queued
	}

	t.Run("when the node of the command gives its result, completes the command", func(t *testing.T) {
		f := newRemoteFixture(t)
		queued := queue(t, f)

		command, err := f.service.AckCommand(ctx, queued.ID, &model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: true})

		require.NoError(t, err)
		assert.Equal(t, model.NodeCommandDone, command.Status)
		stored, err := f.commands.Get(ctx, queued.ID)
		require.NoError(t, err)
		assert.True(t, stored.Acted)
	})
	t.Run("when another node gives the result, refuses it and keeps the command pending", func(t *testing.T) {
		f := newRemoteFixture(t)
		queued := queue(t, f)

		_, err := f.service.AckCommand(ctx, queued.ID, &model.NodeCommandResult{NodeID: "gpu", OK: true})

		assert.ErrorIs(t, err, model.ErrNodeCommandOfOther)
		pending, err := f.commands.ListPending(ctx, "devbox")
		require.NoError(t, err)
		assert.Len(t, pending, 1)
	})
	t.Run("when the command already has its result, refuses a second one", func(t *testing.T) {
		f := newRemoteFixture(t)
		queued := queue(t, f)
		_, err := f.service.AckCommand(ctx, queued.ID, &model.NodeCommandResult{NodeID: "devbox", OK: false, Error: "botmux down"})
		require.NoError(t, err)

		_, err = f.service.AckCommand(ctx, queued.ID, &model.NodeCommandResult{NodeID: "devbox", OK: true})

		assert.ErrorIs(t, err, model.ErrNodeCommandFinished)
	})
}

// TestCompositeSessionLister covers:
// - when this machine and a node list sessions, lists this machine's first and the node's it does not run, with their node
// - when a node stopped reporting a day ago, leaves its sessions out
// - when a node could not reach a bot, adds the bot to those this machine could not reach
// - when this machine's botmux fails, returns its failure
func TestCompositeSessionLister(t *testing.T) {
	ctx := context.Background()

	t.Run("when this machine and a node list sessions, lists this machine's first and the node's it does not run, with their node", func(t *testing.T) {
		f := newRemoteFixture(t)
		local := &fakeSessionLister{sessions: []*model.Session{{ID: localSessionID, Title: "local"}, {ID: "both", Title: "local copy"}}}
		require.NoError(t, f.nodes.SaveReport(ctx, &model.RemoteNode{ID: "devbox", LastSeenAt: f.now},
			[]*model.Session{{ID: remoteSessionID, NodeID: "devbox"}, {ID: "both", NodeID: "devbox", Title: "node copy"}}, nil))
		lister := &service_impl.CompositeSessionLister{Local: local, RemoteNodeRepo: f.nodes, Now: func() time.Time { return f.now }}

		sessions, unreachable, err := lister.List(ctx)

		require.NoError(t, err)
		assert.Empty(t, unreachable)
		require.Len(t, sessions, 3)
		assert.Equal(t, localSessionID, sessions[0].ID)
		assert.Equal(t, "local copy", sessions[1].Title)
		assert.Empty(t, sessions[1].NodeID)
		assert.Equal(t, remoteSessionID, sessions[2].ID)
		assert.Equal(t, "devbox", sessions[2].NodeID)
		assert.Nil(t, sessions[2].TokenUsage)
	})
	t.Run("when a node stopped reporting a day ago, leaves its sessions out", func(t *testing.T) {
		f := newRemoteFixture(t)
		require.NoError(t, f.nodes.SaveReport(ctx, &model.RemoteNode{ID: "devbox", LastSeenAt: f.now.Add(-25 * time.Hour)},
			[]*model.Session{{ID: remoteSessionID, NodeID: "devbox"}}, nil))
		lister := &service_impl.CompositeSessionLister{Local: &fakeSessionLister{}, RemoteNodeRepo: f.nodes, Now: func() time.Time { return f.now }}

		sessions, _, err := lister.List(ctx)

		require.NoError(t, err)
		assert.Empty(t, sessions)
	})
	t.Run("when a node could not reach a bot, adds the bot to those this machine could not reach", func(t *testing.T) {
		f := newRemoteFixture(t)
		require.NoError(t, f.nodes.SaveReport(ctx, &model.RemoteNode{ID: "devbox", LastSeenAt: f.now, Bots: []model.NodeBot{{AppID: "cli_cursor"}}}, nil, nil))
		lister := &service_impl.CompositeSessionLister{Local: &fakeSessionLister{unreachable: []string{"cli_local"}}, RemoteNodeRepo: f.nodes, Now: func() time.Time { return f.now }}

		_, unreachable, err := lister.List(ctx)

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_local", "cli_cursor"}, unreachable)
	})
	t.Run("when this machine's botmux fails, returns its failure", func(t *testing.T) {
		f := newRemoteFixture(t)
		lister := &service_impl.CompositeSessionLister{Local: &fakeSessionLister{err: errors.New("botmux down")}, RemoteNodeRepo: f.nodes, Now: func() time.Time { return f.now }}

		_, _, err := lister.List(ctx)

		assert.EqualError(t, err, "botmux down")
	})
}

// TestCompositeSessionRecycler covers:
// - when the session is this machine's, closes and resumes it through this machine's botmux
// - when the session is a node's and the node runs the command within the wait, returns what the node's botmux did
// - when the node's botmux failed the command, returns its failure
// - when the node does not run the command within the wait, says so and keeps the command for the node's next report
func TestCompositeSessionRecycler(t *testing.T) {
	ctx := context.Background()
	newRecycler := func(f *remoteFixture, local *fakeSessionRecycler, wait time.Duration) *service_impl.CompositeSessionRecycler {
		require.NoError(t, f.nodes.SaveReport(ctx, &model.RemoteNode{ID: "devbox", LastSeenAt: f.now}, []*model.Session{{ID: remoteSessionID, NodeID: "devbox"}}, nil))
		return &service_impl.CompositeSessionRecycler{
			Local: local, RemoteNodeRepo: f.nodes, NodeCommandRepo: f.commands, Wait: wait, Poll: 5 * time.Millisecond, Now: time.Now,
		}
	}
	// node gives the result of the first pending command of the node once one is queued.
	node := func(t *testing.T, f *remoteFixture, result *model.NodeCommandResult) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			for range 400 {
				pending, err := f.commands.ListPending(ctx, "devbox")
				if err == nil && len(pending) > 0 {
					_, _ = f.service.AckCommand(ctx, pending[0].ID, result)
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		return done
	}

	t.Run("when the session is this machine's, closes and resumes it through this machine's botmux", func(t *testing.T) {
		f := newRemoteFixture(t)
		local := &fakeSessionRecycler{running: true, resumable: true}
		recycler := newRecycler(f, local, time.Second)

		closed, err := recycler.CloseSession(ctx, localSessionID)
		require.NoError(t, err)
		resumed, err := recycler.ResumeSession(ctx, localSessionID)
		require.NoError(t, err)

		assert.True(t, closed)
		assert.True(t, resumed)
		assert.Equal(t, []string{localSessionID}, local.closed)
		assert.Equal(t, []string{localSessionID}, local.resumed)
	})
	t.Run("when the session is a node's and the node runs the command within the wait, returns what the node's botmux did", func(t *testing.T) {
		f := newRemoteFixture(t)
		local := &fakeSessionRecycler{}
		recycler := newRecycler(f, local, 2*time.Second)
		done := node(t, f, &model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: true})

		closed, err := recycler.CloseSession(ctx, remoteSessionID)

		<-done
		require.NoError(t, err)
		assert.True(t, closed)
		assert.Empty(t, local.closed)
	})
	t.Run("when the node's botmux failed the command, returns its failure", func(t *testing.T) {
		f := newRemoteFixture(t)
		recycler := newRecycler(f, &fakeSessionRecycler{}, 2*time.Second)
		done := node(t, f, &model.NodeCommandResult{NodeID: "devbox", OK: false, Error: "botmux resume exited with 1"})

		_, err := recycler.ResumeSession(ctx, remoteSessionID)

		<-done
		assert.ErrorIs(t, err, model.ErrBotmuxCallFailed)
		assert.ErrorContains(t, err, "botmux resume exited with 1")
	})
	t.Run("when the node does not run the command within the wait, says so and keeps the command for the node's next report", func(t *testing.T) {
		f := newRemoteFixture(t)
		recycler := newRecycler(f, &fakeSessionRecycler{}, 30*time.Millisecond)

		_, err := recycler.CloseSession(ctx, remoteSessionID)

		assert.ErrorIs(t, err, model.ErrNodeCommandNotRunYet)
		pending, err := f.commands.ListPending(ctx, "devbox")
		require.NoError(t, err)
		require.Len(t, pending, 1)
		assert.Equal(t, remoteSessionID, pending[0].SessionID)
	})
}

// TestHubSkipsRemoteSessionsOnThisMachine covers:
// - when sync lists a node's session, reads nothing of it from this machine's disk and reports no error for it
// - when the usage service records a node's session, takes the tokens the node read and never reads them on this machine
func TestHubSkipsRemoteSessionsOnThisMachine(t *testing.T) {
	ctx := context.Background()

	t.Run("when sync lists a node's session, reads nothing of it from this machine's disk and reports no error for it", func(t *testing.T) {
		f := newSyncFixture()
		f.lister.sessions = []*model.Session{
			{ID: "remote-claude", CLI: "claude-code", NodeID: "devbox", TranscriptPath: "/devbox/only/remote-claude.jsonl"},
			{ID: "remote-codex", CLI: "codex-wrapper", NodeID: "devbox"},
		}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Errors)
		assert.Empty(t, f.reader.cursors)
		assert.Empty(t, f.turnSends.cursors)
		assert.Empty(t, f.inbox.listSessionIDs)
		require.NoError(t, f.service.SyncSession(ctx, "remote-codex"))
		assert.Empty(t, f.turnSends.cursors)
	})
	t.Run("when the usage service records a node's session, takes the tokens the node read and never reads them on this machine", func(t *testing.T) {
		f := newUsageFixture(t)
		reader := newFakeSessionTokenReader()
		f.service.SessionTokenReader = reader
		remote := usageSession("remote", "cli_codex", f.now.Add(time.Hour), 700, 30, 0, 2)
		remote.NodeID = "devbox"
		remoteOpen := &model.Session{ID: "remote-open", NodeID: "devbox", Task: model.Task{Kind: "working"}}
		local := &model.Session{ID: "local-open", Task: model.Task{Kind: "working"}}
		reader.usageMap["local-open"] = &model.SessionTokenUsage{Model: "claude-opus-5-5", Totals: model.TokenCounts{Input: 5}}

		f.record(t, remote, remoteOpen, local)

		assert.ElementsMatch(t, []string{"local-open"}, reader.takeReads())
		assert.Equal(t, int64(735), f.report(t, model.UsageWindowAll).Summary.Tokens.Total())
	})
}
