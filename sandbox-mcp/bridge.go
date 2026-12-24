package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const bridgeHealthCheckBudget = 2 * time.Second

// toolBridge passes MCP tools of another server through. It owns one child
// process, reuses it for the lifetime of this server, and replaces it when it
// stops answering.
type toolBridge struct {
	name string // as the child sees its client, and as the log names it
	// prepare returns the command to connect to, after making sure that whatever
	// it needs is running. Called with mu held, so that a second caller waits for
	// the first one's launch instead of racing it into a duplicate.
	prepare func(ctx context.Context) (*exec.Cmd, error)

	mu           sync.Mutex
	client       *mcp.ClientSession
	instructions string
}

// session returns a live connection to the child, starting it if this is the
// first call or the previous one stopped responding.
func (b *toolBridge) session(ctx context.Context) (*mcp.ClientSession, error) {
	if err := requireSandboxRuntime(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.client != nil {
		healthCtx, cancel := context.WithTimeout(ctx, bridgeHealthCheckBudget)
		_, err := b.client.ListTools(healthCtx, nil)
		cancel()
		if err == nil {
			return b.client, nil
		}
		logFailure("replace bridge child", wrapFailure(codeBridgeCall, err, "health check"), "bridge", b.name)
		_ = b.client.Close() // it stopped answering; its exit status says nothing new
		b.client = nil
	}

	cmd, err := b.prepare(ctx)
	if err != nil {
		return nil, err
	}
	// Deliberately not ctx: the connection must outlive the tool call that
	// happens to open it, and the MCP server may cancel ctx when that returns.
	client := mcp.NewClient(&mcp.Implementation{Name: b.name, Version: "v1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, wrapFailure(codeBridgeStart, err, "failed to start %s", strings.Join(cmd.Args, " "))
	}
	b.client = session
	if init := session.InitializeResult(); init != nil {
		b.instructions = init.Instructions
	}
	return session, nil
}

// list returns the child's tools and its own usage guidance.
func (b *toolBridge) list(ctx context.Context) ([]*mcp.Tool, string, error) {
	session, err := b.session(ctx)
	if err != nil {
		return nil, "", err
	}
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, "", wrapFailure(codeBridgeCall, err, "list tools")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	guidance := b.instructions
	if guidance != "" {
		guidance += "\n\n"
	}
	return result.Tools, guidance, nil
}

// call runs one tool of the child and returns its text, or the raw result when
// it has none.
func (b *toolBridge) call(ctx context.Context, tool string, arguments map[string]any) (*mcp.CallToolResult, any, error) {
	session, err := b.session(ctx)
	if err != nil {
		return failResult(err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		return failResult(wrapFailure(codeBridgeCall, err, "tool %q failed", tool))
	}
	var text strings.Builder
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
			text.WriteString("\n")
		}
	}
	if text.Len() == 0 {
		raw, err := json.Marshal(result)
		if err != nil {
			return failResult(wrapFailure(codeBridgeCall, err, "result of tool %q", tool))
		}
		text.Write(raw)
	}
	if result.IsError {
		return failResult(newFailure(codeBridgeCall, "%s", text.String()))
	}
	return textResult(text.String())
}

func (b *toolBridge) shutdown() error {
	b.mu.Lock()
	client := b.client
	b.client = nil
	b.mu.Unlock()
	if client == nil {
		return nil
	}
	return client.Close()
}

func writeTool(text *strings.Builder, tool *mcp.Tool) {
	fmt.Fprintf(text, "- %s: %s\n", tool.Name, tool.Description)
}
