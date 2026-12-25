// Package pubsub provides a minimal, race-free, non-blocking fan-out broker
// for in-process event streams.
package pubsub

import "sync"

// Broker fans events of type T out to buffered subscribers. Its zero value is
// ready to use. A slow subscriber drops events rather than blocking Publish,
// and Unsubscribe closes the subscriber channel exactly once.
type Broker[T any] struct {
	mu   sync.RWMutex
	subs map[int]chan T
	next int
}

// Subscribe registers a subscriber with a channel buffered to buffer items.
func (b *Broker[T]) Subscribe(buffer int) (int, <-chan T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = make(map[int]chan T)
	}
	b.next++
	id := b.next
	ch := make(chan T, buffer)
	b.subs[id] = ch
	return id, ch
}

// Unsubscribe removes a subscriber and closes its channel. Safe to call with
// an unknown or already-removed id.
func (b *Broker[T]) Unsubscribe(id int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ch, ok := b.subs[id]; ok {
		delete(b.subs, id)
		close(ch)
	}
}

// Publish delivers evt to every active subscriber without blocking. Holding
// RLock across the non-blocking send prevents Unsubscribe from closing a
// channel concurrently with a send.
func (b *Broker[T]) Publish(evt T) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- evt:
		default:
		}
	}
}
