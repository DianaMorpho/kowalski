package service_impl

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const claudeCodeCLI = "claude-code"

type MessageSyncServiceImpl struct {
	MessageRepo      repo.MessageRepo
	InboxRepo        repo.InboxRepo
	SessionLister    SessionLister
	TranscriptReader TranscriptReader
	TurnSendReader   TurnSendReader
	// HeadlessResults gives the answers of the headless sessions of CLIs without a transcript, which do not botmux send.
	HeadlessResults HeadlessResultReader
	// ThreadClaimer binds the sessions of the tasks Kowalski handed to bots as soon as botmux lists them; nil leaves
	// tasks out.
	ThreadClaimer ThreadClaimer
	// TokenRecorder stores what the sessions used, once the tasks are bound to theirs; nil records nothing.
	TokenRecorder TokenRecorder
	Now           func() time.Time
}

// TokenRecorder stores what each session used since botmux was last observed.
type TokenRecorder interface {
	RecordSessionTokens(ctx context.Context, sessions []*model.Session) error
}

// ThreadClaimer binds the bot's session to each task that has none yet.
type ThreadClaimer interface {
	ClaimSessions(ctx context.Context, sessions []*model.Session) ([]*model.ManagedThread, error)
}

// claimThreadsKey and tokenUsageKey are where a failure to bind the tasks' sessions and to record the sessions'
// tokens show among the errors of the sessions.
const (
	claimThreadsKey = "managed-threads"
	tokenUsageKey   = "token-usage"
)

func (impl *MessageSyncServiceImpl) Sync(ctx context.Context, excludedBotAppIDs []string) (*model.SyncReport, error) {
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	if err != nil {
		return nil, err
	}
	report := model.NewSyncReport(unreachableBotAppIDs)
	if impl.ThreadClaimer != nil {
		claimed, err := impl.ThreadClaimer.ClaimSessions(ctx, sessions)
		report.ClaimedThreads = append(report.ClaimedThreads, claimed...)
		if err != nil {
			report.AddError(claimThreadsKey, err)
		}
	}
	if impl.TokenRecorder != nil {
		if err := impl.TokenRecorder.RecordSessionTokens(ctx, sessions); err != nil {
			report.AddError(tokenUsageKey, err)
		}
	}
	for _, session := range selectSessionsToSync(sessions, excludedBotAppIDs) {
		sync, err := impl.syncSession(ctx, session)
		if err != nil {
			report.AddError(session.ID, err)
			continue
		}
		report.AddSession(sync)
	}
	return report, ctx.Err()
}

func (impl *MessageSyncServiceImpl) SyncSession(ctx context.Context, sessionID string) error {
	sessions, _, err := impl.SessionLister.List(ctx)
	if err != nil {
		return err
	}
	session, found := xslices.Find(selectSessionsToSync(sessions, nil), func(s *model.Session) bool { return s.ID == sessionID })
	if !found {
		return nil
	}
	_, err = impl.syncSession(ctx, session)
	return err
}

// syncSession reads what the session wrote since the last sync. A closed session is read once more after it closed, for the
// messages it wrote after the last sync and before it closed; a closed session never read while open is left out.
func (impl *MessageSyncServiceImpl) syncSession(ctx context.Context, session *model.Session) (*model.SessionSync, error) {
	nothingRead := &model.SessionSync{SessionID: session.ID}
	cursor, err := impl.MessageRepo.GetCursor(ctx, session.ID)
	switch {
	case errors.Is(err, model.ErrNotFound) && session.Closed:
		return nothingRead, nil
	case errors.Is(err, model.ErrNotFound):
		cursor = model.NewTranscriptCursor(session.ID)
	case err != nil:
		return nil, err
	}
	if !cursor.NeedsSync(session.Closed) {
		return nothingRead, nil
	}
	transcript, sendsWaiting, err := impl.readSince(ctx, session, cursor)
	if err != nil {
		return nil, err
	}
	if err := impl.takeBotContinuations(ctx, session.ID, transcript); err != nil {
		return nil, err
	}
	cursor.RecordSynced(session.Closed && !sendsWaiting)
	return impl.MessageRepo.SaveSync(ctx, cursor, transcript)
}

// readSince also says whether sends are left waiting for their hooks, since a session read with sends left is not read to the end.
func (impl *MessageSyncServiceImpl) readSince(ctx context.Context, session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, bool, error) {
	if readsClaudeTranscript(session) {
		transcript, err := impl.TranscriptReader.ReadSince(session, cursor)
		return transcript, false, err
	}
	return impl.readBotmuxRecords(ctx, session, cursor)
}

// readBotmuxRecords reads botmux's record of the sends before the sends the hooks recorded, because a hook records a send only
// after botmux recorded it.
func (impl *MessageSyncServiceImpl) readBotmuxRecords(ctx context.Context, session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, bool, error) {
	batch, err := impl.TurnSendReader.ReadSince(session, cursor)
	if err != nil {
		return nil, false, err
	}
	transcript, err := impl.InboxRepo.ReadSince(ctx, session, cursor)
	if err != nil {
		return nil, false, err
	}
	var recordedSends []*model.SessionMessage
	if len(batch.Sends) > 0 {
		recordedSends, err = impl.InboxRepo.ListRecordedSends(ctx, session)
		if err != nil {
			return nil, false, err
		}
	}
	taken := transcript.TakeTurnSends(batch, recordedSends, impl.Now(), session.Closed)
	if err := impl.addHeadlessAnswer(ctx, session, transcript); err != nil {
		return nil, false, err
	}
	cursor.Advance(batch.StartOffset, batch.BytesTaken(taken))
	cursor.TakeTitle(session.Title)
	transcript.Title = session.Title
	return transcript, taken < len(batch.Sends), nil
}

// addHeadlessAnswer adds the answer of a headless session's latest turn; the database keeps it once, however many
// syncs read it again.
func (impl *MessageSyncServiceImpl) addHeadlessAnswer(ctx context.Context, session *model.Session, transcript *model.Transcript) error {
	if session.HeadlessID == "" {
		return nil
	}
	result, err := impl.HeadlessResults.Result(ctx, session.HeadlessID)
	if err != nil {
		return err
	}
	if message, ok := result.Message(session.ID); ok {
		transcript.SessionMessages = append(transcript.SessionMessages, message)
	}
	return nil
}

// takeBotContinuations also reads the message stored before the transcript, which the rest of a bot's message may continue
// when the last sync read only its first part.
func (impl *MessageSyncServiceImpl) takeBotContinuations(ctx context.Context, sessionID string, transcript *model.Transcript) error {
	first := transcript.FirstReceived()
	if first == nil {
		return nil
	}
	previous, err := impl.MessageRepo.LastReceivedMessageBefore(ctx, sessionID, first.At)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return err
	}
	transcript.TakeBotContinuations(previous)
	return nil
}

// SaveTranscript stores what a session of another machine wrote, as its kow node read it there, the way a sync stores
// what it reads on this machine.
func (impl *MessageSyncServiceImpl) SaveTranscript(ctx context.Context, session *model.Session, transcript *model.Transcript) (*model.SessionSync, error) {
	cursor, err := impl.MessageRepo.GetCursor(ctx, session.ID)
	switch {
	case errors.Is(err, model.ErrNotFound):
		cursor = model.NewTranscriptCursor(session.ID)
	case err != nil:
		return nil, err
	}
	transcript.AssignSession(session.ID)
	if err := impl.takeBotContinuations(ctx, session.ID, transcript); err != nil {
		return nil, err
	}
	cursor.TakeTitle(transcript.Title)
	cursor.RecordSynced(session.Closed)
	return impl.MessageRepo.SaveSync(ctx, cursor, transcript)
}

// selectSessionsToSync leaves out agent sub-sessions, so their messages are never graded, summarized or queued, and the
// sessions of other machines, whose kow nodes report their messages.
func selectSessionsToSync(sessions []*model.Session, excludedBotAppIDs []string) []*model.Session {
	return xslices.Reject(sessions, func(s *model.Session) bool {
		return s.IsRemote() || s.IsAgentSubSession() || lacksClaudeTranscript(s) || slices.Contains(excludedBotAppIDs, s.BotAppID)
	})
}

func readsClaudeTranscript(session *model.Session) bool {
	return session.CLI == claudeCodeCLI
}

func lacksClaudeTranscript(session *model.Session) bool {
	return readsClaudeTranscript(session) && session.TranscriptPath == ""
}
