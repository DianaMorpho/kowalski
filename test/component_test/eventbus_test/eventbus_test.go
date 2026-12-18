package eventbus

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/component/eventbus"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestBus covers:
// - when an event is published, every subscriber gets it
// - when a subscription ends, its channel closes and it gets no more events
// - when a subscriber does not take its events, publishing does not block and drops the ones past its buffer
func TestBus(t *testing.T) {
	t.Run("when an event is published, every subscriber gets it", func(t *testing.T) {
		bus := eventbus.New()
		first, endFirst := bus.Subscribe()
		defer endFirst()
		second, endSecond := bus.Subscribe()
		defer endSecond()

		bus.Publish(model.NewEvent(model.EventQueueUpdated))

		assert.Equal(t, model.EventQueueUpdated, (<-first).Type)
		assert.Equal(t, model.EventQueueUpdated, (<-second).Type)
	})
	t.Run("when a subscription ends, its channel closes and it gets no more events", func(t *testing.T) {
		bus := eventbus.New()
		events, end := bus.Subscribe()

		end()
		end()
		bus.Publish(model.NewEvent(model.EventQueueUpdated))

		_, open := <-events
		assert.False(t, open)
	})
	t.Run("when a subscriber does not take its events, publishing does not block and drops the ones past its buffer", func(t *testing.T) {
		bus := eventbus.New()
		events, end := bus.Subscribe()
		defer end()

		for range 1000 {
			bus.Publish(model.NewEvent(model.EventRoundFinished))
		}

		assert.Less(t, len(events), 1000)
		assert.Positive(t, len(events))
	})
}
