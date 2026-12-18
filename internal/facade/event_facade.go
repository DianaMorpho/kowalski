package facade

import (
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type EventView struct {
	Type      string    `json:"type"`
	At        time.Time `json:"at"`
	Direction string    `json:"direction,omitempty"`
	Round     string    `json:"round,omitempty"`
	Count     int       `json:"count,omitempty"`
}

type EventFacade struct {
	EventService service.EventService
}

// Subscribe returns the events published from now on until ctx is done, when it closes the channel.
func (f *EventFacade) Subscribe(ctx context.Context) <-chan *EventView {
	events, unsubscribe := f.EventService.Subscribe()
	views := make(chan *EventView)
	go func() {
		defer close(views)
		defer unsubscribe()
		for {
			select {
			case <-ctx.Done():
				return
			case event, open := <-events:
				if !open {
					return
				}
				select {
				case views <- toEventView(event):
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return views
}

func toEventView(event *model.Event) *EventView {
	return &EventView{
		Type:      string(event.Type),
		At:        event.At,
		Direction: event.Direction,
		Round:     string(event.Round),
		Count:     event.Count,
	}
}
