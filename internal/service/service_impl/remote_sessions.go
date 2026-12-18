package service_impl

import (
	"context"
	"errors"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const (
	// DefaultNodeCommandWait is how long closing or resuming a session of another machine waits for its node to run
	// the command; DefaultNodeCommandPoll is how often it looks.
	DefaultNodeCommandWait = 15 * time.Second
	DefaultNodeCommandPoll = 500 * time.Millisecond
)

// CompositeSessionLister lists the sessions of this machine's botmux, then those the kow nodes on other machines
// reported and this machine does not run, so every service sees the sessions of all machines.
type CompositeSessionLister struct {
	Local          SessionLister
	RemoteNodeRepo repo.RemoteNodeRepo
	Now            func() time.Time
}

// List leaves out the sessions of a node that stopped reporting a day ago, and adds the bots a node could not reach
// to those this machine could not.
func (l *CompositeSessionLister) List(ctx context.Context) ([]*model.Session, []string, error) {
	sessions, unreachableBotAppIDs, err := l.Local.List(ctx)
	if err != nil {
		return sessions, unreachableBotAppIDs, err
	}
	nodes, err := l.RemoteNodeRepo.ListNodes(ctx)
	if err != nil {
		return nil, unreachableBotAppIDs, err
	}
	now := l.Now()
	listed := xslices.Filter(nodes, func(node *model.RemoteNode) bool { return node.Listed(now) })
	if len(listed) == 0 {
		return sessions, unreachableBotAppIDs, nil
	}
	remote, err := l.RemoteNodeRepo.ListSessions(ctx, xslices.Map(listed, func(node *model.RemoteNode) string { return node.ID })...)
	if err != nil {
		return nil, unreachableBotAppIDs, err
	}
	unreachable := append(append([]string{}, unreachableBotAppIDs...), xslices.FlatMap(listed, (*model.RemoteNode).UnreachableBotAppIDs)...)
	return model.MergeSessions(sessions, remote), unreachable, nil
}

// CompositeSessionRecycler closes and resumes the sessions of this machine through its botmux, and those of another
// machine through the node that reported them: it queues a command the node runs on its next report and waits a little
// for the node's result.
type CompositeSessionRecycler struct {
	Local           SessionRecycler
	RemoteNodeRepo  repo.RemoteNodeRepo
	NodeCommandRepo repo.NodeCommandRepo
	Wait            time.Duration
	Poll            time.Duration
	Now             func() time.Time
}

// CloseSession returns model.ErrNodeCommandNotRunYet when the node did not run the command within the wait; the
// command stays queued, and the node runs it when it reports again.
func (r *CompositeSessionRecycler) CloseSession(ctx context.Context, sessionID string) (bool, error) {
	return r.recycle(ctx, sessionID, model.NodeCommandCloseSession, r.Local.CloseSession)
}

// ResumeSession returns model.ErrNodeCommandNotRunYet when the node did not run the command within the wait; the
// command stays queued, and the node runs it when it reports again.
func (r *CompositeSessionRecycler) ResumeSession(ctx context.Context, sessionID string) (bool, error) {
	return r.recycle(ctx, sessionID, model.NodeCommandResumeSession, r.Local.ResumeSession)
}

func (r *CompositeSessionRecycler) recycle(ctx context.Context, sessionID string, kind model.NodeCommandKind, local func(context.Context, string) (bool, error)) (bool, error) {
	nodeID, err := r.RemoteNodeRepo.FindSessionNode(ctx, sessionID)
	if errors.Is(err, model.ErrNotFound) {
		return local(ctx, sessionID)
	}
	if err != nil {
		return false, err
	}
	command, err := model.NewNodeCommand(nodeID, kind, sessionID, r.Now())
	if err != nil {
		return false, err
	}
	if command, err = r.NodeCommandRepo.Enqueue(ctx, command); err != nil {
		return false, err
	}
	return r.await(ctx, command)
}

// await looks at the command until the node ran it or the wait ends.
func (r *CompositeSessionRecycler) await(ctx context.Context, command *model.NodeCommand) (bool, error) {
	deadline := time.NewTimer(r.Wait)
	defer deadline.Stop()
	ticker := time.NewTicker(r.Poll)
	defer ticker.Stop()
	for {
		stored, err := r.NodeCommandRepo.Get(ctx, command.ID)
		if err != nil {
			return false, err
		}
		if stored.Status != model.NodeCommandPending {
			return stored.Outcome()
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline.C:
			return stored.Outcome()
		case <-ticker.C:
		}
	}
}
