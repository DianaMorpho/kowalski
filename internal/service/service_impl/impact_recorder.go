package service_impl

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// ImpactRecorder records what Kowalski did in the user's place, which the worklog counts. A record that fails goes to
// ErrorLog and never fails what Kowalski did; a nil recorder records nothing.
type ImpactRecorder struct {
	ImpactEventRepo repo.ImpactEventRepo
	ErrorLog        io.Writer
	Now             func() time.Time
}

// RecordTriage records the verdict Kowalski carried out on the message of the task's bot.
func (r *ImpactRecorder) RecordTriage(ctx context.Context, thread *model.ManagedThread, message *model.SessionMessage, verdict *model.TriageVerdict) {
	if r == nil {
		return
	}
	event := model.NewTriageEvent(thread, message, verdict, r.Now())
	r.log(r.ImpactEventRepo.SaveTriageEvent(context.WithoutCancel(ctx), event))
}

// RecordRoute records where Kowalski routed a task of the direction, nil for none.
func (r *ImpactRecorder) RecordRoute(ctx context.Context, route *model.BotRoute, direction *model.Direction) {
	if r == nil {
		return
	}
	var directionID int64
	if direction != nil {
		directionID = direction.ID
	}
	r.log(r.ImpactEventRepo.SaveRouteEvent(context.WithoutCancel(ctx), model.NewRouteEvent(route, directionID, r.Now())))
}

func (r *ImpactRecorder) log(err error) {
	if err != nil && r.ErrorLog != nil {
		fmt.Fprintf(r.ErrorLog, "kow: not recorded for the worklog: %v\n", err)
	}
}
