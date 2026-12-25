package agent

import (
	"context"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
)

// ToolResult is the outcome of one command or tool call. IsError means that it
// ran and failed, and the model reads why. A Go error next to it means that the
// sandbox itself failed, which ends the task.
type ToolResult struct {
	Content  string
	IsError  bool
	Duration time.Duration
}

// Execer runs a shell command in the sandbox and waits for its end.
type Execer interface {
	Run(ctx context.Context, sessionID, command string) (ToolResult, error)
}

// MCPExecer is Execer for the cataloged tools of the sandbox-resident MCP server,
// which take structured arguments.
type MCPExecer interface {
	RunMCPTool(ctx context.Context, sessionID, tool string, args map[string]any, displayCommand string) (ToolResult, error)
}

// StoreExecer runs agent commands through the execution.Store pipeline so they
// appear in the UI and audit trail exactly like chat-approved commands.
type StoreExecer struct {
	store   *execution.Store
	hardCap time.Duration
}

// NewStoreExecer wraps an execution store. hardCap bounds total command time
// (pentest tools can run minutes; 0: DefaultHardCap).
func NewStoreExecer(store *execution.Store, hardCap time.Duration) *StoreExecer {
	if hardCap <= 0 {
		hardCap = DefaultHardCap
	}
	return &StoreExecer{store: store, hardCap: hardCap}
}

// Run enqueues the command and waits for it once, up to hardCap. A command that is
// still running then is reported as an error.
func (e *StoreExecer) Run(ctx context.Context, sessionID, command string) (ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	rec, err := e.store.Enqueue(ctx, sessionID, "", command, "agent_task")
	if err != nil {
		return ToolResult{}, apperr.Wrap(apperr.SandboxExecFailed, err, "enqueue")
	}
	return superviseRecord(ctx, e.store, rec.ID).finish(ctx, e.hardCap, "command")
}

// storeHandle supervises one running execution, a shell command or an MCP tool
// call, via the execution store.
type storeHandle struct {
	store *execution.Store
	recID string
	start time.Time
	// release ends the tie between the task and the execution.
	release func() bool
}

// superviseRecord ties an execution to ctx, the context of the task that started
// it: when the task is stopped, the execution is canceled too. Nobody is left to
// read its result.
func superviseRecord(ctx context.Context, store *execution.Store, recID string) *storeHandle {
	h := &storeHandle{store: store, recID: recID, start: time.Now()}
	h.release = context.AfterFunc(ctx, h.Cancel)
	return h
}

// finish waits once, up to limit. An execution that is still running then is
// canceled. what names it in the error.
func (h *storeHandle) finish(ctx context.Context, limit time.Duration, what string) (ToolResult, error) {
	final, waitErr := h.store.WaitForTerminal(h.recID, limit)
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	if waitErr != nil {
		h.Cancel()
		return ToolResult{}, apperr.New(apperr.ExecutionWaitTimeout, "wait timeout: %s did not finish within %s", what, limit)
	}
	h.release()
	return toolResultFromRecord(final, time.Since(h.start)), nil
}

// toolResultFromRecord converts a terminal execution.Record into the
// ToolResult shape the agent loop consumes.
func toolResultFromRecord(final execution.Record, dur time.Duration) ToolResult {
	switch final.Status {
	case execution.StatusCompleted:
		return ToolResult{Content: final.Output, Duration: dur}
	case execution.StatusCanceled:
		return ToolResult{Content: orDefault(final.Output, "command aborted"), IsError: true, Duration: dur}
	default: // failed
		return ToolResult{
			Content:  orDefault(final.Error, "execution failed") + "\n" + final.Output,
			IsError:  true,
			Duration: dur,
		}
	}
}

// Cancel requests cancellation of the running command. The store refuses it only
// when the execution has already ended, which is what the caller wants.
func (h *storeHandle) Cancel() { _, _ = h.store.Cancel(h.recID) }

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// StoreMCPExecer runs MCP-backed tool calls through the same execution.Store
// pipeline StoreExecer uses for shell commands — same audit trail, gateway
// scope check (via executor.processMCP), and heartbeat, just tagged with the
// tool name and structured arguments instead of a raw command string.
type StoreMCPExecer struct {
	store   *execution.Store
	hardCap time.Duration
}

// NewStoreMCPExecer wraps an execution store. hardCap bounds total tool-call
// time, same default and rationale as NewStoreExecer.
func NewStoreMCPExecer(store *execution.Store, hardCap time.Duration) *StoreMCPExecer {
	if hardCap <= 0 {
		hardCap = DefaultHardCap
	}
	return &StoreMCPExecer{store: store, hardCap: hardCap}
}

// RunMCPTool is StoreExecer.Run for a tool call.
func (e *StoreMCPExecer) RunMCPTool(ctx context.Context, sessionID, tool string, args map[string]any, displayCommand string) (ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	rec, err := e.store.EnqueueMCP(ctx, sessionID, "", tool, args, displayCommand, "agent_task")
	if err != nil {
		return ToolResult{}, apperr.Wrap(apperr.SandboxExecFailed, err, "enqueue mcp")
	}
	return superviseRecord(ctx, e.store, rec.ID).finish(ctx, e.hardCap, "mcp tool "+tool)
}
