package eino

import (
	"sync"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

// runTrace records every tool call of one run. The framework keeps its own history
// and does not show it, but the loop needs one: to see whether a finish comes too
// early, to carry work over into a fresh conversation, to check the evidence of a
// finding, and for the skill curator. A nil trace records nothing.
type runTrace struct {
	mu    sync.Mutex // specialists of one handoff finish at the same time
	calls []traceCall
}

// traceCall is one tool call with both what the model read as its compressed
// answer (Result) and the full untruncated output (Raw) for evidence checking
// and on-demand inspection via read_output.
type traceCall struct {
	Command string
	Result  string
	Raw     string
	worth   evidenceWorth
}

// evidenceWorth is what the answer of a call can prove.
type evidenceWorth int

const (
	// evidenceNone: no tool wrote it. A refusal, or the summary of a specialist.
	evidenceNone evidenceWorth = iota
	// evidenceFailed: the output of a command that did not succeed.
	evidenceFailed
	// evidenceProven: the output of a command that succeeded.
	evidenceProven
)

func (t *runTrace) record(command, result string, worth evidenceWorth) {
	t.recordRaw(command, result, result, worth)
}

// recordRaw stores both the compressed observation shown to the model and the
// full untruncated output (used by JudgeFindings and read_output). Returns the
// 1-based call index (0 when trace is nil).
func (t *runTrace) recordRaw(command, result, raw string, worth evidenceWorth) int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, traceCall{Command: command, Result: result, Raw: raw, worth: worth})
	return len(t.calls)
}

// get returns the 1-based trace entry (or the most recent entry when index <= 0).
func (t *runTrace) get(index int) (traceCall, int, bool) {
	if t == nil {
		return traceCall{}, 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.calls) == 0 {
		return traceCall{}, 0, false
	}
	if index <= 0 {
		return t.calls[len(t.calls)-1], len(t.calls), true
	}
	if index > len(t.calls) {
		return traceCall{}, 0, false
	}
	return t.calls[index-1], index, true
}

// seed starts the run of a resumed task with the work done before the pause.
// Without it the run began with an empty trace, the guard against an early finish
// saw no work at all, and the model did its recon again from the start.
func (t *runTrace) seed(prior []traceCall) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(append([]traceCall{}, prior...), t.calls...)
}

// all returns the calls so far, in order.
func (t *runTrace) all() []traceCall {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]traceCall(nil), t.calls...)
}

// evidence returns the full untruncated outputs that a finding may quote.
func (t *runTrace) evidence() []agent.Evidence {
	var out []agent.Evidence
	for _, c := range t.all() {
		if c.worth != evidenceNone {
			full := c.Raw
			if full == "" {
				full = c.Result
			}
			out = append(out, agent.Evidence{Command: c.Command, Output: full, Failed: c.worth == evidenceFailed})
		}
	}
	return out
}

// capture holds what a terminal tool was called with: the loop sees only the last
// chat message of a run, and not the arguments of its tool calls.
type capture[T any] struct {
	mu     sync.Mutex
	value  T
	called bool
}

func (c *capture[T]) set(value T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.value, c.called = value, true
}

func (c *capture[T]) get() (value T, called bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.value, c.called
}

// reset makes the capture ready for another attempt of the same run.
func (c *capture[T]) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero T
	c.value, c.called = zero, false
}
