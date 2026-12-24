package main

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
)

const catalogTimeout = 15 * time.Second

// buildMCPCatalog renders the sandbox-mcp tool catalog for the graph
// backend: catalogLine is ONE compact, names-only line for the step prompt —
// see agent.Config.MCPCatalog's doc comment for why this must stay terse
// rather than a per-tool schema dump (graph re-renders its entire system
// prompt from scratch every step, with no conversation history to amortize
// the cost against). schemaHints is NOT prompt-injected at all — it is kept
// in memory and consulted only when a specific tool call actually fails
// (see node_tool.go's MCP branch), to turn a terse schema-validation
// rejection into something the model can self-correct from on the next
// attempt. Live-observed need for this: jinx-20b guessed term_open's session
// field was named "name"; the real field is "label", and the raw validator
// error ("unexpected additional properties") never said so — the model had
// no way to recover without this. Best-effort throughout: a failed or
// not-yet-up sandbox at startup just returns ("", nil), leaving MCP_TOOL
// unavailable for this process lifetime (degrades to graph's pre-existing
// shell-only behavior) — never fatal to orchestrator startup.
func buildMCPCatalog(ctx context.Context, client *sandboxmcp.Client) (catalogLine string, schemaHints map[string]string) {
	listCtx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	tools, err := client.ListTools(listCtx)
	if err != nil {
		slog.Warn("mcp catalog unavailable for graph backend; MCP_TOOL disabled until next restart", "error", err)
		return "", nil
	}
	names := make([]string, 0, len(tools))
	hints := make(map[string]string, len(tools))
	for _, t := range tools {
		names = append(names, t.Name)
		if fields := schemaFieldNames(t.InputSchema); len(fields) > 0 {
			hints[t.Name] = strings.Join(fields, ", ")
		}
	}
	sort.Strings(names)
	slog.Info("sandbox tool catalog loaded", "tool_count", len(names))
	return strings.Join(names, ", "), hints
}

// schemaFieldNames extracts property names from an MCP tool's client-side
// InputSchema — a map[string]any JSON Schema object per mcp.Tool's own doc
// comment ("From the client, this field will hold the default JSON
// marshaling of the server's input schema"). Returns nil on any shape this
// doesn't recognize rather than guessing.
func schemaFieldNames(inputSchema any) []string {
	schema, ok := inputSchema.(map[string]any)
	if !ok {
		return nil
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
