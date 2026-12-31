package eino

import (
	"fmt"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// continuation.go writes the opening message of another attempt. An attempt starts a
// fresh conversation, so the message has to carry the work that is already done.

const (
	// The first calls of a work log establish the topology, the last ones show the
	// current state. What stands between them is counted, never silently dropped.
	workLogHead = 3
	workLogTail = 17
	// workLogResult bounds each result, in characters.
	workLogResult = 300
)

func writeCalls(b *strings.Builder, calls []traceCall) {
	for _, c := range calls {
		result := modeltext.Truncate(modeltext.Clean(c.Result), workLogResult, "…")
		fmt.Fprintf(b, "- %s\n  RESULT: %s\n", strings.TrimSpace(c.Command), strings.ReplaceAll(result, "\n", "\n  "))
	}
}

// workLog renders the calls a task has made, bounded. It is empty without any.
func workLog(calls []traceCall) string {
	var b strings.Builder
	if omitted := len(calls) - workLogHead - workLogTail; omitted > 0 {
		writeCalls(&b, calls[:workLogHead])
		fmt.Fprintf(&b, "- … %d middle commands omitted for length; the most recent ones follow\n", omitted)
		calls = calls[len(calls)-workLogTail:]
	}
	writeCalls(&b, calls)
	return b.String()
}

// continuation names the goal, why there is another attempt, the work so far and
// what to do next.
func continuation(goal, why string, points []string, trace *runTrace, next string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Continuing the original goal: %s\n\n%s\n", goal, why)
	for i, p := range points {
		fmt.Fprintf(&b, "  %d) %s\n", i+1, strings.TrimSpace(p))
	}
	if log := workLog(trace.all()); log != "" {
		b.WriteString("\nWork already completed (do NOT repeat these):\n" + log)
	}
	b.WriteString("\n" + next)
	return b.String()
}

func incompleteGoalMessage(goal string, uncovered []string, trace *runTrace) string {
	return continuation(goal, "You called finish, but these parts were NOT genuinely attempted:", uncovered, trace,
		"Run a real command/tool for each part listed above, then call finish again once every part is genuinely done.")
}

func unseenGuidanceMessage(goal string, notes []string, trace *runTrace) string {
	return continuation(goal, "You called finish, but the operator sent guidance you have not seen yet. Read it and adjust before finishing:",
		notes, trace, "Act on the operator's guidance, then call finish again once it's been addressed.")
}

func moreStepsMessage(goal string, trace *runTrace) string {
	return continuation(goal, "The step budget ran out and was extended. Nobody is asked in auto mode.", nil, trace,
		"Take the most direct way to the goal, then call finish.")
}

func ownDecisionMessage(goal, question string, trace *runTrace) string {
	return continuation(goal, "You asked the operator a question, but nobody answers in auto mode:", []string{question}, trace,
		"Decide it yourself and continue toward the goal. If something is out of reach, call finish and name what was missing.")
}

func retryMessage(goal string, trace *runTrace) string {
	return continuation(goal, "The previous attempt was interrupted by a transient tool-call error, not a real problem "+
		"with the goal or your reasoning — just retry.", nil, trace, "Continue from here toward the goal.")
}
