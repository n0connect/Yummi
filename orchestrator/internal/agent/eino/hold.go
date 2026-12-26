package eino

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// hold.go lets a task wait for an approval across a restart. The call that needs the
// approval interrupts the conversation, the framework saves it, and the answer
// continues it at that very call.

// hold belongs to one run.
type hold struct{ waiting atomic.Bool }

// interrupt ends the conversation at the call that asks a.
func (h *hold) interrupt(ctx context.Context, a approval) error {
	question, err := json.Marshal(a)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "hold a call for its approval")
	}
	h.waiting.Store(true)
	return tool.StatefulInterrupt(ctx, string(question), string(question))
}

// middleware keeps the later calls of the same model turn from running ahead of an
// open approval. The framework would run them; now they wait and run after it.
func (h *hold) middleware() []compose.ToolMiddleware {
	if h == nil {
		return nil
	}
	return []compose.ToolMiddleware{{Invokable: func(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
		return func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
			if h.waiting.Load() {
				return nil, tool.Interrupt(ctx, nil)
			}
			return next(ctx, in)
		}
	}}}
}

// answered returns the question this call was held for, with the operator's answer.
// ok is false for a call that runs for the first time.
func answered(ctx context.Context) (a approval, verdict agent.Verdict, ok bool) {
	_, held, question := tool.GetInterruptState[string](ctx)
	target, given, verdict := tool.GetResumeContext[agent.Verdict](ctx)
	if !held || !target || !given || json.Unmarshal([]byte(question), &a) != nil {
		return approval{}, agent.Verdict{}, false
	}
	return a, verdict, true
}

// heldCall is where a conversation stopped, and what it asks. It is saved next to the
// conversation, which only the framework can read.
type heldCall struct {
	ID       string // of the interrupt, as the framework names it
	Question approval
}

// durable reports whether the run can be held. A specialist runs inside a call of its
// parent; after a restart the parent takes over what it found.
func (x *run) durable() bool {
	task, ok := x.state()
	return ok && task.ParentTaskID == ""
}

// stoppedAt finds the call that an interrupted conversation waits for.
func stoppedAt(info *adk.InterruptInfo) (*heldCall, error) {
	for _, point := range info.InterruptContexts {
		if question, ok := point.Info.(string); ok && point.IsRootCause {
			held := &heldCall{ID: point.ID}
			if err := json.Unmarshal([]byte(question), &held.Question); err != nil {
				return nil, apperr.Wrap(apperr.StoreRead, err, "read the question of a held call")
			}
			return held, nil
		}
	}
	return nil, apperr.New(apperr.ModelRequestInvalid, "eino: the conversation stopped without a question")
}

// resume waits for the operator's answer to held and continues the conversation with
// it. Whatever ends the wait, the saved conversation is not needed any more.
func (x *run) resume(ctx context.Context, runner *adk.Runner, held *heldCall) (*adk.AsyncIterator[*adk.AgentEvent], error) {
	runs := x.store.HeldRuns()
	defer runs.Drop(x.taskID)
	note, err := json.Marshal(held)
	if err != nil {
		return nil, apperr.Wrap(apperr.StoreWrite, err, "note a held call")
	}
	if err := runs.Ask(ctx, x.taskID, string(note)); err != nil {
		return nil, err
	}
	verdict, err := x.pipe.await(ctx, held.Question)
	if err != nil {
		return nil, err
	}
	x.pipe.hold.waiting.Store(false)
	events, err := runner.ResumeWithParams(ctx, x.taskID, &adk.ResumeParams{Targets: map[string]any{held.ID: verdict}})
	if err != nil {
		return nil, apperr.Wrap(apperr.StoreRead, err, "continue the held conversation")
	}
	return events, nil
}

// heldBefore returns the call that the run waited for when the process ended.
func (x *run) heldBefore(ctx context.Context) *heldCall {
	note, err := x.store.HeldRuns().Question(ctx, x.taskID)
	if err == nil && note == "" {
		return nil
	}
	var held heldCall
	if err == nil {
		err = json.Unmarshal([]byte(note), &held)
	}
	if err != nil {
		// The task still goes on: it starts a new conversation from its evidence.
		logging.Failure("held call not readable", err, "task", x.taskID)
		return nil
	}
	return &held
}
