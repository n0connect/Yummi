package main

import (
	"context"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/toolspec"
)

// wordlistDir defaults to the read-only /wordlists mount (docker-compose.yml)
// but is overridable for tests.
func wordlistDir() string {
	if d := os.Getenv("YUMMI_WORDLIST_DIR"); d != "" {
		return d
	}
	return toolspec.WordlistDir
}

// commonWordlistFallback is dirb's own bundled default wordlist, already
// present in the Kali-based sandbox image independent of the operator-
// populated /wordlists mount (docker-compose.yml: "${HOME}/.yummi/wordlists
// — place your own here", empty by default on a fresh install). Used ONLY
// as a fallback for the literal "common.txt" name — every tool schema in
// this package that takes a wordlist argument suggests exactly that
// filename as its example ("wordlist filename under /wordlists, e.g.
// common.txt"), so a fresh install where the operator hasn't populated
// anything yet makes that example fail outright. Live-observed: with no
// fallback, gobuster_dir was unusable on a fresh install, and the model
// spent 5-9 real step-budget turns rediscovering this exact same system
// path by trial and error (ls/find across candidate directories) on two
// separate live runs — once exhausting the entire step budget before
// finishing. Deliberately a single hardcoded path, not a general search
// across system wordlist directories for an arbitrary operator-supplied
// name — that would reopen exactly the kind of file-existence oracle the
// traversal rejection below exists to prevent.
// var, not const: overridden in tests, since the real path only exists
// inside the Kali-based sandbox image, not a bare `go test` environment.
var commonWordlistFallback = "/usr/share/dirb/wordlists/common.txt"

// resolveWordlist finds the file behind a wordlist name, which cannot leave
// wordlistDir().
func resolveWordlist(name string) (string, error) {
	path, err := toolspec.WordlistPath(wordlistDir(), name)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if bundled, _ := toolspec.WordlistPath(wordlistDir(), "common.txt"); path == bundled {
		if _, err := os.Stat(commonWordlistFallback); err == nil {
			return commonWordlistFallback, nil
		}
	}
	return "", newFailure(codeArgument, "wordlist %q not found under %s", name, wordlistDir())
}

// addTool registers a tool of the shared table with its handler.
func addTool[In any](server *mcp.Server, name string, handler mcp.ToolHandlerFor[In, any]) {
	spec, ok := toolspec.Lookup(name)
	if !ok {
		panic("no tool named " + name + " in toolspec")
	}
	mcp.AddTool(server, &mcp.Tool{Name: spec.Name, Description: spec.Description}, handler)
}

// addProgram registers a tool that runs one program.
func addProgram(server *mcp.Server, spec toolspec.Tool, run func(context.Context, toolspec.Command) (*mcp.CallToolResult, any, error)) {
	schema, err := spec.Schema()
	if err != nil {
		panic(err) // the table is part of this program
	}
	mcp.AddTool(server, &mcp.Tool{Name: spec.Name, Description: spec.Description, InputSchema: schema},
		func(ctx context.Context, _ *mcp.CallToolRequest, args map[string]any) (*mcp.CallToolResult, any, error) {
			cmd, err := spec.Build(args, resolveWordlist)
			if err != nil {
				return refuse("%s", err)
			}
			return run(ctx, cmd)
		})
}

// registerTools wires every cataloged tool onto server. Split out from
// main() so tests can build a server without also starting a stdio loop.
func registerTools(server *mcp.Server) {
	for _, spec := range toolspec.Programs() {
		run := runCommand
		if spec.Name == "screenshot_triage" {
			run = runScreenshots
		}
		addProgram(server, spec, run)
	}
	registerConsolidateTool(server)
	registerPassiveReconTool(server)
	registerTerminalTools(server)
	registerBrowserTools(server)
	registerResearchTools(server)
	registerReaTools(server)
	registerBurpTools(server)
}
