package agent

import (
	"context"
	"sync"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
)

func runningTask(t *testing.T, store *Store) Task {
	t.Helper()
	task, err := store.Create("sess-1", "goal", 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []TaskStatus{StatusPlanned, StatusRunning} {
		if err := store.Transition(task.ID, status, nil); err != nil {
			t.Fatal(err)
		}
	}
	return task
}

// A stop reaches the loop whether it comes before, after or while the loop is
// being registered.
func TestActiveRunsStopReachesEveryLoop(t *testing.T) {
	store, err := NewStore(databasetest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	for range 500 {
		task := runningTask(t, store)
		runs, gate := NewActiveRuns(), NewGate()
		var ctx context.Context
		end := func() {}
		var both sync.WaitGroup
		both.Go(func() { ctx, end = runs.Begin(context.Background(), store, task.ID) })
		both.Go(func() {
			if err := runs.Stop(store, gate, task.ID); err != nil {
				t.Error(err)
			}
		})
		both.Wait()
		if ctx.Err() == nil {
			t.Fatal("the task is stopped, but its loop goes on")
		}
		end()
	}
}

func TestActiveRunsStopIsIdempotentAndRefusesUnknownTasks(t *testing.T) {
	store, err := NewStore(databasetest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	runs, gate := NewActiveRuns(), NewGate()
	task := runningTask(t, store)
	for range 2 {
		if err := runs.Stop(store, gate, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := runs.Stop(store, gate, "no-such-task"); err == nil {
		t.Fatal("stopping an unknown task succeeded")
	}
}
