package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/toolspec"
)

// passive_recon_batch exists because subfinder/amass/theHarvester/gau are
// each independent and read-only — none depends on another's result — yet
// the only way to run them was one sequential MCP call (and one operator
// approval) per source, live-observed taking several minutes of pure
// wall-clock waiting for a phase that has no real ordering dependency at
// all. This runs all requested sources concurrently in ONE call/approval
// and reports each one's own success/failure independently — a slow or
// failing source (theHarvester timing out is common) never blocks or hides
// the others, matching the same multi-source-resilience philosophy the
// individual tools and osint-enum.yaml's methodology already rely on.
type passiveSource = struct{ Name, Tool string }

type passiveReconResult struct {
	source string
	text   string
	isErr  bool
}

func passiveReconBatchHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.PassiveReconBatchArgs) (*mcp.CallToolResult, any, error) {
	domain := strings.TrimSpace(args.Domain)
	if domain == "" {
		return refuse("domain is required")
	}
	if err := toolspec.RefuseFlag("domain", domain); err != nil {
		return refuse("%s", err)
	}
	outputDir := strings.TrimSpace(args.OutputDir)
	if outputDir == "" {
		return refuse("output_dir is required")
	}
	if !filepath.IsAbs(outputDir) {
		return refuse("output_dir %q must be an absolute path", outputDir)
	}

	runSet, err := resolvePassiveReconSources(args.Sources)
	if err != nil {
		return failResult(err)
	}

	results := make([]passiveReconResult, len(runSet))
	var wg sync.WaitGroup
	for i, source := range runSet {
		wg.Add(1)
		go func(i int, source passiveSource) {
			defer wg.Done()
			results[i] = runPassiveReconSource(ctx, source, domain, outputDir)
		}(i, source)
	}
	wg.Wait()

	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: formatPassiveReconResults(domain, results)}}}, nil, nil
}

// resolvePassiveReconSources validates and de-duplicates the requested
// source list, defaulting to every known source when none is given. It returns the
// tool behind each source.
func resolvePassiveReconSources(requested []string) ([]passiveSource, error) {
	if len(requested) == 0 {
		return toolspec.PassiveSources, nil
	}
	var runSet []passiveSource
	for _, name := range requested {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || slices.ContainsFunc(runSet, func(s passiveSource) bool { return s.Name == name }) {
			continue
		}
		known := slices.IndexFunc(toolspec.PassiveSources, func(s passiveSource) bool { return s.Name == name })
		if known < 0 {
			return nil, newFailure(codeArgument, "unknown source %q — must be one of subfinder, amass, theharvester, gau", name)
		}
		runSet = append(runSet, toolspec.PassiveSources[known])
	}
	if len(runSet) == 0 {
		return nil, newFailure(codeArgument, "sources must name at least one known passive source")
	}
	return runSet, nil
}

// runPassiveReconSource runs the source's own tool.
func runPassiveReconSource(ctx context.Context, source passiveSource, domain, outputDir string) passiveReconResult {
	args := map[string]any{"domain": domain}
	if source.Name == "amass" {
		args["passive"] = true
	}
	var result *mcp.CallToolResult
	spec, _ := toolspec.Lookup(source.Tool)
	cmd, err := spec.Build(args, resolveWordlist)
	if err == nil {
		result, _, err = runCommand(ctx, cmd)
	}
	text, isErr := "", err != nil
	if err != nil {
		text = err.Error()
	} else if result != nil {
		isErr = result.IsError
		if len(result.Content) > 0 {
			if t, ok := result.Content[0].(*mcp.TextContent); ok {
				text = t.Text
			}
		}
	}
	text += saveNote(filepath.Join(outputDir, "subs_"+source.Name+".txt"), text)
	return passiveReconResult{source: source.Name, text: text, isErr: isErr}
}

// formatPassiveReconResults reports every source's own outcome. The whole
// call is only IsError-worthy in spirit (still returned as a normal,
// non-error MCP result either way — see the caller) when every single
// source failed; a partial failure is the expected, tolerated shape this
// whole methodology already treats as normal, not a batch failure.
func formatPassiveReconResults(domain string, results []passiveReconResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Ran %d passive source(s) concurrently against %s:\n\n", len(results), domain)
	for _, r := range results {
		status := "ok"
		if r.isErr {
			status = "FAILED"
		}
		fmt.Fprintf(&b, "=== %s [%s] ===\n%s\n\n", r.source, status, r.text)
	}
	return b.String()
}

func registerPassiveReconTool(server *mcp.Server) {
	addTool(server, "passive_recon_batch", passiveReconBatchHandler)
}
