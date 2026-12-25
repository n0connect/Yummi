package agent

import (
	"context"
	"sync"
)

// ActiveRuns knows the task loops of one runner that are running, so that a stop
// reaches them. Both engines use it.
type ActiveRuns struct {
	mu     sync.Mutex
	cancel map[string]context.CancelFunc // keyed by taskID
}

// NewActiveRuns creates an empty registry.
func NewActiveRuns() *ActiveRuns {
	return &ActiveRuns{cancel: make(map[string]context.CancelFunc)}
}

// Begin registers the loop of a task that has just been set running. It returns
// the context the loop has to use and the function that ends the entry. When the
// operator stopped the task before it was registered, the context is already
// canceled.
func (a *ActiveRuns) Begin(ctx context.Context, store *Store, taskID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	a.mu.Lock()
	a.cancel[taskID] = cancel
	a.mu.Unlock()
	if t, ok := store.Get(taskID); !ok || t.Status.Terminal() {
		cancel()
	}
	return ctx, func() {
		cancel()
		a.mu.Lock()
		delete(a.cancel, taskID)
		a.mu.Unlock()
	}
}

// Stop cancels a task's loop, drops the approval it waits for and marks it
// stopped. The second cancel reaches a loop that began in between: Begin saw a
// task that was still running, so it is registered by now.
func (a *ActiveRuns) Stop(store *Store, gate *Gate, taskID string) error {
	a.cancelLoop(taskID)
	gate.Clear(taskID)
	err := store.Stop(taskID)
	a.cancelLoop(taskID)
	return err
}

func (a *ActiveRuns) cancelLoop(taskID string) {
	a.mu.Lock()
	cancel := a.cancel[taskID]
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
