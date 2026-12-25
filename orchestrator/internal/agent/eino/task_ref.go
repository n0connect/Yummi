package eino

import "github.com/n0connect/yummi/orchestrator/internal/agent"

// taskRef names the task a tool works for. A reference without a store has no task
// state behind it: every method is then a no-op.
type taskRef struct {
	store     *agent.Store
	sessionID string
	taskID    string
}

// emit writes one event to the task's timeline. It only informs, and never decides
// anything about the run.
func (t taskRef) emit(kind agent.ActivityKind, summary, detail string) {
	if t.store == nil {
		return
	}
	t.store.RecordActivity(agent.ActivityEvent{
		SessionID: t.sessionID, TaskID: t.taskID, Kind: kind, Summary: summary, Detail: detail,
	})
}

// move changes the task's status.
func (t taskRef) move(to agent.TaskStatus, mutate func(*agent.Task)) {
	if t.store != nil {
		t.store.Move(t.taskID, to, mutate)
	}
}

// guidance takes what the operator wrote while the task was running.
func (t taskRef) guidance() []string {
	if t.store == nil {
		return nil
	}
	return t.store.DrainGuidance(t.taskID)
}

// state returns the task as it is now; ok is false when there is none.
func (t taskRef) state() (task agent.Task, ok bool) {
	if t.store == nil {
		return agent.Task{}, false
	}
	return t.store.Get(t.taskID)
}
