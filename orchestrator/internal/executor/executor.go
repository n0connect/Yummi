// Package executor wires the sandbox bridge and gateway scope checking into the
// execution store's processing pipeline.
package executor

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
)

// RunScopedCommand is the single call path that asks gateway whether a
// command's target is in scope and only then runs the command in the sandbox.
// It opens nothing: a target the gateway allows is already open in the packet
// filter, and one that is not has to be approved by the operator first
// (UnlockEgressTarget). Every Go code path
// that executes a pentest command — the agent/chat pipeline (ProcessFunc,
// below) and the API's direct-exec endpoint — must route through this
// function (or its streaming counterpart, RunScopedCommandStream). Gateway
// is the only component that decides "is this target reachable"; this
// function never makes that decision itself, only asks. Thin wrapper around
// RunScopedCommandStream with a nil onChunk.
func RunScopedCommand(ctx context.Context, bridge *sandbox.Bridge, pc *gateway.Client, command string, pinnedIPs ...string) (*sandbox.Result, error) {
	return RunScopedCommandStream(ctx, bridge, pc, command, nil, pinnedIPs...)
}

// RunScopedCommandStream is RunScopedCommand's streaming counterpart: the
// exact same scope-check-then-exec shape (same target extraction, same
// per-target gateway checks), but the final exec
// goes through sandbox.Bridge.ExecStream with onChunk so a caller can
// observe the command's stdout/stderr as it arrives instead of only once it
// finishes. onChunk may be nil, in which case behavior is identical to
// RunScopedCommand.
func RunScopedCommandStream(ctx context.Context, bridge *sandbox.Bridge, pc *gateway.Client, command string, onChunk func(source string, chunk []byte), pinnedIPs ...string) (*sandbox.Result, error) {
	if bridge == nil {
		return nil, apperr.New(apperr.SandboxUnavailable, "sandbox bridge not configured")
	}

	targets := scope.ExtractTargets(command)
	if len(targets) == 0 {
		return bridge.ExecStream(ctx, command, onChunk)
	}
	if pc == nil {
		return nil, apperr.New(apperr.ScopeCheckUnavailable, "gateway scope check unavailable: client not configured")
	}

	// Every explicit target has to pass before anything runs. Otherwise a command
	// could name an allowed host first and an out-of-scope host later.
	for _, target := range targets {
		var approved []string
		if len(targets) == 1 {
			approved = pinnedIPs
		}
		if err := checkTargetScope(ctx, pc, target, approved, command); err != nil {
			return nil, err
		}
	}
	return bridge.ExecStream(ctx, command, onChunk)
}

// sandboxMCPClient is the minimal surface Executor needs from
// *sandboxmcp.Client — narrowed to an interface so executor_test.go can use a
// plain struct in place of a real docker-exec-backed client.
type sandboxMCPClient interface {
	CallTool(ctx context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error)
}

// Executor connects approved commands to the sandbox container via gateway scope checks.
type Executor struct {
	bridge     *sandbox.Bridge
	gateway    *gateway.Client
	knowledge  *knowledge.Store
	sandboxMCP sandboxMCPClient
}

// New creates an Executor with the given sandbox bridge, gateway client,
// knowledge store (knowledge may be nil to disable procedural capture), and
// sandbox-MCP client (mcpClient may be nil — a record with a non-empty
// MCPTool then fails cleanly instead of panicking, matching this codebase's
// nil-safe-degradation pattern).
func New(bridge *sandbox.Bridge, pc *gateway.Client, ks *knowledge.Store, mcpClient sandboxMCPClient) *Executor {
	return &Executor{
		bridge:     bridge,
		gateway:    pc,
		knowledge:  ks,
		sandboxMCP: mcpClient,
	}
}

// recordWorkedTactic learns a target-scrubbed tactic from a SUCCESSFUL command
// only. Failed commands are deliberately not recorded: procedural memory is a
// library of approaches that worked, and a dead-end command written there was
// later recalled as "prior knowledge" and copied back into new runs (see
// knowledge.RecordTactic). Failure stays visible in the execution record and
// in the task's own observations. Nil store is a no-op.
func recordWorkedTactic(ctx context.Context, ks *knowledge.Store, command string) {
	if ks == nil || command == "" {
		return
	}
	if err := ks.RecordTactic(ctx, command, knowledge.OutcomeWorked, nil, ""); err != nil {
		slog.Warn("executor: record tactic failed", "error", err)
	}
}

// combinedOutput concatenates stdout and stderr into the single string form the
// execution record stores — shared
// by the shell (ProcessFunc) and MCP (processMCP) paths, whose result
// shapes are unified by mcpResultToSandboxResult specifically so this one
// formatter covers both.
func combinedOutput(result *sandbox.Result) string {
	var out strings.Builder
	if result.Stdout != "" {
		out.WriteString(result.Stdout)
	}
	if result.Stderr != "" {
		if out.Len() > 0 {
			out.WriteString("\n--- stderr ---\n")
		}
		out.WriteString(result.Stderr)
	}
	return out.String()
}

// handleExecError classifies a scoped-exec error for the caller: an egress
// approval hold is returned as-is (recEgressErr, true) so ProcessFunc/
// processMCP can hand it straight to the execution store; anything else is
// recorded as a failed tactic and reduced to (output, error) in the same
// shape ProcessFunc must return. Shared tail for both exec paths' error
// branches, which previously duplicated this classification identically.
func handleExecError(ctx context.Context, ks *knowledge.Store, command string, result *sandbox.Result, err error) (output string, outErr error) {
	var egressErr execution.EgressApprovalRequiredError
	if errors.As(err, &egressErr) {
		return "", egressErr
	}
	if result != nil {
		return result.Stderr, apperr.Wrap(apperr.CommandFailed, err, "command failed")
	}
	return "", err
}

// ProcessFunc returns an execution.ProcessFunc that can be registered
// on the execution store via SetProcessor.
func (e *Executor) ProcessFunc() execution.ProcessFunc {
	return func(ctx context.Context, rec execution.Record) (string, error) {
		if rec.MCPTool != "" {
			return e.processMCP(ctx, rec)
		}

		slog.Info("executor: running command",
			"execution_id", rec.ID,
			"session_id", rec.SessionID,
			"command", rec.Command,
		)

		approved, err := rec.ApprovedIPs()
		if err != nil {
			return "", err
		}

		// A no-op sink outside the store's own process() loop (execution.OutputSink
		// degrades gracefully — see its doc comment), so this line is safe even
		// when ProcessFunc is invoked directly, e.g. in tests.
		sink := execution.OutputSink(ctx)
		onChunk := func(source string, chunk []byte) {
			sink(source, string(chunk))
		}
		result, err := RunScopedCommandStream(ctx, e.bridge, e.gateway, rec.Command, onChunk, approved...)
		if err != nil {
			// Egress Ask mode: the gateway wants operator approval before the
			// target may be reached. Hold the execution (fail-closed, no
			// traffic) instead of failing it — ResolveEgress resumes or ends it.
			return handleExecError(ctx, e.knowledge, rec.Command, result, err)
		}

		out := combinedOutput(result)
		if result.ExitCode != 0 {
			return out, apperr.New(apperr.CommandFailed, "exit code %d", result.ExitCode)
		}
		recordWorkedTactic(ctx, e.knowledge, rec.Command)

		slog.Info("executor: command completed",
			"execution_id", rec.ID,
			"exit_code", result.ExitCode,
			"duration_ms", result.Duration,
		)

		return out, nil
	}
}

// processMCP handles a record dispatched through the sandbox-resident MCP
// server. It mirrors the shell path's scope-check-then-exec shape, using the
// record's already-structured target (sandboxmcp.Target) instead of
// scope.ExtractTargets.
func (e *Executor) processMCP(ctx context.Context, rec execution.Record) (string, error) {
	if e.sandboxMCP == nil {
		return "", apperr.New(apperr.SandboxToolsOffline, "sandbox MCP client not configured")
	}
	var args map[string]any
	if rec.MCPArgs != "" {
		if err := json.Unmarshal([]byte(rec.MCPArgs), &args); err != nil {
			return "", apperr.Wrap(apperr.ToolArgsInvalid, err, "invalid mcp args")
		}
	}
	execFn := func(ctx context.Context) (*sandbox.Result, error) {
		start := time.Now()
		callResult, err := e.sandboxMCP.CallTool(ctx, rec.MCPTool, args)
		if err != nil {
			return nil, apperr.Wrap(apperr.SandboxToolFailed, err, "mcp call failed")
		}
		if approval := researchApproval(rec.MCPTool, callResult); approval != nil {
			return nil, *approval
		}
		return mcpResultToSandboxResult(rec.Command, callResult, time.Since(start)), nil
	}

	// A tool with no target field at all (checksec_audit, radare2_disasm,
	// consolidate_hosts) touches no network — nothing for the gateway to
	// scope-check, and requiring one anyway made every such tool fail every
	// real dispatch (see sandboxmcp.NeedsTarget's doc comment). Every other
	// tool keeps the exact same scope-check-then-exec path as before.
	if sandboxmcp.NeedsTarget(rec.MCPTool) {
		if err := e.checkToolScope(ctx, rec, args); err != nil {
			return handleExecError(ctx, e.knowledge, rec.Command, nil, err)
		}
	}
	result, err := execFn(ctx)
	if err != nil {
		return handleExecError(ctx, e.knowledge, rec.Command, result, err)
	}

	out := combinedOutput(result)
	if result.ExitCode != 0 {
		return out, apperr.New(apperr.CommandFailed, "exit code %d", result.ExitCode)
	}
	recordWorkedTactic(ctx, e.knowledge, rec.Command)
	return out, nil
}

// checkToolScope asks the gateway about the target named in a tool's arguments.
func (e *Executor) checkToolScope(ctx context.Context, rec execution.Record, args map[string]any) error {
	target, ok := sandboxmcp.Target(rec.MCPTool, args)
	if !ok {
		return apperr.New(apperr.ToolTargetMissing, "mcp tool %q: no target found in arguments", rec.MCPTool)
	}
	approved, err := rec.ApprovedIPs()
	if err != nil {
		return err
	}
	return checkTargetScope(ctx, e.gateway, target, approved, rec.Command)
}

// mcpResultToSandboxResult adapts an MCP CallToolResult into the same
// *sandbox.Result shape the shell path returns, so downstream output
// formatting is identical either way. IsError maps to a synthetic non-zero
// exit code (1) — an MCP tool call carries a pass/fail flag, not a real
// process exit code.
func mcpResultToSandboxResult(command string, result *mcp.CallToolResult, dur time.Duration) *sandbox.Result {
	var text strings.Builder
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			if text.Len() > 0 {
				text.WriteString("\n")
			}
			text.WriteString(tc.Text)
		}
	}
	stdout, stderr, exitCode := text.String(), "", 0
	if result.IsError {
		stdout, stderr, exitCode = "", text.String(), 1
	}
	return &sandbox.Result{
		Command: command, ExitCode: exitCode,
		Stdout: stdout, Stderr: stderr, Duration: dur.Milliseconds(),
	}
}
