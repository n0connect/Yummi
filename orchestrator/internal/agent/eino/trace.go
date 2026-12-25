package eino

import (
	"strings"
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

// traceCall is one tool call with what the model read as its answer.
type traceCall struct {
	Command string
	Result  string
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
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, traceCall{Command: command, Result: result, worth: worth})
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

// evidence returns the outputs that a finding may quote.
func (t *runTrace) evidence() []agent.Evidence {
	var out []agent.Evidence
	for _, c := range t.all() {
		if c.worth != evidenceNone {
			out = append(out, agent.Evidence{Command: c.Command, Output: c.Result, Failed: c.worth == evidenceFailed})
		}
	}
	return out
}

// tool is the name the knowledge store keeps tactics under, such as "nmap".
func (c traceCall) tool() string {
	name, _, _ := strings.Cut(strings.TrimSpace(c.Command), " ")
	if name == "" {
		return "command"
	}
	return name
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
