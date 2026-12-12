// Package events fans the service's events out to listeners (the server-sent events stream).
package events

import (
	"sync"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

// Broker implements out.Events. A listener that falls behind loses events rather than slowing the service.
type Broker struct {
	mu   sync.Mutex
	subs map[chan domain.Event]struct{}
}

var _ out.Events = (*Broker)(nil)

// New returns an empty broker.
func New() *Broker { return &Broker{subs: map[chan domain.Event]struct{}{}} }

// Publish hands e to every listener that has room for it.
func (b *Broker) Publish(e domain.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// Subscribe returns a channel of events and the function that ends the subscription.
func (b *Broker) Subscribe() (<-chan domain.Event, func()) {
	ch := make(chan domain.Event, 256)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}
