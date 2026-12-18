package service_impl

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// previewInputSkew is how far apart an input the inbox recorded and botmux's preview of it may be and still be one
// message.
const previewInputSkew = 5 * time.Second

// HubClient talks to the kow a node reports to.
type HubClient interface {
	// Health returns an error when the hub does not answer or refuses the node's token.
	Health(ctx context.Context) error
	Sync(ctx context.Context, report *model.NodeReport) (*model.NodeSyncAnswer, error)
	// Ack returns model.ErrNodeCommandFinished when the hub already has the command's result.
	Ack(ctx context.Context, commandID int64, result *model.NodeCommandResult) error
}

// SessionObserver reads what botmux shows of one session on its own.
type SessionObserver interface {
	ReadSession(ctx context.Context, sessionID string) (*model.ObservedSession, error)
}

// ContentFileReader gives the messages botmux sent from a content file the text of the file.
type ContentFileReader interface {
	TakeContentFiles(messages []*model.SessionMessage, workingDirectory string)
}

type NodeAgentServiceImpl struct {
	NodeID           string
	Hostname         string
	SessionLister    SessionLister
	SessionObserver  SessionObserver
	TranscriptReader TranscriptReader
	TurnSendReader   TurnSendReader
	// InboxRepo is the inbox the hooks of a Kowalski home on this machine write, empty when it has none.
	InboxRepo     repo.InboxRepo
	ContentFiles  ContentFileReader
	Recycler      SessionRecycler
	Hub           HubClient
	StateRepo     repo.NodeStateRepo
	BotmuxVersion func(ctx context.Context) string
	Now           func() time.Time
}

func (impl *NodeAgentServiceImpl) CheckHub(ctx context.Context) error {
	return impl.Hub.Health(ctx)
}

func (impl *NodeAgentServiceImpl) RunRound(ctx context.Context) (*model.NodeRound, error) {
	state, err := impl.StateRepo.Load()
	if err != nil {
		return nil, err
	}
	round := &model.NodeRound{}
	if impl.giveResults(ctx, state, round) {
		if err := impl.StateRepo.Save(state); err != nil {
			return round, err
		}
	}
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	if err != nil {
		return round, err
	}
	next := state.Clone()
	sessions = impl.readTokens(ctx, sessions, next, round)
	report := &model.NodeReport{
		NodeID:               impl.NodeID,
		Hostname:             impl.Hostname,
		BotmuxVersion:        impl.BotmuxVersion(ctx),
		UnreachableBotAppIDs: unreachableBotAppIDs,
		Sessions:             sessions,
		Transcripts:          map[string]*model.Transcript{},
	}
	for _, session := range sessions {
		transcript, err := impl.readSession(ctx, session, next)
		if err != nil {
			round.Errors = append(round.Errors, fmt.Errorf("session %s: %w", session.ID, err))
			continue
		}
		if transcript != nil {
			report.Transcripts[session.ID] = transcript
			round.SentMessages += transcript.Count()
		}
	}
	round.Sessions = len(sessions)
	answer, err := impl.Hub.Sync(ctx, report)
	if err != nil {
		return round, fmt.Errorf("report to the hub: %w", err)
	}
	round.SyncedMessages = answer.SyncedMessages
	next.KeepSessions(sessions)
	if err := impl.StateRepo.Save(next); err != nil {
		return round, err
	}
	if impl.runCommands(ctx, answer.Commands, next, round) {
		return round, impl.StateRepo.Save(next)
	}
	return round, nil
}

// readTokens reads the tokens of the sessions that need a read, at most sessionTokenReadLimit, four at a time, and
// returns the sessions with the tokens and the last input it read. A read that fails leaves the session as botmux
// listed it, and the failure among the round's errors.
func (impl *NodeAgentServiceImpl) readTokens(ctx context.Context, sessions []*model.Session, state *model.NodeState, round *model.NodeRound) []*model.Session {
	toRead := model.SelectTokenReads(sessions, func(session *model.Session) bool {
		cursor, _ := state.Cursor(session.ID)
		return session.NeedsTokenRead(cursor.TokenRead) || session.NeedsTokenReadAfterClose(cursor.TokenRead)
	}, sessionTokenReadLimit)
	observed := make([]*model.ObservedSession, len(toRead))
	errs := make([]error, len(toRead))
	var group errgroup.Group
	group.SetLimit(sessionTokenReadWorkers)
	for i, session := range toRead {
		group.Go(func() error {
			observed[i], errs[i] = impl.SessionObserver.ReadSession(ctx, session.ID)
			return nil
		})
	}
	_ = group.Wait()
	read := map[string]*model.ObservedSession{}
	for i, session := range toRead {
		if errs[i] != nil {
			round.Errors = append(round.Errors, errs[i])
			continue
		}
		read[session.ID] = observed[i]
	}
	result := make([]*model.Session, 0, len(sessions))
	for _, session := range sessions {
		seen, found := read[session.ID]
		if !found {
			result = append(result, session)
			continue
		}
		taken := *session
		if seen.LastInput != nil && (taken.LastInput == nil || seen.LastInput.At.After(taken.LastInput.At)) {
			taken.LastInput = seen.LastInput
		}
		if seen.TokenUsage != nil {
			taken.TokenUsage = seen.TokenUsage
			cursor := impl.cursor(state, session.ID)
			tokenRead := taken.TokenRead()
			cursor.TokenRead = &tokenRead
			round.TokenReads++
		}
		result = append(result, &taken)
	}
	return result
}

func (impl *NodeAgentServiceImpl) cursor(state *model.NodeState, sessionID string) *model.NodeSessionCursor {
	cursor, created := state.Cursor(sessionID)
	if created {
		state.Cursors[sessionID] = cursor
	}
	return cursor
}

// readSession reads what the session wrote since the last report the hub took, and returns nil when there is nothing
// to report. Like a sync on the hub's own machine, it leaves out the agent sub-sessions, every headless session here
// being one, and a closed session it never read while open.
func (impl *NodeAgentServiceImpl) readSession(ctx context.Context, session *model.Session, state *model.NodeState) (*model.Transcript, error) {
	if session.HeadlessID != "" || lacksClaudeTranscript(session) {
		return nil, nil
	}
	existing, created := state.Cursor(session.ID)
	if created && session.Closed {
		return nil, nil
	}
	if !existing.Transcript.NeedsSync(session.Closed) {
		return nil, nil
	}
	cursor := impl.cursor(state, session.ID)
	titleBefore := cursor.Transcript.Title
	transcript, sendsWaiting, err := impl.readSince(ctx, session, cursor)
	if err != nil {
		return nil, err
	}
	cursor.Transcript.RecordSynced(session.Closed && !sendsWaiting)
	if transcript.Count() == 0 && transcript.Title == titleBefore && len(transcript.ExternalMessageIDMap) == 0 {
		return nil, nil
	}
	return transcript, nil
}

func (impl *NodeAgentServiceImpl) readSince(ctx context.Context, session *model.Session, cursor *model.NodeSessionCursor) (*model.Transcript, bool, error) {
	if readsClaudeTranscript(session) {
		transcript, err := impl.TranscriptReader.ReadSince(session, cursor.Transcript)
		return transcript, false, err
	}
	batch, err := impl.TurnSendReader.ReadSince(session, cursor.Transcript)
	if err != nil {
		return nil, false, err
	}
	transcript, err := impl.InboxRepo.ReadSince(ctx, session, cursor.Transcript)
	if err != nil {
		return nil, false, err
	}
	var recordedSends []*model.SessionMessage
	if len(batch.Sends) > 0 {
		if recordedSends, err = impl.InboxRepo.ListRecordedSends(ctx, session); err != nil {
			return nil, false, err
		}
	}
	taken := transcript.TakeTurnSends(batch, recordedSends, impl.Now(), session.Closed)
	impl.ContentFiles.TakeContentFiles(transcript.SessionMessages, session.WorkingDirectory)
	cursor.Transcript.Advance(batch.StartOffset, batch.BytesTaken(taken))
	cursor.Transcript.TakeTitle(session.Title)
	transcript.Title = session.Title
	takeLastInput(session, cursor, transcript)
	return transcript, taken < len(batch.Sends), nil
}

// takeLastInput adds the last input botmux previews for the session as a message, when it came after the last one the
// node took and the inbox did not record it, so a machine without Kowalski's hooks still tells when the user replied:
// a human message, or a bot message when botmux says a bot sent it.
func takeLastInput(session *model.Session, cursor *model.NodeSessionCursor, transcript *model.Transcript) {
	input := session.LastInput
	if input == nil || !input.At.After(cursor.LastInputAt) || strings.TrimSpace(input.Text) == "" {
		return
	}
	cursor.LastInputAt = input.At
	if hasReceivedNear(transcript, input.At) {
		return
	}
	message := model.Message{SessionID: session.ID, ID: input.PreviewMessageID(session.ID), At: input.At, Text: input.Text}
	if input.FromBot {
		message.Sender = model.SenderBot
		transcript.BotMessages = append(transcript.BotMessages, &model.BotMessage{Message: message})
		return
	}
	message.Sender = model.SenderHuman
	transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: message})
}

func hasReceivedNear(transcript *model.Transcript, at time.Time) bool {
	near := func(sentAt time.Time) bool { return sentAt.Sub(at).Abs() <= previewInputSkew }
	for _, message := range transcript.HumanMessages {
		if near(message.At) {
			return true
		}
	}
	for _, message := range transcript.BotMessages {
		if near(message.At) {
			return true
		}
	}
	return false
}

// giveResults gives the hub the results it did not take before, and says whether any went through.
func (impl *NodeAgentServiceImpl) giveResults(ctx context.Context, state *model.NodeState, round *model.NodeRound) bool {
	kept := state.PendingAcks[:0:0]
	for _, ack := range state.PendingAcks {
		ack.Result.NodeID = impl.NodeID
		err := impl.Hub.Ack(ctx, ack.CommandID, ack.Result)
		if err != nil && !errors.Is(err, model.ErrNodeCommandFinished) {
			round.Errors = append(round.Errors, fmt.Errorf("give the result of command %d: %w", ack.CommandID, err))
			kept = append(kept, ack)
		}
	}
	changed := len(kept) != len(state.PendingAcks)
	state.PendingAcks = kept
	return changed
}

// runCommands runs each command of the hub on this machine's botmux and gives the hub its result; a result the hub
// does not take waits in the state for the next round, and the command is not run again. It says whether the state
// changed.
func (impl *NodeAgentServiceImpl) runCommands(ctx context.Context, commands []*model.NodeCommand, state *model.NodeState, round *model.NodeRound) bool {
	changed := false
	for _, command := range commands {
		if state.HasPendingAck(command.ID) {
			continue
		}
		result := impl.run(ctx, command)
		command.Acted, command.Error = result.Acted, result.Error
		if !result.OK {
			command.Status = model.NodeCommandFailed
		} else {
			command.Status = model.NodeCommandDone
		}
		round.Commands = append(round.Commands, command)
		err := impl.Hub.Ack(ctx, command.ID, result)
		if err != nil && !errors.Is(err, model.ErrNodeCommandFinished) {
			round.Errors = append(round.Errors, fmt.Errorf("give the result of command %d: %w", command.ID, err))
			state.PendingAcks = append(state.PendingAcks, &model.NodeAck{CommandID: command.ID, Result: result})
			changed = true
		}
	}
	return changed
}

func (impl *NodeAgentServiceImpl) run(ctx context.Context, command *model.NodeCommand) *model.NodeCommandResult {
	var acted bool
	var err error
	switch command.Kind {
	case model.NodeCommandCloseSession:
		acted, err = impl.Recycler.CloseSession(ctx, command.SessionID)
	case model.NodeCommandResumeSession:
		acted, err = impl.Recycler.ResumeSession(ctx, command.SessionID)
	default:
		err = fmt.Errorf("%w: %q", model.ErrUnknownNodeCommand, command.Kind)
	}
	result := &model.NodeCommandResult{NodeID: impl.NodeID, OK: err == nil, Acted: acted}
	if err != nil {
		result.Error = err.Error()
	}
	return result
}
