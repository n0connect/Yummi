package eino

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/shared/ansi"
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
	Role         string `json:"role" jsonschema_description:"The specialist role to delegate to"`
	Goal         string `json:"goal" jsonschema_description:"One clear sentence: the focused subtask"`
	Known        string `json:"known,omitempty" jsonschema_description:"What is already established and what was ruled out, so it is not repeated"`
	Expected     string `json:"expected,omitempty" jsonschema_description:"What the specialist has to return"`
	ResumeTaskID string `json:"resume_task_id,omitempty" jsonschema_description:"task_id of an earlier handoff to the same role whose open points say that it can be resumed; it goes on with its earlier work and gets new steps. Leave it out to start a new specialist"`
}

func (t handoffTarget) trimmed() handoffTarget {
	return handoffTarget{
		Role: strings.TrimSpace(t.Role), Goal: strings.TrimSpace(t.Goal),
		Known: strings.TrimSpace(t.Known), Expected: strings.TrimSpace(t.Expected),
		ResumeTaskID: strings.TrimSpace(t.ResumeTaskID),
	}
}

// handoffArgs takes one target, or a list of them that run at the same time.
type handoffArgs struct {
	handoffTarget
	Handoffs []handoffTarget `json:"handoffs,omitempty" jsonschema_description:"Several specialists at once, instead of the fields above"`
}

// JSONSchemaExtend requires role and goal of a listed object only: at the top level a
// call gives either them or handoffs.
func (handoffArgs) JSONSchemaExtend(s *jsonschema.Schema) { s.Required = nil }

func (a handoffArgs) targets() []handoffTarget {
	if len(a.Handoffs) > 0 {
		return a.Handoffs
	}
	return []handoffTarget{a.handoffTarget}
}

func handoffInfo(subAgents map[string]*Runner, hints map[string]string) *schema.ToolInfo {
	return toolInfo[handoffArgs]("handoff", fmt.Sprintf(
		"Hand a focused subtask to a specialist: give role and goal, and known and expected when you can. "+
			"The specialist sees nothing else of your work. To delegate to several specialists AT ONCE, give handoffs, "+
			"a list of up to %d such objects: they run concurrently, not one after another. %s",
		agent.DefaultConcurrentSubAgents, buildRolesBlock(subAgents, hints)))
}

type handoffTool struct{ deps handoffDeps }

func newHandoffTool(deps handoffDeps) tool.InvokableTool {
	ht := &handoffTool{deps: deps}
	return newTool(handoffInfo(deps.subAgents, deps.hints), ht.run)
}

// run runs every target and returns all their results. They share one deadline, so
// that several take about as long as the slowest. What goes wrong with one of them is
// told to the model and does not end the task.
func (ht *handoffTool) run(ctx context.Context, args handoffArgs) (string, error) {
	shared, cancel := context.WithTimeout(ctx, ht.deps.timeout)
	defer cancel()

	targets := args.targets()
	answers := make([]string, len(targets))
	var running sync.WaitGroup
	for i, target := range targets {
		target = target.trimmed()
		sub, known := ht.deps.subAgents[target.Role]
		if !known || target.Goal == "" {
			answers[i] = unfinished(target, handoffRefused,
				"unknown role or empty goal; available roles are listed in this tool's description", nil).render()
			continue
		}
		ht.deps.emit(agent.ActHandoffIn, target.Role+" specialist delegated", "")
		id, childCtx, err := ht.deps.delegations.Begin(shared, ht.deps.taskID, target.Role, target.Goal)
		if err != nil {
			answers[i] = ht.report(unfinished(target, startFailure(err), err.Error(), nil))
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
	ended, err := sub.runSubtask(ctx, ht.deps.taskRef, target, func(taskID string) {
		ht.deps.delegations.BindTask(id, taskID)
	})
	ht.deps.delegations.Finish(id, err)
	calls := ht.adoptEvidence(ended.ID)

	if err != nil {
		status, reason := stopReason(ctx, ended, err, ht.deps.timeout)
		res := unfinished(target, status, reason, calls)
		res.taskID = ended.ID
		if ended.Status == agent.StatusPaused {
			res.openPoints = reason + resumeHint
		}
		return ht.report(res)
	}
	return ht.report(handoffResult{
		taskID: ended.ID, target: target, status: handoffCompleted, summary: ended.Summary, findings: ended.Findings, calls: calls,
	})
}

// adoptEvidence makes what the specialist's commands printed back the findings of
// the parent task too, however the specialist ended. It returns those commands.
func (ht *handoffTool) adoptEvidence(taskID string) []traceCall {
	if taskID == "" {
		return nil
	}
	calls := priorCalls(ht.deps.store, taskID)
	for _, c := range calls {
		ht.deps.trace.record(c.Command, c.Result, c.worth)
	}
	return calls
}

// report tells the operator how a handoff ended and renders it for the model.
func (ht *handoffTool) report(res handoffResult) string {
	if res.status == handoffCompleted {
		ht.deps.emit(agent.ActHandoffOut, res.target.Role+" specialist completed the subtask", ansi.Strip(res.summary))
	} else {
		ht.deps.emit(agent.ActHandoffOut, res.target.Role+" specialist could not complete the subtask", res.openPoints)
	}
	return res.render()
}
