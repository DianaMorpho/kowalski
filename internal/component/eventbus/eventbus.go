package eventbus

import (
	"sync"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const subscriberBuffer = 64

// Bus hands each event to every subscriber. A subscriber whose buffer is full misses the event rather than holding up
// the publisher; events only tell the dashboard to read the state again, so the next one makes up for it.
type Bus struct {
	mu          sync.Mutex
	subscribers map[chan *model.Event]struct{}
}

func New() *Bus {
	return &Bus{subscribers: map[chan *model.Event]struct{}{}}
}

func (b *Bus) Publish(event *model.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for subscriber := range b.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

// Subscribe returns the events published from now on, and a function that ends the subscription and closes the channel.
func (b *Bus) Subscribe() (<-chan *model.Event, func()) {
	subscriber := make(chan *model.Event, subscriberBuffer)
	b.mu.Lock()
	b.subscribers[subscriber] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return subscriber, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.subscribers, subscriber)
			close(subscriber)
		})
	}
}
