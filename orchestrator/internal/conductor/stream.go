package conductor

import "github.com/n0connect/yummi/orchestrator/internal/pubsub"

// StreamEvent carries an incremental raw token (or the terminal done signal)
// produced while Engine.Chat/ChatWithHistory streams a response from Ollama.
type StreamEvent struct {
	SessionID string `json:"session_id"`
	TurnID    string `json:"turn_id"`
	Delta     string `json:"delta,omitempty"`
	Done      bool   `json:"done"`
}

// SubscribeStream registers a new subscriber for "chat.stream" display-token
// events. Safe on a nil engine — returns an already-closed channel.
func (e *Engine) SubscribeStream(buffer int) (int, <-chan StreamEvent, error) {
	if e == nil {
		ch := make(chan StreamEvent)
		close(ch)
		return 0, ch, nil
	}
	id, ch := e.stream.Subscribe(buffer)
	return id, ch, nil
}

// UnsubscribeStream removes a subscriber and closes its channel. Safe on a
// nil engine or an id that was already removed.
func (e *Engine) UnsubscribeStream(id int) {
	if e == nil {
		return
	}
	e.stream.Unsubscribe(id)
}

// publishStream broadcasts a delta (or the terminal done signal) scoped to
// sessionID. A no-op when sessionID is empty or when the engine is nil.
func (e *Engine) publishStream(sessionID, turnID, delta string, done bool) {
	if e == nil || sessionID == "" {
		return
	}
	e.stream.Publish(StreamEvent{SessionID: sessionID, TurnID: turnID, Delta: delta, Done: done})
}

var _ = pubsub.Broker[StreamEvent]{}
