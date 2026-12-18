package facade

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/service"
)

type DecisionItemReportView struct {
	Created              int            `json:"created"`
	Statuses             map[string]int `json:"statuses"`
	UnreachableBotAppIDs []string       `json:"unreachableBotAppIds"`
}

type UrgentMessageReportView struct {
	Sent int `json:"sent"`
}

type DecisionItemFacade struct {
	DecisionItemService  service.DecisionItemService
	DecisionQueueService service.DecisionQueueService
}

func (f *DecisionItemFacade) Update(ctx context.Context) (*DecisionItemReportView, error) {
	report, err := f.DecisionItemService.Update(ctx)
	if err != nil {
		return nil, err
	}
	return &DecisionItemReportView{
		Created:              report.Created,
		Statuses:             report.StatusCounts,
		UnreachableBotAppIDs: append([]string{}, report.UnreachableBotAppIDs...),
	}, nil
}

func (f *DecisionItemFacade) SendUrgentMessages(ctx context.Context) (*UrgentMessageReportView, error) {
	sent, err := f.DecisionItemService.SendUrgentMessages(ctx)
	if sent == 0 && err != nil {
		return nil, err
	}
	return &UrgentMessageReportView{Sent: sent}, err
}
