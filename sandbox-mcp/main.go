package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	setupLogging(os.Stderr)
	if err := run(); err != nil {
		logFailure("yummi-sandbox-mcp stopped", err)
		os.Exit(1)
	}
}

func run() error {
	if err := requireSandboxRuntime(); err != nil {
		return err
	}
	// These hold child processes that would outlive the server.
	defer closeOnExit("browser", globalBrowser.shutdown)
	defer closeOnExit("burp bridge", globalBurp.shutdown)
	defer closeOnExit("rea bridge", globalRea.shutdown)

	server := mcp.NewServer(&mcp.Implementation{Name: "yummi-sandbox", Version: "v1"}, nil)
	registerTools(server)
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		return wrapFailure(codeUnclassified, err, "serve MCP on stdio")
	}
	return nil
}

func closeOnExit(name string, shutdown func() error) {
	if err := shutdown(); err != nil {
		slog.Info("child process was already gone", "name", name, "error", err)
	}
}
