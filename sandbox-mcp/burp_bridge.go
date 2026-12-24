package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// burp_bridge.go exposes Burp Suite's own official MCP extension
// (github.com/PortSwigger/mcp-server) as two sandbox-mcp tools, rather than
// reimplementing any of Burp's tool surface locally. PortSwigger ships a
// prebuilt stdio<->SSE proxy (mcp-proxy-all.jar) specifically so another
// program can reach the extension's SSE server (default
// http://127.0.0.1:9876) as a plain stdio MCP server — this file execs that
// proxy as a child process and bridges to it as an MCP *client*, the same
// shape sandbox-mcp itself presents to the orchestrator.
//
// The extension itself (burp-mcp-all.jar, fetched into the image by
// sandbox/Dockerfile) still has to be loaded into a running Burp Suite
// instance before the SSE server exists at all. PortSwigger's own docs
// describe only the manual Extensions-tab flow (Add > Java > select the
// jar > Next) for this — there's no documented CLI flag or config-file
// mechanism to pre-register an extension non-interactively on any Burp
// edition. So this bridge launches Burp itself (attached to the sandbox's
// always-on virtual desktop, the same DISPLAY browser_rod.go's Chromium
// uses) but makes no attempt to script that one dialog; if the MCP port
// never comes up, the error below tells the operator exactly what to click,
// once, through the sandbox desktop. That's a one-time step per container
// lifetime, not per call — once loaded, every later burp_* call just
// reconnects.
const (
	burpMCPHost          = "127.0.0.1"
	defaultBurpMCPPort   = "9876" // extension's documented default; override via YUMMI_BURP_MCP_PORT if changed in Burp's own MCP tab
	burpExtensionJarPath = "/opt/burp-mcp/burp-mcp-all.jar"
	burpProxyJarPath     = "/opt/burp-mcp/mcp-proxy-all.jar"
	burpLaunchTimeout    = 45 * time.Second
	burpDialTimeout      = 500 * time.Millisecond
)

func burpMCPPort() string {
	if p := strings.TrimSpace(os.Getenv("YUMMI_BURP_MCP_PORT")); p != "" {
		return p
	}
	return defaultBurpMCPPort
}

func burpMCPAddr() string {
	return net.JoinHostPort(burpMCPHost, burpMCPPort())
}

// burpSuite is the one shared GUI process of the sandbox. Guarded by the
// bridge's lock while launching and by its own while its exit is noted.
var burpSuite struct {
	mu      sync.Mutex
	running bool // true only between a successful launch and the process exiting
}

var globalBurp = &toolBridge{name: "yummi-sandbox-burp-bridge", prepare: prepareBurp}

// prepareBurp makes sure Burp Suite runs with its MCP extension answering, and
// returns the extension's own stdio proxy.
func prepareBurp(ctx context.Context) (*exec.Cmd, error) {
	if !burpPortReachable(burpDialTimeout) {
		if err := launchBurp(); err != nil {
			return nil, err
		}
		if !waitForBurpPort(ctx, burpLaunchTimeout) {
			return nil, newFailure(codeBridgeStart,
				"the MCP extension of Burp Suite is not responding on %s after %s. "+
					"On a fresh container this is expected: open the sandbox desktop, "+
					"and in Burp go to Extensions > Add > Extension type: Java > select "+
					"%s > Next. This is a one-time step for this container's lifetime — "+
					"every burp_* call after that loads automatically. "+
					"If Burp itself never opened, check that burpsuite is on PATH and "+
					"the sandbox desktop (DISPLAY=%s) is up",
				burpMCPAddr(), burpLaunchTimeout, burpExtensionJarPath, displayOrDefault())
		}
	}
	cmd := exec.Command("java", "-jar", burpProxyJarPath, "--sse-url", "http://"+burpMCPAddr())
	cmd.Stderr = os.Stderr
	return cmd, nil
}

// launchBurp starts burpsuite if it is not already running.
func launchBurp() error {
	burpSuite.mu.Lock()
	defer burpSuite.mu.Unlock()
	if burpSuite.running {
		return nil
	}
	path, err := exec.LookPath("burpsuite")
	if err != nil {
		return wrapFailure(codeToolMissing, err, "sandbox Burp Suite missing")
	}
	cmd := exec.Command(path)
	cmd.Env = append(os.Environ(), "DISPLAY="+displayOrDefault())
	if err := cmd.Start(); err != nil {
		return wrapFailure(codeBridgeStart, err, "failed to launch burpsuite")
	}
	burpSuite.running = true
	go func() {
		slog.Info("burpsuite exited", "result", fmt.Sprint(cmd.Wait()))
		burpSuite.mu.Lock()
		burpSuite.running = false
		burpSuite.mu.Unlock()
	}()
	return nil
}

func displayOrDefault() string {
	if d := os.Getenv("DISPLAY"); d != "" {
		return d
	}
	return ":1" // default TigerVNC display in sandbox, matching browser_rod.go
}

func burpPortReachable(timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", burpMCPAddr(), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func waitForBurpPort(ctx context.Context, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if burpPortReachable(burpDialTimeout) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(1 * time.Second):
		}
	}
	return false
}

// ── burp_list_tools ──────────────────────────────────────────────────────────

func burpListToolsHandler(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	tools, guidance, err := globalBurp.list(ctx)
	if err != nil {
		return failResult(err)
	}
	var sb strings.Builder
	sb.WriteString(guidance)
	fmt.Fprintf(&sb, "Burp MCP extension tools (%d):\n", len(tools))
	for _, t := range tools {
		writeTool(&sb, t)
	}
	if len(tools) == 0 {
		sb.WriteString("(none reported — check the extension's own MCP tab settings in Burp)\n")
	}
	return textResult(sb.String())
}

// ── burp_call_tool ───────────────────────────────────────────────────────────

type burpCallToolArgs struct {
	ToolName  string         `json:"tool_name" jsonschema:"the exact Burp MCP tool name, from burp_list_tools"`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"arguments for the tool, matching the schema burp_list_tools reports for it"`
}

func burpCallToolHandler(ctx context.Context, _ *mcp.CallToolRequest, args burpCallToolArgs) (*mcp.CallToolResult, any, error) {
	name := strings.TrimSpace(args.ToolName)
	if name == "" {
		return refuse("tool_name is required (see burp_list_tools)")
	}
	return globalBurp.call(ctx, name, args.Arguments)
}

func registerBurpTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "burp_list_tools",
		Description: "List the tools currently exposed by Burp Suite's own MCP extension (github.com/PortSwigger/mcp-server) — proxy history, Repeater, Scanner, Organizer, etc, depending on the Burp edition and the extension's own MCP-tab settings. Launches Burp Suite on the sandbox desktop on first use; on a fresh container this fails once with instructions to load the extension through the desktop (a one-time step), then works from then on.",
	}, burpListToolsHandler)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "burp_call_tool",
		Description: "Call one tool exposed by Burp Suite's MCP extension by name. Call burp_list_tools first for the current tool names and their expected arguments — Burp's own tool surface varies by edition and by the extension's MCP-tab settings, so nothing here is hardcoded to one fixed list.",
	}, burpCallToolHandler)
}
