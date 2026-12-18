package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// NodeService takes the reports of the kow nodes on other machines, so their sessions count as this machine's do.
type NodeService interface {
	// Sync stores what a node reported, binds the sessions of tasks, records the sessions' tokens, wakes kow run when it
	// stored new messages or bound a task, and returns the commands the node is to run.
	Sync(ctx context.Context, report *model.NodeReport) (*model.NodeSyncResult, error)

	// AckCommand takes a node's result of a command it ran; only the node the command belongs to can give it.
	AckCommand(ctx context.Context, commandID int64, result *model.NodeCommandResult) (*model.NodeCommand, error)

	// ListNodes returns the nodes with whether they are online and how many sessions they reported.
	ListNodes(ctx context.Context) ([]*model.NodeStatus, error)
}

// NodeAgentService is the kow node on another machine, which reports its botmux sessions to the kow it reports to,
// the hub, and runs the hub's commands for them.
type NodeAgentService interface {
	// CheckHub checks that the hub answers and takes the node's token.
	CheckHub(ctx context.Context) error

	// RunRound reads what changed since the last report the hub took, reports it, and runs the hub's commands. It moves
	// its cursors only once the hub took the report, so nothing is lost when the hub can not be reached.
	RunRound(ctx context.Context) (*model.NodeRound, error)
}
