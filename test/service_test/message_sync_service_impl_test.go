package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

func humanTranscript(ids ...string) *model.Transcript {
	transcript := &model.Transcript{}
	for _, id := range ids {
		transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: model.Message{ID: id}})
	}
	return transcript
}

func newBotmuxSend(externalMessageID, preview string, at time.Time) *model.SessionMessage {
	return &model.SessionMessage{
		Message:      model.Message{ID: externalMessageID, Sender: model.SenderSession, At: at, Text: preview, ExternalMessageID: externalMessageID},
		ResponseKind: "progress",
	}
}

func newHookSend(id, text string, at time.Time) *model.SessionMessage {
	return &model.SessionMessage{
		Message:        model.Message{SessionID: "a1", ID: id, Sender: model.SenderSession, At: at, Text: text},
		MentionOpenIDs: []string{"ou_user"},
		ResponseKind:   "progress",
		Needs:          model.NeedsDecide,
		RaisedHand:     true,
	}
}

type syncFixture struct {
	now       time.Time
	repo      *fakeMessageRepo
	inbox     *fakeInboxRepo
	lister    *fakeSessionLister
	reader    *fakeTranscriptReader
	turnSends *fakeTurnSendReader
	service   *service_impl.MessageSyncServiceImpl
}

func newSyncFixture() *syncFixture {
	f := &syncFixture{
		now:       time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		repo:      newFakeMessageRepo(),
		inbox:     newFakeInboxRepo(),
		lister:    &fakeSessionLister{},
		reader:    &fakeTranscriptReader{results: map[string]*readResult{}, cursors: map[string]model.TranscriptCursor{}},
		turnSends: newFakeTurnSendReader(),
	}
	f.service = &service_impl.MessageSyncServiceImpl{
		MessageRepo:      f.repo,
		InboxRepo:        f.inbox,
		SessionLister:    f.lister,
		TranscriptReader: f.reader,
		TurnSendReader:   f.turnSends,
		Now:              func() time.Time { return f.now },
	}
	return f
}

func (f *syncFixture) addBotmuxSession(id, cli string) {
	f.lister.sessions = append(f.lister.sessions, &model.Session{ID: id, CLI: cli, Title: "botmux title " + id})
}

func (f *syncFixture) addTurnSend(sessionID string, endOffset int64, send *model.SessionMessage) {
	send.SessionID = sessionID
	f.turnSends.sendMap[sessionID] = append(f.turnSends.sendMap[sessionID], &model.TurnSend{Message: send, EndOffset: endOffset})
}

func (f *syncFixture) recordSend(sessionID string, send *model.SessionMessage) {
	f.inbox.sentMap[sessionID] = append(f.inbox.sentMap[sessionID], send)
}

func (f *syncFixture) receive(sessionID, sender string, ids ...string) {
	for _, id := range ids {
		f.inbox.receivedMap[sessionID] = append(f.inbox.receivedMap[sessionID], &model.ReceivedMessage{
			Message: model.Message{SessionID: sessionID, ID: id, Sender: sender, ExternalMessageID: id},
		})
	}
}

func (f *syncFixture) addSession(id string, result *readResult) {
	path := "/transcripts/" + id + ".jsonl"
	f.lister.sessions = append(f.lister.sessions, &model.Session{ID: id, CLI: "claude-code", TranscriptPath: path})
	if result != nil {
		f.reader.results[path] = result
	}
}

func sessionSyncs(report *model.SyncReport) []model.SessionSync {
	syncs := make([]model.SessionSync, 0, len(report.Sessions))
	for _, sync := range report.Sessions {
		syncs = append(syncs, *sync)
	}
	return syncs
}

func storedSessionMessageIDs(repo *fakeMessageRepo) []string {
	ids := []string{}
	for _, m := range repo.sessionMessages {
		ids = append(ids, m.ID)
	}
	return ids
}

// TestMessageSyncServiceImplSync covers:
// - when a session is synced for the first time, stores all messages and reports the counts
// - when the reader finds no new messages, reports no session
// - when a session has a stored cursor, reads from that cursor
// - when a session has no stored cursor, reads with a new cursor and stores it
// - when the reader returns messages that were stored before, reports only the new ones
// - when two sessions use the same message id, stores both
// - when the reader fails for one session, reports its error and still syncs the other sessions
// - when saving one session fails, reports its error and still syncs the other sessions
// - when a Claude Code session has no transcript yet, skips it
// - when a session closed after it was last synced, reads it once more and marks its cursor final
// - when a closed session was already read after it closed, skips it
// - when a closed session was never synced, skips it
// - when a session read after it closed is open again, reads it and clears the final mark
// - when a session that is not Claude Code closed after it was last synced, reads its send record and inbox once more and marks its cursor final
// - when a session closes within the wait after a send its hook did not record, stores the send and marks the cursor final, since all its hooks have run
// - when a session belongs to an excluded bot, skips it
// - when a session is not Claude Code, stores what botmux recorded it sent and what its inbox received
// - when a session is not Claude Code, keeps both the send record offset and the inbox offset in the cursor
// - when a session is not Claude Code, does not read a Claude Code transcript for it
// - when the hook recorded a send botmux recorded, stores botmux's send with the full text, mentions, needs and raised hand the hook recorded
// - when an old send has no recorded send, stores it as botmux recorded it
// - when a young send has no recorded send and the session has recorded sends, stops the send record cursor before it and still moves the inbox offset
// - when the hook records the young send before the next sync, the next sync stores it with what the hook recorded
// - when a young send has no recorded send and the session has none yet, waits for its hook before storing it
// - when botmux recorded no new sends, does not list the recorded sends
// - when the inbox has replies from other bots, stores them and counts them as bot messages
// - when reading a session's inbox fails, reports its error and still syncs the other sessions
// - when reading botmux's record of sends fails, reports its error and still syncs the other sessions
// - when listing the recorded sends fails, reports its error and still syncs the other sessions
// - when botmux daemons could not be read, reports their app ids
// - when listing sessions fails, returns the error
func TestMessageSyncServiceImplSync(t *testing.T) {
	ctx := context.Background()

	t.Run("when a session is synced for the first time, stores all messages and reports the counts", func(t *testing.T) {
		f := newSyncFixture()
		transcript := humanTranscript("u1", "u2")
		transcript.SessionMessages = []*model.SessionMessage{{Message: model.Message{ID: "t1:0"}}}
		transcript.Title = "T1"
		f.addSession("s1", &readResult{transcript: transcript, readBytes: 30})

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "s1", NewHuman: 2, NewSession: 1}}, sessionSyncs(report))
		assert.Empty(t, report.Errors)
		assert.Len(t, f.repo.messages, 3)
		assert.Equal(t, int64(30), f.repo.cursors["s1"].Offset)
		assert.Equal(t, "T1", f.repo.cursors["s1"].Title)
	})
	t.Run("when the reader finds no new messages, reports no session", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", nil)

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Sessions)
		assert.Empty(t, f.repo.messages)
	})
	t.Run("when a session has a stored cursor, reads from that cursor", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", nil)
		f.repo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Offset: 40, Title: "T1"}

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		seen := f.reader.cursors["/transcripts/s1.jsonl"]
		assert.Equal(t, int64(40), seen.Offset)
		assert.Equal(t, "T1", seen.Title)
	})
	t.Run("when a session has no stored cursor, reads with a new cursor and stores it", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", nil)

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		seen := f.reader.cursors["/transcripts/s1.jsonl"]
		assert.Equal(t, "s1", seen.SessionID)
		assert.Zero(t, seen.Offset)
		assert.Contains(t, f.repo.cursors, "s1")
	})
	t.Run("when the reader returns messages that were stored before, reports only the new ones", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1", "u2")})
		f.repo.messages["s1/u1"] = true

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "s1", NewHuman: 1}}, sessionSyncs(report))
	})
	t.Run("when two sessions use the same message id, stores both", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1")})
		f.addSession("s2", &readResult{transcript: humanTranscript("u1")})

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Len(t, report.Sessions, 2)
		assert.Len(t, f.repo.messages, 2)
	})
	t.Run("when the reader fails for one session, reports its error and still syncs the other sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("gone", &readResult{err: fmt.Errorf("open transcript: %w", os.ErrNotExist)})
		f.addSession("s1", &readResult{transcript: humanTranscript("u1")})

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "gone", report.Errors[0].SessionID)
		assert.ErrorIs(t, report.Errors[0].Err, os.ErrNotExist)
		assert.Len(t, f.repo.messages, 1)
		assert.NotContains(t, f.repo.cursors, "gone")
	})
	t.Run("when saving one session fails, reports its error and still syncs the other sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1")})
		f.addSession("s2", &readResult{transcript: humanTranscript("u1")})
		f.addSession("s3", &readResult{transcript: humanTranscript("u1")})
		f.repo.saveErrors["s2"] = errors.New("disk full")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "s1", NewHuman: 1}, {SessionID: "s3", NewHuman: 1}}, sessionSyncs(report))
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "s2", report.Errors[0].SessionID)
		assert.ErrorContains(t, report.Errors[0].Err, "disk full")
	})
	t.Run("when a Claude Code session has no transcript yet, skips it", func(t *testing.T) {
		f := newSyncFixture()
		f.lister.sessions = []*model.Session{{ID: "s1", CLI: "claude-code"}}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Sessions)
		assert.Empty(t, report.Errors)
		assert.Empty(t, f.reader.cursors)
	})
	t.Run("when a session closed after it was last synced, reads it once more and marks its cursor final", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1"), readBytes: 30})
		f.lister.sessions[0].Closed = true
		f.repo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Offset: 20}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "s1", NewHuman: 1}}, sessionSyncs(report))
		assert.Equal(t, int64(20), f.reader.cursors["/transcripts/s1.jsonl"].Offset)
		assert.Equal(t, int64(50), f.repo.cursors["s1"].Offset)
		assert.True(t, f.repo.cursors["s1"].FinalSynced)
	})
	t.Run("when a closed session was already read after it closed, skips it", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1")})
		f.lister.sessions[0].Closed = true
		f.repo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Offset: 20, FinalSynced: true}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Sessions)
		assert.Empty(t, f.reader.cursors)
		assert.Empty(t, f.repo.messages)
	})
	t.Run("when a closed session was never synced, skips it", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1")})
		f.lister.sessions[0].Closed = true

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, f.reader.cursors)
		assert.Empty(t, f.repo.messages)
		assert.Empty(t, f.repo.cursors)
	})
	t.Run("when a session read after it closed is open again, reads it and clears the final mark", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u2")})
		f.repo.cursors["s1"] = &model.TranscriptCursor{SessionID: "s1", Offset: 20, FinalSynced: true}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "s1", NewHuman: 1}}, sessionSyncs(report))
		assert.False(t, f.repo.cursors["s1"].FinalSynced)
	})
	t.Run("when a session that is not Claude Code closed after it was last synced, reads its send record and inbox once more and marks its cursor final", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.lister.sessions[0].Closed = true
		f.repo.cursors["a1"] = &model.TranscriptCursor{SessionID: "a1", Offset: 20, InboxOffset: 1}
		f.addTurnSend("a1", 20, newBotmuxSend("om_old", "开始", f.now.Add(-time.Hour)))
		f.addTurnSend("a1", 50, newBotmuxSend("om_last", "结束", f.now.Add(-5*time.Minute)))
		f.receive("a1", model.SenderHuman, "om_old_reply", "om_reply")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewHuman: 1, NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, int64(20), f.turnSends.cursors["a1"].Offset)
		assert.Equal(t, int64(50), f.repo.cursors["a1"].Offset)
		assert.Equal(t, int64(2), f.repo.cursors["a1"].InboxOffset)
		assert.True(t, f.repo.cursors["a1"].FinalSynced)
		assert.Empty(t, f.reader.cursors)
	})
	t.Run("when a session closes within the wait after a send its hook did not record, stores the send and marks the cursor final, since all its hooks have run", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.lister.sessions[0].Closed = true
		f.repo.cursors["a1"] = &model.TranscriptCursor{SessionID: "a1", Offset: 20}
		f.addTurnSend("a1", 20, newBotmuxSend("om_old", "开始", f.now.Add(-time.Hour)))
		f.addTurnSend("a1", 50, newBotmuxSend("om_last", "结束", f.now.Add(-time.Second)))

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, int64(50), f.repo.cursors["a1"].Offset)
		assert.True(t, f.repo.cursors["a1"].FinalSynced)
	})
	t.Run("when a session belongs to an excluded bot, skips it", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1")})
		f.addSession("s2", &readResult{transcript: humanTranscript("u1")})
		f.lister.sessions[0].BotAppID = "cli_kow"

		report, err := f.service.Sync(ctx, []string{"cli_kow"})

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "s2", NewHuman: 1}}, sessionSyncs(report))
	})
	t.Run("when a session is not Claude Code, stores what botmux recorded it sent and what its inbox received", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addTurnSend("a1", 70, newBotmuxSend("om_sent", "收到", f.now.Add(-time.Minute)))
		f.receive("a1", model.SenderHuman, "om_in1", "om_in2")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewHuman: 2, NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, "botmux title a1", f.repo.cursors["a1"].Title)
	})
	t.Run("when a session is not Claude Code, keeps both the send record offset and the inbox offset in the cursor", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("c1", "codex")
		f.addTurnSend("c1", 70, newBotmuxSend("om_sent", "收到", f.now.Add(-time.Minute)))
		f.receive("c1", model.SenderHuman, "om_in1", "om_in2", "om_in3")

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, int64(70), f.repo.cursors["c1"].Offset)
		assert.Equal(t, int64(3), f.repo.cursors["c1"].InboxOffset)
	})
	t.Run("when a session is not Claude Code, does not read a Claude Code transcript for it", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.lister.sessions[0].TranscriptPath = "/transcripts/a1.jsonl"

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, f.reader.cursors)
		assert.Contains(t, f.turnSends.cursors, "a1")
	})
	t.Run("when the hook recorded a send botmux recorded, stores botmux's send with the full text, mentions, needs and raised hand the hook recorded", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		sentAt := f.now.Add(-time.Minute)
		f.addTurnSend("a1", 60, newBotmuxSend("om_1", "部署完成，请确认…", sentAt))
		f.recordSend("a1", newHookSend("call_1:0", "部署完成，请确认是否上线\n详情见文档", sentAt.Add(2*time.Second)))

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, []*model.SessionMessage{{
			Message: model.Message{
				SessionID: "a1", ID: "om_1", Sender: model.SenderSession, At: sentAt, Text: "部署完成，请确认是否上线\n详情见文档", ExternalMessageID: "om_1",
			},
			MentionOpenIDs: []string{"ou_user"},
			ResponseKind:   "progress",
			Needs:          model.NeedsDecide,
			RaisedHand:     true,
		}}, f.repo.sessionMessages)
		assert.Equal(t, int64(60), f.repo.cursors["a1"].Offset)
	})
	t.Run("when an old send has no recorded send, stores it as botmux recorded it", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		send := newBotmuxSend("om_1", "部署完成", f.now.Add(-time.Minute))
		f.addTurnSend("a1", 60, send)
		want := *send
		f.recordSend("a1", newHookSend("call_0:0", "开始部署", f.now.Add(-10*time.Minute)))

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, []*model.SessionMessage{&want}, f.repo.sessionMessages)
		assert.Equal(t, int64(60), f.repo.cursors["a1"].Offset)
	})
	t.Run("when a young send has no recorded send and the session has recorded sends, stops the send record cursor before it and still moves the inbox offset", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addTurnSend("a1", 40, newBotmuxSend("om_1", "开始部署", f.now.Add(-time.Minute)))
		f.addTurnSend("a1", 90, newBotmuxSend("om_2", "部署完成", f.now.Add(-10*time.Second)))
		f.recordSend("a1", newHookSend("call_1:0", "开始部署", f.now.Add(-58*time.Second)))
		f.receive("a1", model.SenderHuman, "om_in1")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewHuman: 1, NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, []string{"om_1"}, storedSessionMessageIDs(f.repo))
		assert.Equal(t, int64(40), f.repo.cursors["a1"].Offset)
		assert.Equal(t, int64(1), f.repo.cursors["a1"].InboxOffset)
	})
	t.Run("when the hook records the young send before the next sync, the next sync stores it with what the hook recorded", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addTurnSend("a1", 40, newBotmuxSend("om_1", "开始部署", f.now.Add(-time.Minute)))
		f.addTurnSend("a1", 90, newBotmuxSend("om_2", "部署完成", f.now.Add(-10*time.Second)))
		f.recordSend("a1", newHookSend("call_1:0", "开始部署", f.now.Add(-58*time.Second)))
		_, err := f.service.Sync(ctx, nil)
		require.NoError(t, err)
		f.recordSend("a1", newHookSend("call_2:0", "部署完成，请确认", f.now.Add(-8*time.Second)))
		f.now = f.now.Add(5 * time.Second)

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, int64(40), f.turnSends.cursors["a1"].Offset)
		assert.Equal(t, []string{"om_1", "om_2"}, storedSessionMessageIDs(f.repo))
		assert.Equal(t, "部署完成，请确认", f.repo.sessionMessages[1].Text)
		assert.True(t, f.repo.sessionMessages[1].RaisedHand)
		assert.Equal(t, int64(90), f.repo.cursors["a1"].Offset)
	})
	t.Run("when a young send has no recorded send and the session has none yet, waits for its hook before storing it", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addTurnSend("a1", 60, newBotmuxSend("om_1", "部署完成", f.now.Add(-time.Second)))

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, sessionSyncs(report))
		assert.Zero(t, f.repo.cursors["a1"].Offset)
	})
	t.Run("when botmux recorded no new sends, does not list the recorded sends", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.recordSend("a1", newHookSend("call_1:0", "开始部署", f.now.Add(-time.Minute)))
		f.receive("a1", model.SenderHuman, "om_in1")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewHuman: 1}}, sessionSyncs(report))
		assert.Empty(t, f.inbox.listSessionIDs)
	})
	t.Run("when the inbox has replies from other bots, stores them and counts them as bot messages", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.receive("a1", model.SenderHuman, "om_in1")
		f.receive("a1", model.SenderBot, "om_bot1", "om_bot2")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewHuman: 1, NewBot: 2}}, sessionSyncs(report))
		assert.Equal(t, int64(3), f.repo.cursors["a1"].InboxOffset)
	})
	t.Run("when reading a session's inbox fails, reports its error and still syncs the other sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addBotmuxSession("a2", "antigravity")
		f.receive("a1", model.SenderHuman, "om_in1")
		f.receive("a2", model.SenderHuman, "om_in1")
		f.inbox.readErrors["a1"] = errors.New("disk gone")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a2", NewHuman: 1}}, sessionSyncs(report))
		require.Len(t, report.Errors, 1)
		assert.ErrorContains(t, report.Errors[0].Err, "disk gone")
		assert.NotContains(t, f.repo.cursors, "a1")
	})
	t.Run("when reading botmux's record of sends fails, reports its error and still syncs the other sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addBotmuxSession("a2", "antigravity")
		f.receive("a1", model.SenderHuman, "om_in1")
		f.receive("a2", model.SenderHuman, "om_in1")
		f.turnSends.errors["a1"] = errors.New("bad turn sends")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a2", NewHuman: 1}}, sessionSyncs(report))
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "a1", report.Errors[0].SessionID)
		assert.ErrorContains(t, report.Errors[0].Err, "bad turn sends")
		assert.NotContains(t, f.repo.cursors, "a1")
	})
	t.Run("when listing the recorded sends fails, reports its error and still syncs the other sessions", func(t *testing.T) {
		f := newSyncFixture()
		f.addBotmuxSession("a1", "antigravity")
		f.addBotmuxSession("a2", "antigravity")
		f.addTurnSend("a1", 60, newBotmuxSend("om_1", "部署完成", f.now.Add(-time.Minute)))
		f.receive("a2", model.SenderHuman, "om_in1")
		f.inbox.listErr = errors.New("inbox gone")

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a2", NewHuman: 1}}, sessionSyncs(report))
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "a1", report.Errors[0].SessionID)
		assert.ErrorContains(t, report.Errors[0].Err, "inbox gone")
		assert.NotContains(t, f.repo.cursors, "a1")
	})
	t.Run("when botmux daemons could not be read, reports their app ids", func(t *testing.T) {
		f := newSyncFixture()
		f.lister.unreachable = []string{"cli_x"}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"cli_x"}, report.UnreachableBotAppIDs)
	})
	t.Run("when listing sessions fails, returns the error", func(t *testing.T) {
		f := newSyncFixture()
		f.lister.err = fmt.Errorf("run botmux observe: %w", os.ErrNotExist)

		_, err := f.service.Sync(ctx, nil)

		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}

// TestMessageSyncServiceImplSyncHeadless covers:
// - when a headless session is not Claude Code, stores the final answer of its latest turn as a session message, once however many syncs read it
// - when the latest turn of a headless session still runs, stores nothing from it
// - when reading a headless session's result fails, reports its error and still syncs the other sessions
// - when a session is not headless, does not read a headless result for it
// - when a headless session is Claude Code, reads its transcript and no headless result
func TestMessageSyncServiceImplSyncHeadless(t *testing.T) {
	ctx := context.Background()
	finishedAt := time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC)
	newFixture := func() (*syncFixture, *fakeHeadlessResults) {
		f := newSyncFixture()
		results := newFakeHeadlessResults()
		f.service.HeadlessResults = results
		return f, results
	}
	addHeadless := func(f *syncFixture, id, cli string) {
		f.lister.sessions = append(f.lister.sessions, &model.Session{ID: id, CLI: cli, HeadlessID: "hl_" + id, StartedInKowalski: true, Title: "headless " + id})
	}

	t.Run("when a headless session is not Claude Code, stores the final answer of its latest turn as a session message, once however many syncs read it", func(t *testing.T) {
		f, results := newFixture()
		addHeadless(f, "h1", "codex")
		results.resultMap["hl_h1"] = &model.HeadlessResult{TriggerID: "trg_1", Completed: true, Content: "结论", FinishedAt: finishedAt}

		first, err := f.service.Sync(ctx, nil)
		require.NoError(t, err)
		second, err := f.service.Sync(ctx, nil)
		require.NoError(t, err)

		assert.Equal(t, []model.SessionSync{{SessionID: "h1", NewSession: 1}}, sessionSyncs(first))
		assert.Empty(t, second.Sessions)
		require.Len(t, f.repo.sessionMessages, 1)
		assert.Equal(t, &model.SessionMessage{
			Message:      model.Message{SessionID: "h1", ID: "trg_1", Sender: model.SenderSession, At: finishedAt, Text: "结论"},
			ResponseKind: "final",
		}, f.repo.sessionMessages[0])
		assert.Equal(t, "headless h1", f.repo.cursors["h1"].Title)
	})
	t.Run("when the latest turn of a headless session still runs, stores nothing from it", func(t *testing.T) {
		f, results := newFixture()
		addHeadless(f, "h1", "codex")
		results.resultMap["hl_h1"] = &model.HeadlessResult{TriggerID: "trg_1", Content: "partial"}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Sessions)
		assert.Empty(t, f.repo.sessionMessages)
	})
	t.Run("when reading a headless session's result fails, reports its error and still syncs the other sessions", func(t *testing.T) {
		f, results := newFixture()
		addHeadless(f, "h1", "codex")
		addHeadless(f, "h2", "codex")
		results.errMap["hl_h1"] = model.ErrBotmuxCallFailed
		results.resultMap["hl_h2"] = &model.HeadlessResult{TriggerID: "trg_2", Completed: true, Content: "done"}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		require.Len(t, report.Errors, 1)
		assert.Equal(t, "h1", report.Errors[0].SessionID)
		assert.ErrorIs(t, report.Errors[0].Err, model.ErrBotmuxCallFailed)
		assert.Equal(t, []model.SessionSync{{SessionID: "h2", NewSession: 1}}, sessionSyncs(report))
		assert.NotContains(t, f.repo.cursors, "h1")
	})
	t.Run("when a session is not headless, does not read a headless result for it", func(t *testing.T) {
		f, results := newFixture()
		f.addBotmuxSession("c1", "codex")

		_, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, results.calls)
	})
	t.Run("when a headless session is Claude Code, reads its transcript and no headless result", func(t *testing.T) {
		f, results := newFixture()
		f.addSession("h1", &readResult{transcript: humanTranscript("u1"), readBytes: 10})
		f.lister.sessions[0].HeadlessID, f.lister.sessions[0].StartedInKowalski = "hl_h1", true

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, results.calls)
		assert.Equal(t, []model.SessionSync{{SessionID: "h1", NewHuman: 1}}, sessionSyncs(report))
	})
}

// TestMessageSyncServiceImplSyncAgentSubSessions covers:
// - when another agent started a headless session, reads neither its messages nor its headless result and stores nothing for it
// - when another agent started a headless Claude Code session, does not read its transcript
// - when the user started the headless session from the dashboard, syncs it
func TestMessageSyncServiceImplSyncAgentSubSessions(t *testing.T) {
	ctx := context.Background()
	newFixture := func() (*syncFixture, *fakeHeadlessResults) {
		f := newSyncFixture()
		results := newFakeHeadlessResults()
		results.resultMap["hl_a1"] = &model.HeadlessResult{TriggerID: "trg_1", Completed: true, Content: "子任务的结论"}
		f.service.HeadlessResults = results
		return f, results
	}

	t.Run("when another agent started a headless session, reads neither its messages nor its headless result and stores nothing for it", func(t *testing.T) {
		f, results := newFixture()
		f.lister.sessions = []*model.Session{{ID: "a1", CLI: "codex", HeadlessID: "hl_a1"}}
		f.addTurnSend("a1", 10, newBotmuxSend("om_1", "子任务进展", f.now.Add(-time.Hour)))

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Sessions)
		assert.Empty(t, results.calls)
		assert.NotContains(t, f.turnSends.cursors, "a1")
		assert.NotContains(t, f.repo.cursors, "a1")
		assert.Empty(t, f.repo.sessionMessages)
	})
	t.Run("when another agent started a headless Claude Code session, does not read its transcript", func(t *testing.T) {
		f, _ := newFixture()
		f.addSession("a2", &readResult{transcript: humanTranscript("u1"), readBytes: 10})
		f.lister.sessions[0].HeadlessID = "hl_a2"

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Empty(t, report.Sessions)
		assert.Empty(t, f.reader.cursors)
	})
	t.Run("when the user started the headless session from the dashboard, syncs it", func(t *testing.T) {
		f, results := newFixture()
		f.lister.sessions = []*model.Session{{ID: "a1", CLI: "codex", HeadlessID: "hl_a1", StartedInKowalski: true}}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "a1", NewSession: 1}}, sessionSyncs(report))
		assert.Equal(t, []string{"hl_a1"}, results.calls)
	})
}

// TestMessageSyncServiceImplSyncBotContinuations covers:
// - when a bot's message ends with a line continuation, stores the next message, which names no sender, as the bot's
// - when the last sync stored only the first part of the bot's message, stores the rest the next sync reads as the bot's
func TestMessageSyncServiceImplSyncBotContinuations(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 12, 0, 27, 57, 0, time.UTC)
	newParts := func() (*model.BotMessage, *model.HumanMessage) {
		firstPart := &model.BotMessage{Message: model.Message{SessionID: "c1", ID: "b1", Sender: model.SenderBot, At: at, Text: "[来自 Antigravity 的 @mention]\n@Claude\\"}}
		rest := &model.HumanMessage{Message: model.Message{SessionID: "c1", ID: "q1", Sender: model.SenderHuman, At: at.Add(18 * time.Second), Text: "# 任务：修复丢数"}}
		return firstPart, rest
	}

	t.Run("when a bot's message ends with a line continuation, stores the next message, which names no sender, as the bot's", func(t *testing.T) {
		f := newSyncFixture()
		firstPart, rest := newParts()
		f.addSession("c1", &readResult{transcript: &model.Transcript{BotMessages: []*model.BotMessage{firstPart}, HumanMessages: []*model.HumanMessage{rest}}, readBytes: 10})

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "c1", NewBot: 2}}, sessionSyncs(report))
		assert.Empty(t, f.repo.humanMessages)
	})
	t.Run("when the last sync stored only the first part of the bot's message, stores the rest the next sync reads as the bot's", func(t *testing.T) {
		f := newSyncFixture()
		firstPart, rest := newParts()
		f.addSession("c1", &readResult{transcript: &model.Transcript{BotMessages: []*model.BotMessage{firstPart}}, readBytes: 10})
		_, err := f.service.Sync(ctx, nil)
		require.NoError(t, err)
		f.reader.results["/transcripts/c1.jsonl"] = &readResult{transcript: &model.Transcript{HumanMessages: []*model.HumanMessage{rest}}, readBytes: 10}

		report, err := f.service.Sync(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []model.SessionSync{{SessionID: "c1", NewBot: 1}}, sessionSyncs(report))
		assert.Empty(t, f.repo.humanMessages)
		require.Len(t, f.repo.botMessages, 2)
		assert.Equal(t, "q1", f.repo.botMessages[1].ID)
	})
}

// TestMessageSyncServiceImplSyncSession covers:
// - when one session is synced, stores what it wrote since the last sync and reads no other session
// - when botmux does not list the session, or Sync would leave it out, reads nothing
// - when listing the sessions fails, returns the error
func TestMessageSyncServiceImplSyncSession(t *testing.T) {
	ctx := context.Background()
	t.Run("when one session is synced, stores what it wrote since the last sync and reads no other session", func(t *testing.T) {
		f := newSyncFixture()
		f.addSession("s1", &readResult{transcript: humanTranscript("u1"), readBytes: 10})
		f.addSession("s2", &readResult{transcript: humanTranscript("u2"), readBytes: 10})

		err := f.service.SyncSession(ctx, "s1")

		require.NoError(t, err)
		require.Len(t, f.repo.humanMessages, 1)
		assert.Equal(t, "u1", f.repo.humanMessages[0].ID)
		assert.Contains(t, f.repo.cursors, "s1")
		assert.NotContains(t, f.repo.cursors, "s2")
	})
	t.Run("when botmux does not list the session, or Sync would leave it out, reads nothing", func(t *testing.T) {
		f := newSyncFixture()
		f.lister.sessions = append(f.lister.sessions, &model.Session{ID: "s3", CLI: "claude-code"})

		require.NoError(t, f.service.SyncSession(ctx, "gone"))
		require.NoError(t, f.service.SyncSession(ctx, "s3"))
		assert.Empty(t, f.repo.cursors)
	})
	t.Run("when listing the sessions fails, returns the error", func(t *testing.T) {
		f := newSyncFixture()
		f.lister.err = errors.New("observe failed")

		assert.ErrorContains(t, f.service.SyncSession(ctx, "s1"), "observe failed")
	})
}
