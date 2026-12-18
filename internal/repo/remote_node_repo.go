package repo

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// RemoteNodeRepo keeps the nodes on other machines and the last report of each session their botmux runs.
type RemoteNodeRepo interface {
	// SaveReport stores the node and its sessions, and deletes the stored sessions of the node in droppedSessionIDs, in
	// one transaction. It keeps the sessions without their tokens, which the report records apart.
	SaveReport(ctx context.Context, node *model.RemoteNode, sessions []*model.Session, droppedSessionIDs []string) error

	// SaveError keeps why this kow failed to take the node's last report.
	SaveError(ctx context.Context, nodeID string, err error) error

	ListNodes(ctx context.Context) ([]*model.RemoteNode, error)

	// ListSessions returns the stored sessions of the nodes, with their node ids.
	ListSessions(ctx context.Context, nodeIDs ...string) ([]*model.Session, error)

	// FindSessionNode returns the node that reported the session, or model.ErrNotFound for a session no node reported.
	FindSessionNode(ctx context.Context, sessionID string) (string, error)

	// CountSessions maps a node id to the number of sessions stored for it.
	CountSessions(ctx context.Context) (map[string]int, error)
}

// NodeCommandRepo keeps the commands for the nodes' botmux until the nodes ran them.
type NodeCommandRepo interface {
	// Enqueue stores the command, or returns the pending one of the same kind for the same session of the node.
	Enqueue(ctx context.Context, command *model.NodeCommand) (*model.NodeCommand, error)

	// Get returns model.ErrNotFound when there is no such command.
	Get(ctx context.Context, id int64) (*model.NodeCommand, error)

	ListPending(ctx context.Context, nodeID string) ([]*model.NodeCommand, error)

	// Complete stores the result of the pending command, and returns model.ErrNodeCommandFinished when another result
	// came first.
	Complete(ctx context.Context, command *model.NodeCommand) error
}

// NodeStateRepo keeps the state of a kow node between its rounds.
type NodeStateRepo interface {
	// Load returns a new state when the node stored none.
	Load() (*model.NodeState, error)
	Save(state *model.NodeState) error
}
