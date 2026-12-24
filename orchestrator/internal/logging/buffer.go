package logging

import (
	"log/slog"
	"sync"
	"time"
)

const (
	bufferSize      = 500
	subscriberQueue = 64
)

// Entry is one log line as the LOGS tab shows it.
type Entry struct {
	Time    string         `json:"t"`
	Level   string         `json:"level"`
	Message string         `json:"msg"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

func entryOf(r slog.Record, attrs []slog.Attr) Entry {
	entry := Entry{
		Time:    r.Time.UTC().Format(time.RFC3339),
		Level:   r.Level.String(),
		Message: r.Message,
		Attrs:   make(map[string]any, len(attrs)),
	}
	for _, a := range attrs {
		entry.Attrs[a.Key] = plain(a.Value)
	}
	return entry
}

// plain turns a value into something that encodes as JSON the way it reads.
func plain(v slog.Value) any {
	switch v.Kind() {
	case slog.KindGroup:
		members := make(map[string]any, len(v.Group()))
		for _, a := range v.Group() {
			members[a.Key] = plain(a.Value)
		}
		return members
	case slog.KindDuration:
		return v.Duration().String()
	default:
		return v.Any()
	}
}

// Buffer keeps the last lines and hands new ones to live subscribers.
type Buffer struct {
	mu      sync.RWMutex
	ring    [bufferSize]Entry
	head    int // next write position
	count   int // capped at bufferSize
	subs    map[int]chan Entry
	nextSub int
}

func newBuffer() *Buffer { return &Buffer{subs: make(map[int]chan Entry)} }

func (b *Buffer) push(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ring[b.head] = e
	b.head = (b.head + 1) % bufferSize
	if b.count < bufferSize {
		b.count++
	}
	for _, ch := range b.subs {
		select {
		case ch <- e:
		default: // a slow reader loses lines, never the program its pace
		}
	}
}

// Snapshot returns the buffered lines, oldest first.
func (b *Buffer) Snapshot() []Entry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.count == 0 {
		return nil
	}
	out := make([]Entry, 0, b.count)
	if b.count == bufferSize {
		out = append(out, b.ring[b.head:]...)
	}
	return append(out, b.ring[:b.head]...)
}

// Subscribe returns a channel of new lines and the key for Unsubscribe.
func (b *Buffer) Subscribe() (int, <-chan Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextSub
	b.nextSub++
	ch := make(chan Entry, subscriberQueue)
	b.subs[id] = ch
	return id, ch
}

// Unsubscribe closes the subscriber's channel.
func (b *Buffer) Unsubscribe(id int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ch, ok := b.subs[id]; ok {
		close(ch)
		delete(b.subs, id)
	}
}
