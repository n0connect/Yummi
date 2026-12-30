package eino

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/shared/ansi"
)

// handoffStatus is how a handoff ended.
type handoffStatus string

const (
	handoffCompleted       handoffStatus = "completed"
	handoffBudgetExhausted handoffStatus = "budget_exhausted"
	handoffTimedOut        handoffStatus = "timed_out"
	handoffFailed          handoffStatus = "failed"
	handoffRefused         handoffStatus = "refused"
)

// handoffNotice stands under every result: a summary is a model's text.
const handoffNotice = "A specialist's summary and findings are not evidence; only what its commands printed is."

// resumeHint stands behind the open points of a specialist that only paused.
const resumeHint = "; it can be resumed: hand off to the same role with this task_id as resume_task_id " +
	"and tell it in known what it needs, or handle the rest yourself"

// handoffResult is what the delegating agent hears of one specialist.
type handoffResult struct {
	taskID     string
	target     handoffTarget
	status     handoffStatus
	summary    string
	findings   []string
	calls      []traceCall
	openPoints string
}

// render gives every outcome the same fields in the same order. What the specialist
// wrote and what its commands printed is target-controlled, so it is stripped and
// scanned like tool output, and none of its lines can pass for a field.
func (res handoffResult) render() string {
	findings := ""
	for _, f := range res.findings {
		findings += "\n- " + f
	}
	fields := []struct{ name, value string }{
		{"summary", res.summary},
		{"findings", findings},
		{"commands tried", "\n" + workLog(res.calls)},
		{"open points", res.openPoints},
	}
	var b, scanned strings.Builder
	fmt.Fprintf(&b, "Specialist %q on goal: %s\nstatus: %s\n",
		res.target.Role, indentContinuations(ansi.Strip(res.target.Goal)), res.status)
	if res.taskID != "" {
		fmt.Fprintf(&b, "task_id: %s\n", res.taskID)
	}
	for _, field := range fields {
		value := strings.TrimSpace(ansi.Strip(field.value))
		scanned.WriteString(value + "\n")
		fmt.Fprintf(&b, "%s: %s\n", field.name, indentContinuations(orElse(value, "(none)")))
	}
	if banner := threatscan.Banner(scanned.String()); banner != "" {
		b.WriteString(banner + "\n")
	}
	b.WriteString(handoffNotice + "\n")
	return b.String()
}

// unfinished is the result of a specialist that did not complete, or never started.
func unfinished(target handoffTarget, status handoffStatus, reason string, calls []traceCall) handoffResult {
	return handoffResult{
		target: target, status: status, calls: calls,
		openPoints: reason + "; handle it yourself or finish",
	}
}

// stopReason says why a specialist that started did not complete. ended is its task
// as it stood before it was closed.
func stopReason(ctx context.Context, ended agent.Task, err error, timeout time.Duration) (handoffStatus, string) {
	switch {
	case ended.ID == "":
		return handoffRefused, err.Error()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return handoffTimedOut, fmt.Sprintf("timed out after %s", timeout)
	case ended.PauseKind == agent.PauseStepBudget:
		return handoffBudgetExhausted, "its step budget ran out before it finished"
	case ended.Question != "":
		return handoffFailed, "it stopped to ask: " + ended.Question
	default:
		return handoffFailed, err.Error()
	}
}

// startFailure is the status of a specialist that did not get a slot to run in.
func startFailure(err error) handoffStatus {
	if errors.Is(err, context.DeadlineExceeded) {
		return handoffTimedOut
	}
	return handoffRefused
}
