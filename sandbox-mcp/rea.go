package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/toolspec"
)

// rea.go bridges sandbox-mcp to REA (https://github.com/morluto/rea) —
// "Reverse Engineer Anything", a binary/application analysis toolkit — via
// REA's own `rea --mcp` stdio MCP server, the same bridge-not-rewrap pattern
// burp_bridge.go uses for Burp Suite.
//
// REA's CLI (`rea analyze`, `rea inspect-analysis-view`, ...) looked like the
// obvious thing to exec.Command-wrap, and an earlier version of this file did
// exactly that — but real verification against a built image caught it
// guessing wrong in two different ways (a nonexistent --json flag; a fully
// invented JSON shape for inspect-analysis-view's positional argument, which
// is actually an opaque "workflow" document REA's own docs never show a full
// example of). REA's MCP mode sidesteps all of that: `rea --mcp` serves 229
// tools (analyze_function, inspect_analysis_view, open_binary, list_procedures,
// decompile, ... — confirmed via a live tools/list, not the docs) with real
// JSON schemas the agent can read directly, over the same session-based
// "retained Evidence" model its own MCP instructions describe (open a target,
// work with it across several calls, call close_binary when done — state
// that would not survive a fresh CLI process per call anyway). Wrapping that
// surface by hand, tool by tool, isn't something 229 hand-guessed schemas
// could ever track safely as REA evolves; a generic pass-through can.
//
// Unlike Burp, REA needs no running GUI/display and no one-time manual setup
// — `rea --mcp` is a plain child process, spawned fresh and reused for the
// sandbox-mcp process's lifetime (or until it stops responding, at which
// point the next call respawns it).

var globalRea = &toolBridge{name: "yummi-sandbox-rea-bridge", prepare: prepareRea}

func prepareRea(context.Context) (*exec.Cmd, error) {
	if _, err := exec.LookPath("rea"); err != nil {
		return nil, wrapFailure(codeToolMissing, err, "sandbox REA (rea) missing")
	}
	return exec.Command("rea", "--mcp"), nil
}

// ── rea_list_tools ───────────────────────────────────────────────────────────

func reaListToolsHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.ReaListToolsArgs) (*mcp.CallToolResult, any, error) {
	tools, guidance, err := globalRea.list(ctx)
	if err != nil {
		return failResult(err)
	}
	filter := strings.ToLower(strings.TrimSpace(args.NameFilter))
	var sb strings.Builder
	sb.WriteString(guidance)
	matched := 0
	for _, t := range tools {
		if filter != "" && !strings.Contains(strings.ToLower(t.Name), filter) {
			continue
		}
		matched++
		writeTool(&sb, t)
	}
	fmt.Fprintf(&sb, "\n(%d of %d tools shown", matched, len(tools))
	if filter != "" {
		fmt.Fprintf(&sb, ", filtered by %q", args.NameFilter)
	}
	sb.WriteString(")\n")
	return textResult(sb.String())
}

// ── rea_call_tool ────────────────────────────────────────────────────────────

func reaCallToolHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.ReaCallToolArgs) (*mcp.CallToolResult, any, error) {
	name := strings.TrimSpace(args.ToolName)
	if name == "" {
		return refuse("tool_name is required (see rea_list_tools)")
	}
	return globalRea.call(ctx, name, args.Arguments)
}

func registerReaTools(server *mcp.Server) {
	addTool(server, "rea_list_tools", reaListToolsHandler)
	addTool(server, "rea_call_tool", reaCallToolHandler)
}
