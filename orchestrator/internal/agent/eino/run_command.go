package eino

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
)

// callParams are the two fields every tool that acts on the sandbox asks for. They
// belong to the approval and are never sent to the tool.
var callParams = map[string]*schema.ParameterInfo{
	"rationale":  {Type: "string", Desc: "One sentence: why this command, right now", Required: true},
	"risk_level": {Type: "string", Desc: "Your own risk assessment: low, medium, high, or critical", Required: true},
}

// withCallParams returns params together with callParams.
func withCallParams(params map[string]*schema.ParameterInfo) *schema.ParamsOneOf {
	all := make(map[string]*schema.ParameterInfo, len(params)+len(callParams))
	for name, p := range params {
		all[name] = p
	}
	for name, p := range callParams {
		all[name] = p
	}
	return schema.NewParamsOneOfByParams(all)
}

var runCommandInfo = &schema.ToolInfo{
	Name: "run_command",
	Desc: "Run a shell command in the audited sandbox and return its output. Use this for a one-shot command " +
		"whose whole answer comes back in this call. If the work must keep state across calls (a working " +
		"directory, a background job), a listener or server that keeps running, an interactive prompt you must " +
		"answer, or any shell you obtained on a target, use a persistent terminal instead: term_open, then term_run / term_wait / term_keys / term_read.",
	ParamsOneOf: withCallParams(map[string]*schema.ParameterInfo{
		"command": {Type: "string", Desc: "The exact shell command to run", Required: true},
	}),
}

type runCommandArgs struct {
	Command   string `json:"command"`
	Rationale string `json:"rationale"`
	RiskLevel string `json:"risk_level"`
}

type runCommandTool struct{ pipe *pipeline }

func newRunCommandTool(pipe *pipeline) *runCommandTool { return &runCommandTool{pipe: pipe} }

func (rc *runCommandTool) Info(context.Context) (*schema.ToolInfo, error) { return runCommandInfo, nil }

func (rc *runCommandTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args runCommandArgs
	if problem := decodeArgs(argumentsInJSON, &args); problem != "" {
		return problem, nil
	}
	if strings.TrimSpace(args.Command) == "" {
		return "command cannot be empty", nil
	}
	call := toolCall{command: args.Command, rationale: args.Rationale, riskLevel: args.RiskLevel}
	// A small model that knows the tool "term_open" still likes to write it as a
	// command line, which no shell can run. It means the tool, so it gets the tool.
	if name, mcpArgs, ok := sandboxmcp.CallFromShell(args.Command); ok && rc.pipe.mcpExec != nil {
		call.command, call.mcpTool, call.mcpArgs = sandboxmcp.RenderCommand(name, mcpArgs), name, mcpArgs
	}
	return rc.pipe.run(ctx, call)
}
