package agent

import (
	"context"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
)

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

// Start enqueues the command and returns a handle to supervise it.
func (e *StoreExecer) Start(ctx context.Context, sessionID, command string) (ExecHandle, error) {
	h, err := e.start(ctx, sessionID, command)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (e *StoreExecer) start(ctx context.Context, sessionID, command string) (*storeHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rec, err := e.store.Enqueue(ctx, sessionID, "", command, "agent_task")
	if err != nil {
		return nil, apperr.Wrap(apperr.SandboxExecFailed, err, "enqueue")
	}
	return superviseRecord(ctx, e.store, rec.ID), nil
}

// Run is a convenience helper: Start + a single bounded wait. It preserves the
// simple path for callers/tests that do not need mid-run supervision.
// A non-done result within hardCap is reported as an infrastructure error.
func (e *StoreExecer) Run(ctx context.Context, sessionID, command string) (ToolResult, error) {
	h, err := e.start(ctx, sessionID, command)
	if err != nil {
		return ToolResult{}, err
	}
	return h.finish(ctx, e.hardCap, "command")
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
	res, done := h.Wait(limit)
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	if !done {
		h.Cancel()
		return ToolResult{}, apperr.New(apperr.ExecutionWaitTimeout, "wait timeout: %s did not finish within %s", what, limit)
	}
	return res, nil
}

// Wait blocks up to soft; returns (result, true) when the command reaches a
// terminal state, or (zero, false) if soft elapsed while it is still running.
// Each call starts a fresh bounded poll, so callers may Wait repeatedly to
// keep supervising a long-running command.
func (h *storeHandle) Wait(soft time.Duration) (ToolResult, bool) {
	final, err := h.store.WaitForTerminal(h.recID, soft)
	dur := time.Since(h.start)
	if err != nil {
		// Soft window elapsed while the command is still running.
		// (WaitForTerminal returns a timeout error rather than blocking.)
		return ToolResult{}, false
	}
	h.release()
	return toolResultFromRecord(final, dur), true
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

// EgressHold reports whether this execution is currently held awaiting operator
// egress approval, and the target it's blocked on. Returns ("", false) for any
// other state.
func (h *storeHandle) EgressHold() (string, bool) {
	rec, ok := h.store.Get(h.recID)
	if !ok || rec.Status != execution.StatusAwaitingEgressApproval {
		return "", false
	}
	return rec.EgressTarget, true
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

// RunMCPTool enqueues the tool call and blocks for a single bounded wait —
// the same simple synchronous shape StoreExecer.Run offers for the shell
// path (no mid-run supervision needed for these bounded pentest-tool calls).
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
