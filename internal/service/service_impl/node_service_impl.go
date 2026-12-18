package service_impl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// TranscriptSaver stores what a session of another machine wrote, the way a sync stores what it reads here.
type TranscriptSaver interface {
	SaveTranscript(ctx context.Context, session *model.Session, transcript *model.Transcript) (*model.SessionSync, error)
}

// Waker starts the next round of kow run at once.
type Waker interface {
	Wake()
}

type NodeServiceImpl struct {
	RemoteNodeRepo  repo.RemoteNodeRepo
	NodeCommandRepo repo.NodeCommandRepo
	TranscriptSaver TranscriptSaver
	ThreadClaimer   ThreadClaimer
	TokenRecorder   TokenRecorder
	// Waker is nil when no kow run takes a wake, as in kow node ls.
	Waker Waker
	Now   func() time.Time
}

// Sync keeps why it failed on the node, for kow node ls and the dashboard. Each step is safe to run again, so a node
// that sends the same report after a failure stores nothing twice.
func (impl *NodeServiceImpl) Sync(ctx context.Context, report *model.NodeReport) (*model.NodeSyncResult, error) {
	if err := report.Validate(); err != nil {
		return nil, err
	}
	report.AssignToNode()
	result, err := impl.sync(ctx, report)
	if err != nil {
		return nil, errors.Join(err, impl.RemoteNodeRepo.SaveError(ctx, report.NodeID, err))
	}
	return result, nil
}

func (impl *NodeServiceImpl) sync(ctx context.Context, report *model.NodeReport) (*model.NodeSyncResult, error) {
	stored, err := impl.RemoteNodeRepo.ListSessions(ctx, report.NodeID)
	if err != nil {
		return nil, err
	}
	if err := impl.RemoteNodeRepo.SaveReport(ctx, report.Node(impl.Now()), report.Sessions, report.DroppedSessionIDs(stored)); err != nil {
		return nil, err
	}
	result := &model.NodeSyncResult{}
	if result.SyncedMessages, err = impl.saveTranscripts(ctx, report); err != nil {
		return nil, err
	}
	if impl.ThreadClaimer != nil {
		if result.ClaimedThreads, err = impl.ThreadClaimer.ClaimSessions(ctx, report.Sessions); err != nil {
			return nil, fmt.Errorf("bind the sessions of tasks: %w", err)
		}
	}
	if impl.TokenRecorder != nil {
		if err := impl.TokenRecorder.RecordSessionTokens(ctx, report.Sessions); err != nil {
			return nil, fmt.Errorf("record the tokens of the sessions: %w", err)
		}
	}
	if impl.Waker != nil && (result.SyncedMessages > 0 || len(result.ClaimedThreads) > 0) {
		impl.Waker.Wake()
	}
	if result.Commands, err = impl.NodeCommandRepo.ListPending(ctx, report.NodeID); err != nil {
		return nil, err
	}
	return result, nil
}

// saveTranscripts stores the messages of each session in the order of the session ids and counts the new ones.
func (impl *NodeServiceImpl) saveTranscripts(ctx context.Context, report *model.NodeReport) (int, error) {
	sessionIDs := make([]string, 0, len(report.Transcripts))
	for sessionID := range report.Transcripts {
		sessionIDs = append(sessionIDs, sessionID)
	}
	slices.Sort(sessionIDs)
	synced := 0
	for _, sessionID := range sessionIDs {
		session, _ := xslices.Find(report.Sessions, func(session *model.Session) bool { return session.ID == sessionID })
		sync, err := impl.TranscriptSaver.SaveTranscript(ctx, session, report.Transcripts[sessionID])
		if err != nil {
			return 0, err
		}
		synced += sync.Total()
	}
	return synced, nil
}

func (impl *NodeServiceImpl) AckCommand(ctx context.Context, commandID int64, result *model.NodeCommandResult) (*model.NodeCommand, error) {
	if err := model.ValidateNodeID(result.NodeID); err != nil {
		return nil, err
	}
	command, err := impl.NodeCommandRepo.Get(ctx, commandID)
	if err != nil {
		return nil, err
	}
	if err := command.Complete(result, impl.Now()); err != nil {
		return nil, err
	}
	if err := impl.NodeCommandRepo.Complete(ctx, command); err != nil {
		return nil, err
	}
	return command, nil
}

func (impl *NodeServiceImpl) ListNodes(ctx context.Context) ([]*model.NodeStatus, error) {
	nodes, err := impl.RemoteNodeRepo.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := impl.RemoteNodeRepo.CountSessions(ctx)
	if err != nil {
		return nil, err
	}
	now := impl.Now()
	return xslices.Map(nodes, func(node *model.RemoteNode) *model.NodeStatus {
		return &model.NodeStatus{Node: node, Online: node.Online(now), Sessions: counts[node.ID]}
	}), nil
}
