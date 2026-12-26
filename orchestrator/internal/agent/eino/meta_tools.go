package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
)

// mcpLister is the minimal surface search_pentest_tools needs from
// *sandboxmcp.Client — narrowed to an interface so tests can use a plain
// struct in place of a real docker-exec-backed client (same pattern as
// executor.sandboxMCPClient).
type mcpLister interface {
	ListTools(ctx context.Context) ([]*mcp.Tool, error)
}

// ── search_pentest_tools ─────────────────────────────────────────────────
//
// The discovery half of the search-then-dispatch pattern: rather than
// declaring every cataloged sandbox-mcp tool as its own individually-typed
// Eino function (which stops scaling once the catalog grows much past a
// handful — every tool's full JSON schema rides along on every single LLM
// call), the model can search the live catalog on demand and read back
// name + description + JSON schema as text, then call run_pentest_tool
// (below) with the tool name and args it decided on. nmap_scan and its five
// siblings stay individually typed regardless — they are the highest-value,
// most commonly used tools, and a dedicated schema gives the model API-level
// enforced argument shapes those six benefit most from.

type searchPentestToolsArgs struct {
	Query string `json:"query,omitempty" jsonschema_description:"Optional keyword to filter by (matches tool name or description); omit to list everything"`
}

var searchPentestToolsInfo = toolInfo[searchPentestToolsArgs]("search_pentest_tools",
	"List the pentest tools available in the sandbox beyond the ones you already have dedicated functions for "+
		"(nmap_scan, whatweb_scan, curl_probe, gobuster_dir, ffuf_fuzz, nikto_scan). Returns each tool's name, "+
		"description, and parameter schema. Call this before run_pentest_tool if you're not sure a tool exists or "+
		"what arguments it takes. IMPORTANT: a tool listed here (e.g. nuclei_scan, sqlmap_scan) is NOT itself a "+
		"callable function — you cannot call it by name directly. Dispatch it through run_pentest_tool "+
		"(tool=\"<name>\", args={...matching its schema...}).")

func newSearchPentestToolsTool(lister mcpLister) tool.InvokableTool {
	return newTool(searchPentestToolsInfo, func(ctx context.Context, args searchPentestToolsArgs) (string, error) {
		tools, err := lister.ListTools(ctx)
		if err != nil {
			return "", apperr.Wrap(apperr.SandboxToolsOffline, err, "search_pentest_tools: list tools")
		}
		query := strings.ToLower(strings.TrimSpace(args.Query))
		var out strings.Builder
		for _, t := range tools {
			if !strings.Contains(strings.ToLower(t.Name+"\n"+t.Description), query) {
				continue
			}
			schemaJSON, _ := json.Marshal(t.InputSchema)
			fmt.Fprintf(&out, "%s: %s\n  schema: %s\n", t.Name, t.Description, schemaJSON)
		}
		if out.Len() == 0 {
			return fmt.Sprintf("no sandbox tools matched %q", args.Query), nil
		}
		return out.String(), nil
	})
}

// ── run_pentest_tool ─────────────────────────────────────────────────────
//
// The dispatch half: runs any tool that search_pentest_tools lists. Its rationale and
// risk level stand next to args, so they cannot end up in the tool's own schema.

type runPentestToolArgs struct {
	Tool string         `json:"tool" jsonschema_description:"The tool name, e.g. as returned by search_pentest_tools"`
	Args map[string]any `json:"args" jsonschema_description:"Arguments matching the tool's own schema (must include its target field)"`
	callReason
}

var runPentestToolInfo = toolInfo[runPentestToolArgs]("run_pentest_tool",
	"Run a sandbox pentest tool discovered via search_pentest_tools, using the exact argument names from its schema.")

func newRunPentestTool(pipe *pipeline) tool.InvokableTool {
	return newTool(runPentestToolInfo, func(ctx context.Context, args runPentestToolArgs) (string, error) {
		if strings.TrimSpace(args.Tool) == "" {
			return "tool is required", nil
		}
		if _, ok := sandboxmcp.Target(args.Tool, args.Args); !ok {
			return fmt.Sprintf("%s needs a non-empty target (call search_pentest_tools to check its schema)", args.Tool), nil
		}
		return pipe.run(ctx, catalogCall(args.Tool, args.Args, args.Rationale, args.RiskLevel))
	})
}
