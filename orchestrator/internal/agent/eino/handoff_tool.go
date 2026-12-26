package eino

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
)

// handoffDeps is what delegating to specialists needs. The coordinator bounds how
// many run at once and lets the operator stop a single one.
type handoffDeps struct {
	taskRef
	subAgents   map[string]*Runner
	hints       map[string]string
	delegations *agent.DelegationCoordinator
	timeout     time.Duration
	trace       *runTrace
}

// handoffTarget is one specialist and what it is told about its subtask.
type handoffTarget struct {
	Role     string `json:"role"`
	Goal     string `json:"goal"`
	Known    string `json:"known"`
	Expected string `json:"expected"`
}

func (t handoffTarget) trimmed() handoffTarget {
	return handoffTarget{
		Role: strings.TrimSpace(t.Role), Goal: strings.TrimSpace(t.Goal),
		Known: strings.TrimSpace(t.Known), Expected: strings.TrimSpace(t.Expected),
	}
}

// handoffArgs takes one target, or a list of them that run at the same time.
type handoffArgs struct {
	handoffTarget
	Handoffs []handoffTarget `json:"handoffs"`
}

func (a handoffArgs) targets() []handoffTarget {
	if len(a.Handoffs) > 0 {
		return a.Handoffs
	}
	return []handoffTarget{a.handoffTarget}
}

func handoffInfo(subAgents map[string]*Runner, hints map[string]string) *schema.ToolInfo {
	return &schema.ToolInfo{
		Name: "handoff",
		Desc: fmt.Sprintf("Hand a focused subtask to a specialist: give role and goal, and known and expected when you can. "+
			"The specialist sees nothing else of your work. To delegate to several specialists AT ONCE, give handoffs, "+
			"a list of up to %d such objects: they run concurrently, not one after another. %s",
			agent.DefaultConcurrentSubAgents, buildRolesBlock(subAgents, hints)),
		ParamsOneOf: schema.NewParamsOneOfByParams(handoffParams()),
	}
}

// handoffParams requires role and goal of a listed object only: at the top level a
// call gives either them or handoffs.
func handoffParams() map[string]*schema.ParameterInfo {
	params := handoffTargetParams(false)
	params["handoffs"] = &schema.ParameterInfo{
		Type: "array", Desc: "Several specialists at once, instead of the fields above",
		ElemInfo: &schema.ParameterInfo{Type: "object", SubParams: handoffTargetParams(true)},
	}
	return params
}

func handoffTargetParams(required bool) map[string]*schema.ParameterInfo {
	text := func(desc string, required bool) *schema.ParameterInfo {
		return &schema.ParameterInfo{Type: "string", Desc: desc, Required: required}
	}
	return map[string]*schema.ParameterInfo{
		"role":     text("The specialist role to delegate to", required),
		"goal":     text("One clear sentence: the focused subtask", required),
		"known":    text("What is already established and what was ruled out, so it is not repeated", false),
		"expected": text("What the specialist has to return", false),
	}
}

type handoffTool struct{ deps handoffDeps }

func newHandoffTool(deps handoffDeps) *handoffTool { return &handoffTool{deps: deps} }

func (ht *handoffTool) Info(context.Context) (*schema.ToolInfo, error) {
	return handoffInfo(ht.deps.subAgents, ht.deps.hints), nil
}

// InvokableRun runs every target and returns all their results. They share one
// deadline, so that several take about as long as the slowest. What goes wrong with
// one of them is told to the model and does not end the task.
func (ht *handoffTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args handoffArgs
	if problem := decodeArgs(argumentsInJSON, &args); problem != "" {
		return problem, nil
	}
	shared, cancel := context.WithTimeout(ctx, ht.deps.timeout)
	defer cancel()

	targets := args.targets()
	answers := make([]string, len(targets))
	var running sync.WaitGroup
	for i, target := range targets {
		target = target.trimmed()
		sub, known := ht.deps.subAgents[target.Role]
		if !known || target.Goal == "" {
			answers[i] = fmt.Sprintf("handoff rejected: unknown role %q or empty goal; available roles are listed in this tool's description\n", target.Role)
			continue
		}
		ht.deps.emit(agent.ActHandoffIn, target.Role+" specialist delegated", "")
		id, childCtx, err := ht.deps.delegations.Begin(shared, ht.deps.taskID, target.Role, target.Goal)
		if err != nil {
			answers[i] = ht.refused(target, err.Error())
			continue
		}
		running.Go(func() {
			answers[i] = ht.delegate(childCtx, sub, id, target)
			// It counts as work of this run, or a turn that only delegates would look
			// like one that did nothing. It is no evidence: a model wrote it.
			ht.deps.trace.record("handoff "+target.Role, answers[i], evidenceNone)
		})
	}
	running.Wait()
	if err := ctx.Err(); err != nil {
		return "", err // the task itself was stopped
	}
	return strings.Join(answers, "\n"), nil
}

// delegate runs one specialist to its end and renders what it found.
func (ht *handoffTool) delegate(ctx context.Context, sub *Runner, id string, target handoffTarget) string {
	res, err := sub.runSubtask(ctx, ht.deps.taskRef, target, func(taskID string) {
		ht.deps.delegations.BindTask(id, taskID)
	})
	ht.deps.delegations.Finish(id, err)

	// What the specialist's commands printed can back a finding of the parent task
	// even if the specialist later hit its step budget, timed out, or failed.
	var calls []traceCall
	if res.ID != "" {
		calls = priorCalls(ht.deps.store, res.ID)
		for _, c := range calls {
			ht.deps.trace.record(c.Command, c.Result, c.worth)
		}
	}

	if err != nil {
		reason := err.Error()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = fmt.Sprintf("timed out after %s", ht.deps.timeout)
		}
		return ht.refusedWithWork(target, reason, calls)
	}

	// The summary is a model's text about output that the target controls, so it is
	// scanned like the output itself.
	summary := threatscan.StripANSI(res.Summary)
	var b strings.Builder
	fmt.Fprintf(&b, "Sub-agent %q completed subtask: %s\n", target.Role, target.Goal)
	if summary != "" {
		fmt.Fprintf(&b, "Summary: %s\n", summary)
		if banner := threatscan.Banner(summary); banner != "" {
			fmt.Fprintf(&b, "%s\n", banner)
		}
	}
	if len(res.Findings) > 0 {
		b.WriteString("Findings (also recorded to shared knowledge):\n")
		for _, f := range res.Findings {
			fmt.Fprintf(&b, "  - %s\n", f)
		}
	}
	ht.deps.emit(agent.ActHandoffOut, target.Role+" specialist completed the subtask", summary)
	return b.String()
}

// refused reports a specialist that could not start or did not get through.
func (ht *handoffTool) refused(target handoffTarget, reason string) string {
	return ht.refusedWithWork(target, reason, nil)
}

func (ht *handoffTool) refusedWithWork(target handoffTarget, reason string, calls []traceCall) string {
	ht.deps.emit(agent.ActHandoffOut, target.Role+" specialist could not complete the subtask", reason)
	var b strings.Builder
	fmt.Fprintf(&b, "Sub-agent %q failed on subtask %q: %s; handle it yourself or finish\n", target.Role, target.Goal, reason)
	if digest := threatscan.StripANSI(workLog(calls)); digest != "" {
		b.WriteString("Work completed before stopping:\n")
		b.WriteString(digest)
		b.WriteString("\n")
		if banner := threatscan.Banner(digest); banner != "" {
			fmt.Fprintf(&b, "%s\n", banner)
		}
	}
	return b.String()
}
