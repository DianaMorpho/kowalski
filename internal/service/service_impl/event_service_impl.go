package service_impl

import "github.com/DianaMorpho/kowalski/internal/model"

type EventServiceImpl struct {
	Subscriber EventSubscriber
}

func (impl *EventServiceImpl) Subscribe() (<-chan *model.Event, func()) {
	return impl.Subscriber.Subscribe()
}

// publish tells the dashboard about the event; a command that runs without the dashboard has no publisher.
func publish(publisher EventPublisher, event *model.Event) {
	if publisher != nil {
		publisher.Publish(event)
	}
}
