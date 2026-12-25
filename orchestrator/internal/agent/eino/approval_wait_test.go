package eino

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
)

// gatedCommand is a run_command tool with real stores, in front of an approval.
type gatedCommand struct {
	tasks      *agent.Store
	executions *execution.Store
	gate       *agent.Gate
	task       agent.Task
	tool       tool.InvokableTool
}

func newGatedCommand(t *testing.T, timeout time.Duration) gatedCommand {
	t.Helper()
	g := gatedCommand{tasks: openTestStore(t), executions: realShellStore(t), gate: agent.NewGate()}
	task, err := g.tasks.Create("sess-1", "goal", 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []agent.TaskStatus{agent.StatusPlanned, agent.StatusRunning} {
		if err := g.tasks.Transition(task.ID, status, nil); err != nil {
			t.Fatal(err)
		}
	}
	g.task = task
	g.tool = newRunCommandTool(&pipeline{
		taskRef: taskRef{store: g.tasks, sessionID: "sess-1", taskID: task.ID},
		gate:    g.gate,
		exec:    agent.NewStoreExecer(g.executions, 5*time.Second), validator: conductor.NewValidator(),
		approvalMode:    func() agent.ApprovalMode { return agent.ModeAskPermission },
		approvalTimeout: timeout,
	})
	return g
}

// invoke calls the tool the way the agent does: through Eino's own tools node in
// a compiled graph, which wraps every error that passes it.
func (g gatedCommand) invoke(ctx context.Context, t *testing.T) error {
	t.Helper()
	node, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{Tools: []tool.BaseTool{g.tool}})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := compose.NewChain[*schema.Message, []*schema.Message]().AppendToolsNode(node).Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(runCommandArgs{Command: "whoami", Rationale: "test", RiskLevel: "low"})
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := graph.Invoke(ctx, schema.AssistantMessage("", []schema.ToolCall{{
			ID: "call-1", Type: "function",
			Function: schema.FunctionCall{Name: "run_command", Arguments: string(args)},
		}}))
		ended <- err
	}()
	select {
	case err := <-ended:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the tool call is still blocked on the approval")
		return nil
	}
}

func (g gatedCommand) requireNothingRan(t *testing.T) {
	t.Helper()
	if recs := g.executions.ListBySession("sess-1", 10); len(recs) != 0 {
		t.Fatalf("a command ran without an approval: %+v", recs)
	}
	if _, pending := g.gate.Pending(g.task.ID); pending {
		t.Fatal("the gate still offers an approval that nobody waits for")
	}
}

func TestUnansweredApprovalPausesTheTask(t *testing.T) {
	g := newGatedCommand(t, 50*time.Millisecond)

	err := g.invoke(context.Background(), t)

	if !errors.Is(err, agent.ErrApprovalTimeout) {
		t.Fatalf("err = %v, want one that Run recognizes as ErrApprovalTimeout", err)
	}
	got, _ := g.tasks.Get(g.task.ID)
	if got.Status != agent.StatusPaused || got.Question != agent.UnansweredApproval("whoami") {
		t.Fatalf("status = %s, question = %q; want a paused task that says why", got.Status, got.Question)
	}
	g.requireNothingRan(t)
}

func TestStopEndsTheApprovalWait(t *testing.T) {
	g := newGatedCommand(t, time.Minute)
	runs := agent.NewActiveRuns()
	ctx, end := runs.Begin(context.Background(), g.tasks, g.task.ID)
	defer end()
	stopped := make(chan struct{})
	time.AfterFunc(100*time.Millisecond, func() {
		defer close(stopped)
		if err := runs.Stop(g.tasks, g.gate, g.task.ID); err != nil {
			t.Error(err)
		}
	})

	err := g.invoke(ctx, t)
	<-stopped // the wait ends first, the task is marked right after it

	if err == nil {
		t.Fatal("the tool call of a stopped task succeeded")
	}
	if got, _ := g.tasks.Get(g.task.ID); got.Status != agent.StatusStopped {
		t.Fatalf("status = %s, want stopped", got.Status)
	}
	g.requireNothingRan(t)
}
