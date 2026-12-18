package service

import "github.com/DianaMorpho/kowalski/internal/model"

type EventService interface {
	// Subscribe returns the events published from now on, and a function that ends the subscription and closes the channel.
	Subscribe() (<-chan *model.Event, func())
}
