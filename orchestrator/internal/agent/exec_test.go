package agent

import (
	"context"
	"errors"
	osexec "os/exec"
	"testing"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
)

// TestStoreExecerStubCompletion verifies that StoreExecer correctly maps
// the execution store's built-in stub result to ToolResult.
// No processor is injected — the store's dry-run stub completes automatically.
func TestStoreExecerStubCompletion(t *testing.T) {
	es := execution.NewStore(databasetest.New(t))
	e := NewStoreExecer(es, 5*time.Second)

	result, err := e.Run(context.Background(), "sess-1", "whoami")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.IsError {
		t.Fatal("expected non-error result from stub execution")
	}
	if result.Content == "" {
		t.Fatal("expected non-empty stub output in Content")
	}
	if result.Duration <= 0 {
		t.Fatal("expected positive duration")
	}
}

// TestStoreExecerContextCancellation verifies that context cancellation
// is propagated as a Go error (not a ToolResult.IsError).
func TestStoreExecerContextCancellation(t *testing.T) {
	es := execution.NewStore(databasetest.New(t))
	e := NewStoreExecer(es, 30*time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately before Run

	_, err := e.Run(ctx, "sess-1", "sleep 10")
	if err == nil {
		t.Fatal("expected error from cancelled context")
	}
}

// TestStoreExecerTimeout verifies that WaitForTerminal respects the timeout.
// The store has no processor and processDelay defaults to 300ms; we use a
// 1ms timeout to force a timeout error.
func TestStoreExecerTimeout(t *testing.T) {
	es := execution.NewStore(databasetest.New(t))
	e := NewStoreExecer(es, 1*time.Millisecond) // far below 300ms stub delay

	_, err := e.Run(context.Background(), "sess-1", "slow-command")
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

// TestStoreExecerIntegration exercises real Docker exec via the sandbox bridge.
// Requires the sandbox container to be running.
func TestStoreExecerIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("integration: requires sandbox container (run without -short)")
	}
	t.Skip("integration test: run manually with sandbox container running")
}

func TestStoreMCPExecer_StubCompletion(t *testing.T) {
	es := execution.NewStore(databasetest.New(t))
	e := NewStoreMCPExecer(es, 5*time.Second)

	result, err := e.RunMCPTool(context.Background(), "sess-1", "nmap_scan", map[string]any{"target": "10.0.0.5"}, "nmap -sV 10.0.0.5")
	if err != nil {
		t.Fatalf("RunMCPTool: %v", err)
	}
	if result.IsError {
		t.Fatal("expected non-error result from stub execution")
	}
}

// realShellStore runs each command in a real shell.
func realShellStore(t *testing.T) *execution.Store {
	t.Helper()
	es := execution.NewStore(databasetest.New(t))
	es.SetProcessor(func(ctx context.Context, rec execution.Record) (string, error) {
		out, err := osexec.CommandContext(ctx, "sh", "-c", rec.Command).CombinedOutput()
		return string(out), err
	})
	return es
}

// executionRunners are the two ways a tool result is awaited. slow is a real
// process that would run for half a minute.
func executionRunners(es *execution.Store, limit time.Duration) map[string]func(context.Context) error {
	const slow = "exec sleep 30"
	return map[string]func(context.Context) error{
		"shell command": func(ctx context.Context) error {
			_, err := NewStoreExecer(es, limit).Run(ctx, "sess-1", slow)
			return err
		},
		"mcp tool": func(ctx context.Context) error {
			_, err := NewStoreMCPExecer(es, limit).RunMCPTool(ctx, "sess-1", "nmap_scan", map[string]any{"target": "10.0.0.5"}, slow)
			return err
		},
	}
}

func requireOnlyExecutionCanceled(t *testing.T, es *execution.Store) {
	t.Helper()
	recs := es.ListBySession("sess-1", 10)
	if len(recs) != 1 {
		t.Fatalf("want 1 execution, got %d", len(recs))
	}
	if recs[0].Status != execution.StatusCanceled {
		t.Fatalf("the execution is %s, want canceled", recs[0].Status)
	}
}

func TestExecutionIsCanceledWhenItsTaskIsStopped(t *testing.T) {
	for _, name := range []string{"shell command", "mcp tool"} {
		t.Run(name, func(t *testing.T) {
			es := realShellStore(t)
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			time.AfterFunc(100*time.Millisecond, stop)
			start := time.Now()
			err := executionRunners(es, time.Minute)[name](ctx)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Fatalf("the stop took %s to arrive", took)
			}
			requireOnlyExecutionCanceled(t, es)
		})
	}
}

func TestExecutionIsCanceledAtTheHardLimit(t *testing.T) {
	for _, name := range []string{"shell command", "mcp tool"} {
		t.Run(name, func(t *testing.T) {
			es := realShellStore(t)
			err := executionRunners(es, 100*time.Millisecond)[name](context.Background())
			if apperr.CodeOf(err) != apperr.ExecutionWaitTimeout {
				t.Fatalf("err = %v, want %s", err, apperr.ExecutionWaitTimeout.ID())
			}
			requireOnlyExecutionCanceled(t, es)
		})
	}
}
