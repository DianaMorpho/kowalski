package service

import (
	"context"
	"encoding/json"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// WorklogService adds up what the user and the agents spent on the sessions Kowalski observes, from the messages it
// stored or from the worklog source command, with what Kowalski did in the user's place; and hands the worklog to the
// worklog sync command, which records it outside Kowalski.
type WorklogService interface {
	// Report adds up the worklog of the query's days. A worklog source command that fails leaves the estimates, with a
	// warning on the report.
	Report(ctx context.Context, query *model.WorklogQuery) (*model.WorklogReport, error)

	// SyncConfigured says whether a worklog sync command is set.
	SyncConfigured() bool

	// Sync hands the worklog, as the caller encoded it, to the worklog sync command, which only says what it would
	// change in preview mode. It returns model.ErrWorklogSyncNotConfigured without a command.
	Sync(ctx context.Context, mode model.WorklogSyncMode, worklog json.RawMessage) (*model.WorklogSyncResult, error)
}
