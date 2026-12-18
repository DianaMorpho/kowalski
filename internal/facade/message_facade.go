package facade

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type SessionSyncView struct {
	SessionID  string `json:"sessionId"`
	NewHuman   int    `json:"newHuman"`
	NewSession int    `json:"newSession"`
	NewSystem  int    `json:"newSystem"`
	Total      int    `json:"total"`
}

type SessionSyncErrorView struct {
	SessionID string `json:"sessionId"`
	Error     string `json:"error"`
}

type SyncReportView struct {
	Sessions             []*SessionSyncView      `json:"sessions"`
	Errors               []*SessionSyncErrorView `json:"errors"`
	UnreachableBotAppIDs []string                `json:"unreachableBotAppIds"`
	// ClaimedTasks are the ids of the tasks whose bot session this sync bound.
	ClaimedTasks []int64 `json:"claimedTasks"`
}

type MessageFacade struct {
	MessageSyncService service.MessageSyncService
}

func (f *MessageFacade) Sync(ctx context.Context, excludedBotAppIDs []string) (*SyncReportView, error) {
	report, err := f.MessageSyncService.Sync(ctx, trimAndDedupe(excludedBotAppIDs))
	if err != nil {
		return nil, err
	}
	return toSyncReportView(report), nil
}

func toSyncReportView(report *model.SyncReport) *SyncReportView {
	view := &SyncReportView{
		Sessions:             make([]*SessionSyncView, 0, len(report.Sessions)),
		Errors:               make([]*SessionSyncErrorView, 0, len(report.Errors)),
		UnreachableBotAppIDs: append([]string{}, report.UnreachableBotAppIDs...),
		ClaimedTasks:         make([]int64, 0, len(report.ClaimedThreads)),
	}
	for _, thread := range report.ClaimedThreads {
		view.ClaimedTasks = append(view.ClaimedTasks, thread.ID)
	}
	for _, sync := range report.Sessions {
		view.Sessions = append(view.Sessions, &SessionSyncView{
			SessionID:  sync.SessionID,
			NewHuman:   sync.NewHuman,
			NewSession: sync.NewSession,
			NewSystem:  sync.NewSystem,
			Total:      sync.Total(),
		})
	}
	for _, failure := range report.Errors {
		view.Errors = append(view.Errors, &SessionSyncErrorView{SessionID: failure.SessionID, Error: failure.Err.Error()})
	}
	return view
}
