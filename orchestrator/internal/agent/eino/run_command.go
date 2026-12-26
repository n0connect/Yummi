package eino

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/components/tool"

	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
)

// callReason is asked for by every tool that acts on the sandbox. It belongs to the
// approval and is never sent to the tool.
type callReason struct {
	Rationale string `json:"rationale" jsonschema_description:"One sentence: why this command, right now"`
	RiskLevel string `json:"risk_level" jsonschema_description:"Your own risk assessment: low, medium, high, or critical"`
}

type runCommandArgs struct {
	Command string `json:"command" jsonschema_description:"The exact shell command to run"`
	callReason
}

var runCommandInfo = toolInfo[runCommandArgs]("run_command",
	"Run a shell command in the audited sandbox and return its output. Use this for a one-shot command "+
		"whose whole answer comes back in this call. If the work must keep state across calls (a working "+
		"directory, a background job), a listener or server that keeps running, an interactive prompt you must "+
		"answer, or any shell you obtained on a target, use a persistent terminal instead: term_open, then term_run / term_wait / term_keys / term_read.")

func newRunCommandTool(pipe *pipeline) tool.InvokableTool {
	return newTool(runCommandInfo, func(ctx context.Context, args runCommandArgs) (string, error) {
		if strings.TrimSpace(args.Command) == "" {
			return "command cannot be empty", nil
		}
		call := toolCall{Command: args.Command, Rationale: args.Rationale, RiskLevel: args.RiskLevel}
		// A small model that knows the tool "term_open" still likes to write it as a
		// command line, which no shell can run. It means the tool, so it gets the tool.
		if name, mcpArgs, ok := sandboxmcp.CallFromShell(args.Command); ok && pipe.mcpExec != nil {
			call.Command, call.MCPTool, call.MCPArgs = sandboxmcp.RenderCommand(name, mcpArgs), name, mcpArgs
		}
		return pipe.run(ctx, call)
	})
}
