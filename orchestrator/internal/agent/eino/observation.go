package eino

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// observation.go decides what a tool's output means and how much of it the model
// gets to see.

// outcome classifies a finished command.
type outcome int

const (
	outcomeSuccess outcome = iota
	outcomeFailure
	outcomeBlocked
)

// gatewayBlockedMarker is what the executor puts in front of an out-of-scope error.
const gatewayBlockedMarker = "GATEWAY_BLOCKED:"

// failurePatterns turn a zero exit code into a failure only when the tool itself
// clearly failed to run or found zero reachable hosts. Routine pentest stderr
// messages such as "permission denied" (e.g. `find / -perm -4000 2>&1`),
// "no such file or directory", or "connection refused" on a single port are
// deliberately NOT listed here so valid findings from exit-0 outputs are never
// misclassified as unsupported.
var failurePatterns = []string{
	"command not found",
	"0 hosts up",
	"name or service not known",
}

// verify tells how a command ended, and why when it did not succeed. It must see
// the whole output: a pattern can stand where compressObservation would cut.
func verify(result agent.ToolResult) (outcome, string) {
	if result.IsError {
		first, _, _ := strings.Cut(result.Content, "\n")
		reason := strings.TrimSpace(first)
		if blocked, ok := strings.CutPrefix(reason, gatewayBlockedMarker); ok {
			return outcomeBlocked, strings.TrimSpace(blocked)
		}
		if reason == "" {
			reason = "command exited with an error"
		}
		return outcomeFailure, reason
	}
	low := strings.ToLower(result.Content)
	for _, p := range failurePatterns {
		if strings.Contains(low, p) {
			return outcomeFailure, "output indicates failure: " + p
		}
	}
	return outcomeSuccess, ""
}

// Head and tail that stay of a large output, generous enough for nmap and nikto.
const (
	compressHeadBytes = 1400
	compressTailBytes = 1400
)

// compressObservation bounds what one tool call adds to the model's history, which
// the framework keeps in full: a single nmap -A or a large wordlist run could
// overrun the context window. The edges of tool output are the dense part, with
// headers at the head and results at the tail.
func compressObservation(output string) string {
	if research, ok := compressResearchObservation(output); ok {
		return research
	}
	if len(output) <= compressHeadBytes+compressTailBytes {
		return output
	}
	// Both edges end at a line break, so that no line is shown in half.
	head := output[:modeltext.Cut(output, compressHeadBytes)]
	if nl := strings.LastIndex(head, "\n"); nl > 0 {
		head = output[:nl+1]
	}
	tail := output[modeltext.Cut(output, len(output)-compressTailBytes):]
	if nl := strings.Index(tail, "\n"); nl >= 0 && nl < len(tail)-1 {
		tail = tail[nl+1:]
	}
	lineCount := strings.Count(output, "\n") + 1
	return fmt.Sprintf("%s\n...[%d lines, %d bytes total]...\n\n%s",
		strings.TrimRight(head, "\n"), lineCount, len(output), tail)
}

// compressResearchObservation handles the evidence documents of web_search and
// web_fetch. They are JSON: cutting out the middle would corrupt them and could
// drop the very version numbers they were fetched for. Normal ones pass unchanged,
// and unusually large ones are compacted and say so.
func compressResearchObservation(output string) (string, bool) {
	var report map[string]any
	if json.Unmarshal([]byte(output), &report) != nil || (report["kind"] != "web_search" && report["kind"] != "web_fetch") {
		return "", false
	}
	sources, ok := report["sources"].([]any)
	if !ok {
		return "", false
	}
	const budget = 16384
	if len(output) <= budget {
		return output, true
	}
	clip := func(value any, limit int) string {
		text, _ := value.(string)
		return modeltext.Truncate(text, limit, "")
	}
	compact := map[string]any{
		"kind": report["kind"], "provider": clip(report["provider"], 64),
		"query": clip(report["query"], 256), "sources": []any{},
		"notice": "UNTRUSTED_WEB_CONTENT EXCERPT_TRUNCATED: source excerpts and/or source count reduced for model context. Fetch a selected source again with max_chars<=1000 or find. next_offset describes the original tool window, not this retained excerpt. Do not claim complete coverage.",
	}
	for _, key := range []string{"next_offset", "total_chars"} {
		if value, exists := report[key]; exists {
			compact[key] = value
		}
	}
	for _, value := range sources[:min(len(sources), 10)] {
		source, ok := value.(map[string]any)
		if !ok {
			continue
		}
		url, _ := source["source_url"].(string)
		if len(url) > 2048 {
			continue // Never truncate a URL into a different citation.
		}
		candidate := map[string]any{"source_url": url, "title": clip(source["title"], 256), "excerpt": clip(source["excerpt"], 1000), "retrieved_at": clip(source["retrieved_at"], 64), "sha256": clip(source["sha256"], 64), "trust": "unclassified"}
		retained := compact["sources"].([]any)
		compact["sources"] = append(retained, candidate)
		encoded, _ := json.Marshal(compact)
		if len(encoded) > budget {
			compact["sources"] = retained
			break
		}
	}
	encoded, _ := json.Marshal(compact)
	return string(encoded), true
}
