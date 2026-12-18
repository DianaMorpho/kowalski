package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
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

type fakeSessionObserver struct {
	mu       sync.Mutex
	observed map[string]*model.ObservedSession
	reads    []string
}

func (o *fakeSessionObserver) ReadSession(ctx context.Context, sessionID string) (*model.ObservedSession, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reads = append(o.reads, sessionID)
	if observed, found := o.observed[sessionID]; found {
		return observed, nil
	}
	return &model.ObservedSession{}, nil
}

func (o *fakeSessionObserver) takeReads() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	reads := o.reads
	o.reads = nil
	return reads
}

// fakeContentFiles gives the messages sent from a content file the text textMap keeps for the file.
type fakeContentFiles struct {
	textMap map[string]string
}

func (f *fakeContentFiles) TakeContentFiles(messages []*model.SessionMessage, workingDirectory string) {
	for _, message := range messages {
		if text, found := f.textMap[filepath.Join(workingDirectory, message.ContentFile)]; found && message.ContentFile != "" {
			message.Text = text
		}
	}
}

type ackCall struct {
	commandID int64
	result    model.NodeCommandResult
}

type fakeHub struct {
	reports  []*model.NodeReport
	syncErr  error
	commands []*model.NodeCommand
	acks     []ackCall
	ackErr   error
}

func (h *fakeHub) Health(ctx context.Context) error {
	return nil
}

func (h *fakeHub) Sync(ctx context.Context, report *model.NodeReport) (*model.NodeSyncAnswer, error) {
	h.reports = append(h.reports, report)
	if h.syncErr != nil {
		return nil, h.syncErr
	}
	synced := 0
	for _, transcript := range report.Transcripts {
		synced += transcript.Count()
	}
	return &model.NodeSyncAnswer{SyncedMessages: synced, Commands: slices.Clone(h.commands)}, nil
}

// Ack takes the result like the hub, which answers no more with a command whose result it took.
func (h *fakeHub) Ack(ctx context.Context, commandID int64, result *model.NodeCommandResult) error {
	h.acks = append(h.acks, ackCall{commandID: commandID, result: *result})
	if h.ackErr != nil {
		return h.ackErr
	}
	h.commands = slices.DeleteFunc(h.commands, func(command *model.NodeCommand) bool { return command.ID == commandID })
	return nil
}

func (h *fakeHub) lastReport() *model.NodeReport {
	return h.reports[len(h.reports)-1]
}

type nodeAgentFixture struct {
	now       time.Time
	lister    *fakeSessionLister
	observer  *fakeSessionObserver
	reader    *fakeTranscriptReader
	turnSends *fakeTurnSendReader
	inbox     *fakeInboxRepo
	files     *fakeContentFiles
	recycler  *fakeSessionRecycler
	hub       *fakeHub
	state     *repo_impl.NodeStateRepoImpl
	service   *service_impl.NodeAgentServiceImpl
}

func newNodeAgentFixture(t *testing.T) *nodeAgentFixture {
	t.Helper()
	f := &nodeAgentFixture{
		now:       time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		lister:    &fakeSessionLister{},
		observer:  &fakeSessionObserver{observed: map[string]*model.ObservedSession{}},
		reader:    &fakeTranscriptReader{results: map[string]*readResult{}, cursors: map[string]model.TranscriptCursor{}},
		turnSends: newFakeTurnSendReader(),
		inbox:     newFakeInboxRepo(),
		files:     &fakeContentFiles{textMap: map[string]string{}},
		recycler:  &fakeSessionRecycler{},
		hub:       &fakeHub{},
		state:     &repo_impl.NodeStateRepoImpl{NodeStateDao: &dal.NodeStateDao{Path: filepath.Join(t.TempDir(), "cursors.json")}},
	}
	f.service = &service_impl.NodeAgentServiceImpl{
		NodeID:           "devbox",
		Hostname:         "devbox-01",
		SessionLister:    f.lister,
		SessionObserver:  f.observer,
		TranscriptReader: f.reader,
		TurnSendReader:   f.turnSends,
		InboxRepo:        f.inbox,
		ContentFiles:     f.files,
		Recycler:         f.recycler,
		Hub:              f.hub,
		StateRepo:        f.state,
		BotmuxVersion:    func(context.Context) string { return "3.59.19" },
		Now:              func() time.Time { return f.now },
	}
	return f
}

func (f *nodeAgentFixture) run(t *testing.T) *model.NodeRound {
	t.Helper()
	round, err := f.service.RunRound(context.Background())
	require.NoError(t, err)
	return round
}

func (f *nodeAgentFixture) codexSession(id string) *model.Session {
	session := &model.Session{
		ID: id, CLI: "codex-wrapper", BotAppID: "cli_codex", BotName: "Codex", Title: "补单测", WorkingDirectory: "/work/repo",
		Liveness: "alive", LastActivityAt: f.now.Add(-time.Minute), Task: model.Task{Kind: "working"},
	}
	f.lister.sessions = append(f.lister.sessions, session)
	return session
}

func (f *nodeAgentFixture) send(sessionID string, endOffset int64, message *model.SessionMessage) {
	message.SessionID = sessionID
	f.turnSends.sendMap[sessionID] = append(f.turnSends.sendMap[sessionID], &model.TurnSend{Message: message, EndOffset: endOffset})
}

func decideSend(id string, at time.Time) *model.SessionMessage {
	return &model.SessionMessage{
		Message:      model.Message{ID: id, Sender: model.SenderSession, At: at, Text: "选 A 还是 B？前 4000 字…", ExternalMessageID: id},
		ResponseKind: "final",
	}
}

// TestNodeAgentServiceImplRunRound covers:
// - when a Codex session at work sent a message, reports the session with the tokens botmux observe --session counts, the message with the hook's USER_ACTION and its content file's whole text, and the user's last input from botmux's preview
// - when botmux's preview shows a bot's input, reports it as a bot message, and an input not after the last one taken is reported no more
// - when the inbox recorded the input the preview shows, reports only the inbox's
// - when the hub can not take the report, keeps the cursors, so the next round reports the same messages again
// - when nothing changed since the last report the hub took, reports the sessions without messages
// - when a session is a Claude Code session, reads its transcript; a headless session or a closed one never read is not read
// - when a session closed after its tokens were read at work, reads them once more; a closed session never read is not read
func TestNodeAgentServiceImplRunRound(t *testing.T) {
	t.Run("when a Codex session at work sent a message, reports the session with the tokens botmux observe --session counts, the message with the hook's USER_ACTION and its content file's whole text, and the user's last input from botmux's preview", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		session := f.codexSession(remoteSessionID)
		sentAt := f.now.Add(-time.Minute)
		f.send(remoteSessionID, 100, decideSend("om_decide", sentAt))
		recorded := newHookSend("hook-1", "", sentAt)
		recorded.ExternalMessageID, recorded.ContentFile = "om_decide", "reply.md"
		f.inbox.sentMap[remoteSessionID] = []*model.SessionMessage{recorded}
		f.files.textMap["/work/repo/reply.md"] = "选 A 还是 B？完整正文"
		userAt := f.now.Add(-2 * time.Minute)
		f.observer.observed[remoteSessionID] = &model.ObservedSession{
			TokenUsage: &model.SessionTokenUsage{Model: "gpt-5", Totals: model.TokenCounts{Input: 900, Output: 100}, Turns: 3},
			LastInput:  &model.SessionInput{Text: "帮我补单测", At: userAt},
		}

		round := f.run(t)

		assert.Equal(t, []string{remoteSessionID}, f.observer.takeReads())
		assert.Equal(t, 1, round.TokenReads)
		report := f.hub.lastReport()
		assert.Equal(t, "devbox", report.NodeID)
		assert.Equal(t, "devbox-01", report.Hostname)
		assert.Equal(t, "3.59.19", report.BotmuxVersion)
		require.Len(t, report.Sessions, 1)
		require.NotNil(t, report.Sessions[0].TokenUsage)
		assert.Equal(t, int64(1000), report.Sessions[0].TokenUsage.Totals.Total())
		assert.Nil(t, session.TokenUsage)
		transcript := report.Transcripts[remoteSessionID]
		require.NotNil(t, transcript)
		require.Len(t, transcript.SessionMessages, 1)
		message := transcript.SessionMessages[0]
		assert.Equal(t, "om_decide", message.ExternalMessageID)
		assert.Equal(t, model.NeedsDecide, message.Needs)
		assert.Equal(t, "选 A 还是 B？完整正文", message.Text)
		require.Len(t, transcript.HumanMessages, 1)
		human := transcript.HumanMessages[0]
		assert.Equal(t, "preview:"+remoteSessionID+":"+strconv.FormatInt(userAt.UnixMilli(), 10), human.ID)
		assert.Equal(t, "帮我补单测", human.Text)
		assert.Equal(t, model.SenderHuman, human.Sender)
		assert.Equal(t, 2, round.SentMessages)
		state, err := f.state.Load()
		require.NoError(t, err)
		cursor := state.Cursors[remoteSessionID]
		require.NotNil(t, cursor)
		assert.Equal(t, int64(100), cursor.Transcript.Offset)
		assert.True(t, cursor.LastInputAt.Equal(userAt))
		require.NotNil(t, cursor.TokenRead)
		assert.True(t, cursor.TokenRead.Working)
	})
	t.Run("when botmux's preview shows a bot's input, reports it as a bot message, and an input not after the last one taken is reported no more", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		session := f.codexSession(remoteSessionID)
		session.LastInput = &model.SessionInput{Text: "请 review", At: f.now.Add(-time.Minute), FromBot: true}

		f.run(t)
		f.run(t)

		first := f.hub.reports[0].Transcripts[remoteSessionID]
		require.NotNil(t, first)
		require.Len(t, first.BotMessages, 1)
		assert.Equal(t, model.SenderBot, first.BotMessages[0].Sender)
		assert.Empty(t, first.HumanMessages)
		assert.Nil(t, f.hub.reports[1].Transcripts[remoteSessionID])
	})
	t.Run("when the inbox recorded the input the preview shows, reports only the inbox's", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		session := f.codexSession(remoteSessionID)
		at := f.now.Add(-time.Minute)
		session.LastInput = &model.SessionInput{Text: "用方案 B", At: at.Add(time.Second)}
		f.inbox.receivedMap[remoteSessionID] = []*model.ReceivedMessage{{Message: model.Message{SessionID: remoteSessionID, ID: "om_user", Sender: model.SenderHuman, At: at, Text: "用方案 B"}}}

		f.run(t)

		transcript := f.hub.lastReport().Transcripts[remoteSessionID]
		require.Len(t, transcript.HumanMessages, 1)
		assert.Equal(t, "om_user", transcript.HumanMessages[0].ID)
	})
	t.Run("when the hub can not take the report, keeps the cursors, so the next round reports the same messages again", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		session := f.codexSession(remoteSessionID)
		session.LastInput = &model.SessionInput{Text: "继续", At: f.now.Add(-time.Minute)}
		f.send(remoteSessionID, 100, decideSend("om_decide", f.now.Add(-time.Hour)))
		f.hub.syncErr = errors.New("the hub answered 500")

		_, err := f.service.RunRound(context.Background())

		require.ErrorContains(t, err, "500")
		state, err := f.state.Load()
		require.NoError(t, err)
		assert.Empty(t, state.Cursors)
		f.hub.syncErr = nil
		f.run(t)
		retried := f.hub.lastReport().Transcripts[remoteSessionID]
		require.NotNil(t, retried)
		assert.Len(t, retried.SessionMessages, 1)
		assert.Len(t, retried.HumanMessages, 1)
	})
	t.Run("when nothing changed since the last report the hub took, reports the sessions without messages", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		f.codexSession(remoteSessionID)
		f.send(remoteSessionID, 100, decideSend("om_decide", f.now.Add(-time.Hour)))
		f.run(t)

		round := f.run(t)

		assert.Len(t, f.hub.lastReport().Sessions, 1)
		assert.Empty(t, f.hub.lastReport().Transcripts)
		assert.Zero(t, round.SentMessages)
	})
	t.Run("when a session is a Claude Code session, reads its transcript; a headless session or a closed one never read is not read", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		path := "/home/dev/.claude/projects/repo/claude.jsonl"
		f.lister.sessions = []*model.Session{
			{ID: "claude", CLI: "claude-code", TranscriptPath: path},
			{ID: "headless", CLI: "codex-wrapper", HeadlessID: "hl_1"},
			{ID: "closed", CLI: "codex-wrapper", Closed: true},
		}
		f.reader.results[path] = &readResult{transcript: decideMessage("claude", "m1", f.now), readBytes: 64}
		f.send("headless", 10, decideSend("om_h", f.now))
		f.send("closed", 10, decideSend("om_c", f.now))

		f.run(t)

		report := f.hub.lastReport()
		assert.Len(t, report.Sessions, 3)
		require.Contains(t, report.Transcripts, "claude")
		assert.NotContains(t, report.Transcripts, "headless")
		assert.NotContains(t, report.Transcripts, "closed")
		state, err := f.state.Load()
		require.NoError(t, err)
		assert.Equal(t, int64(64), state.Cursors["claude"].Transcript.Offset)
	})
	t.Run("when a session closed after its tokens were read at work, reads them once more; a closed session never read is not read", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		session := f.codexSession(remoteSessionID)
		f.lister.sessions = append(f.lister.sessions, &model.Session{ID: "old", CLI: "codex-wrapper", Closed: true})
		f.observer.observed[remoteSessionID] = &model.ObservedSession{TokenUsage: &model.SessionTokenUsage{Model: "gpt-5", Totals: model.TokenCounts{Input: 1}}}
		f.run(t)
		assert.Equal(t, []string{remoteSessionID}, f.observer.takeReads())
		session.Closed, session.Task = true, model.Task{Kind: "closed"}

		f.run(t)
		f.run(t)

		assert.Equal(t, []string{remoteSessionID}, f.observer.takeReads())
	})
}

// TestNodeAgentServiceImplCommands covers:
// - when the hub answers with close_session and resume_session, runs them on this machine's botmux and gives the hub each result
// - when botmux fails a command, gives the hub the failure
// - when the hub does not take a result, keeps it, gives it the next round and does not run the command again
func TestNodeAgentServiceImplCommands(t *testing.T) {
	commands := func() []*model.NodeCommand {
		return []*model.NodeCommand{
			{ID: 1, NodeID: "devbox", Kind: model.NodeCommandCloseSession, SessionID: remoteSessionID, Status: model.NodeCommandPending},
			{ID: 2, NodeID: "devbox", Kind: model.NodeCommandResumeSession, SessionID: localSessionID, Status: model.NodeCommandPending},
		}
	}

	t.Run("when the hub answers with close_session and resume_session, runs them on this machine's botmux and gives the hub each result", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		f.recycler.running, f.recycler.resumable = true, false
		f.hub.commands = commands()

		round := f.run(t)

		assert.Equal(t, []string{remoteSessionID}, f.recycler.closed)
		assert.Equal(t, []string{localSessionID}, f.recycler.resumed)
		assert.Equal(t, []ackCall{
			{commandID: 1, result: model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: true}},
			{commandID: 2, result: model.NodeCommandResult{NodeID: "devbox", OK: true, Acted: false}},
		}, f.hub.acks)
		require.Len(t, round.Commands, 2)
		assert.Equal(t, model.NodeCommandDone, round.Commands[0].Status)
	})
	t.Run("when botmux fails a command, gives the hub the failure", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		f.recycler.err = errors.New("botmux delete exited with 1")
		f.hub.commands = commands()[:1]

		f.run(t)

		require.Len(t, f.hub.acks, 1)
		assert.False(t, f.hub.acks[0].result.OK)
		assert.Equal(t, "botmux delete exited with 1", f.hub.acks[0].result.Error)
	})
	t.Run("when the hub does not take a result, keeps it, gives it the next round and does not run the command again", func(t *testing.T) {
		f := newNodeAgentFixture(t)
		f.recycler.running = true
		f.hub.commands = commands()[:1]
		f.hub.ackErr = errors.New("connection reset")

		round := f.run(t)

		assert.Len(t, round.Errors, 1)
		state, err := f.state.Load()
		require.NoError(t, err)
		require.Len(t, state.PendingAcks, 1)
		f.hub.ackErr = nil
		f.hub.acks = nil

		f.run(t)

		assert.Equal(t, []string{remoteSessionID}, f.recycler.closed)
		require.Len(t, f.hub.acks, 1)
		assert.Equal(t, int64(1), f.hub.acks[0].commandID)
		assert.True(t, f.hub.acks[0].result.Acted)
		state, err = f.state.Load()
		require.NoError(t, err)
		assert.Empty(t, state.PendingAcks)
	})
}
