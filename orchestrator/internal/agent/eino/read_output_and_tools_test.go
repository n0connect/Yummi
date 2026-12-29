package eino

import (
	"context"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

func TestReadOutputAndFullEvidenceVerification(t *testing.T) {
	trace := &runTrace{}
	raw := strings.Repeat("header-noise-line\n", 150) +
		"8080/tcp open http-proxy Apache Tomcat 9.0.50\n" +
		strings.Repeat("tail-noise-line\n", 150)
	compressed := compressObservation(raw)
	if strings.Contains(compressed, "Apache Tomcat 9.0.50") {
		t.Fatal("test setup error: expected middle line to be cut from compressed observation")
	}
	idx := trace.recordRaw("nmap -sV 198.51.100.10", compressed, raw, evidenceProven)
	if idx != 1 {
		t.Fatalf("expected index 1, got %d", idx)
	}

	// 1. JudgeFindings must verify quotes from the FULL raw output (even the cut middle).
	judged := agent.JudgeFindings([]agent.FindingClaim{{
		Title:    "Apache Tomcat 9.0.50 exposed on 8080",
		Evidence: "8080/tcp open http-proxy Apache Tomcat 9.0.50",
	}}, trace.evidence())
	if len(judged) != 1 || judged[0].Verdict != agent.VerdictVerified {
		t.Fatalf("expected verified finding from full raw output, got %+v", judged)
	}

	// 2. read_output tool must locate the cut line via query.
	tool := newReadOutputTool(trace)
	out, err := tool.InvokableRun(context.Background(), `{"index":1,"query":"Tomcat"}`)
	if err != nil {
		t.Fatalf("read_output error: %v", err)
	}
	if !strings.Contains(out, "Apache Tomcat 9.0.50") {
		t.Fatalf("expected query to find hidden middle line, got:\n%s", out)
	}
}

func TestDirectToolsForGroupsScoping(t *testing.T) {
	osintTools := directToolsForGroups([]string{"research", "browser"})
	joined := strings.Join(osintTools, ",")
	if !strings.Contains(joined, "web_search") || !strings.Contains(joined, "browser_open") {
		t.Fatalf("expected research+browser tools, got %s", joined)
	}
	if strings.Contains(joined, "nmap_scan") || strings.Contains(joined, "term_run") {
		t.Fatalf("osint toolset must not include scan/terminal tools, got %s", joined)
	}
}

func TestVerifyDoesNotFailRoutinePermissionDenied(t *testing.T) {
	out := "find: '/proc/1/fd': Permission denied\n/usr/local/bin/python3-suid\n"
	if o, reason := verify(agent.ToolResult{Content: out, IsError: false}); o != outcomeSuccess {
		t.Fatalf("routine exit-0 permission denied should stay outcomeSuccess, got %v (%s)", o, reason)
	}
}
