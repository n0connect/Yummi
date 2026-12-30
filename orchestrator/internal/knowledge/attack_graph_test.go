package knowledge

import (
	"context"
	"strings"
	"testing"
)

func TestAttackGraph_IngestPathsScopeAndDedup(t *testing.T) {
	ctx := context.Background()
	s := memStore(t)

	// Program scope rule: *.acme.local in scope, admin.acme.local excluded.
	if _, err := s.SaveScopeRule(ctx, ScopeRule{SessionID: "s1", Pattern: "*.acme.local", Kind: ScopeInclude}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveScopeRule(ctx, ScopeRule{SessionID: "s1", Pattern: "admin.acme.local", Kind: ScopeExclude}); err != nil {
		t.Fatal(err)
	}

	nmapOut := `Starting Nmap 7.94
80/tcp open http Apache httpd 2.4.49
22/tcp open ssh OpenSSH 8.9p1`
	s.IngestToolOutput(ctx, "s1", "nmap -sV 198.51.100.10", nmapOut, "agent")
	// Re-ingesting the same output must deduplicate, not double rows.
	s.IngestToolOutput(ctx, "s1", "nmap -sV 198.51.100.10", nmapOut, "agent")

	nodes := s.ListGraphNodes("s1", "", "")
	if len(nodes) != 3 {
		t.Fatalf("expected 3 deduplicated nodes (host + 2 ports), got %d: %+v", len(nodes), nodes)
	}
	if assets, err := s.ListAssets(ctx, "s1"); err != nil || len(assets) < 3 {
		t.Fatalf("expected legacy ASM assets to be populated too, got %d (err=%v)", len(assets), err)
	}

	// Out-of-scope host is automatically tagged out_of_scope.
	if err := s.UpsertNode(ctx, GraphNode{SessionID: "s1", CanonicalKey: "host:admin.acme.local", Kind: "host", Label: "admin.acme.local"}); err != nil {
		t.Fatal(err)
	}
	summary := s.RenderGraphSummary("s1", 1400)
	if !strings.Contains(summary, "OUT OF PROGRAM SCOPE") || !strings.Contains(summary, "admin.acme.local") {
		t.Fatalf("expected out-of-scope warning in graph summary, got:\n%s", summary)
	}

	// Directed attack path BFS.
	_ = s.UpsertNode(ctx, GraphNode{SessionID: "s1", CanonicalKey: "cred:daemon", Kind: "credential", Label: "daemon shell"})
	_ = s.UpsertNode(ctx, GraphNode{SessionID: "s1", CanonicalKey: "host:db-01", Kind: "host", Label: "db-01"})
	_ = s.UpsertEdge(ctx, GraphEdge{SessionID: "s1", SrcKey: "port:198.51.100.10:80/tcp", Relation: "yields_credential", DstKey: "cred:daemon"})
	_ = s.UpsertEdge(ctx, GraphEdge{SessionID: "s1", SrcKey: "cred:daemon", Relation: "authenticates_to", DstKey: "host:db-01"})

	paths := s.FindAttackPaths("s1", "host:198.51.100.10", "host:db-01", 5)
	if len(paths) == 0 {
		t.Fatal("expected BFS path from 198.51.100.10 to db-01")
	}
}

func TestFindingDedupAndCrossSessionTargetSearch(t *testing.T) {
	ctx := context.Background()
	s := memStore(t)

	// First record as candidate, then upgrade to verified with same title.
	if err := s.RecordFinding(ctx, Finding{
		SessionID: "s1", Target: "shop.acme.com", Severity: "high", Title: "Apache 2.4.49 Path Traversal",
		Evidence: "403", Source: "agent", Verdict: "candidate",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordFinding(ctx, Finding{
		SessionID: "s1", Target: "shop.acme.com", Severity: "critical", Title: "apache 2.4.49 path traversal",
		Evidence: "uid=1(daemon) gid=1(daemon)", Source: "agent", Verdict: "verified", OracleKind: "active_poc",
	}); err != nil {
		t.Fatal(err)
	}

	findings := s.ListFindings("s1")
	if len(findings) != 1 {
		t.Fatalf("expected deduplicated 1 finding, got %d", len(findings))
	}
	if findings[0].Verdict != "verified" || findings[0].OracleKind != "active_poc" {
		t.Fatalf("expected upgraded verified/active_poc finding, got %+v", findings[0])
	}

	// Cross-session target search from a brand-new session s2 finds s1's finding.
	items := s.SearchMemory(ctx, "s2", "apache", "https://Shop.acme.com/login", 10)
	if len(items) == 0 || !strings.Contains(items[0].Text, "[prior session]") {
		t.Fatalf("expected prior-session target finding in cross-session search, got %+v", items)
	}
}

func TestSaveAssetDeduplicatesRepeatedIngest(t *testing.T) {
	ctx := context.Background()
	s := memStore(t)

	nmapOut := "80/tcp open  http    Apache httpd 2.4.49 ((Unix))\n"
	s.IngestToolOutput(ctx, "s1", "nmap -sV -sC -p - 198.51.100.10", nmapOut, "agent")
	s.IngestToolOutput(ctx, "s1", "nmap -sV --script=http-vuln* -p 80 198.51.100.10", nmapOut, "agent")
	s.IngestToolOutput(ctx, "s1", "nmap -sV --script 'http-vuln*' -p 80 198.51.100.10", nmapOut, "agent")

	assets, err := s.ListAssets(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 2 {
		t.Fatalf("expected 2 deduplicated assets (1 IP + 1 port), got %d: %+v", len(assets), assets)
	}
}

func TestIngestToolOutputIgnoresSandboxSelfAddresses(t *testing.T) {
	ctx := context.Background()
	s := memStore(t)

	s.IngestToolOutput(ctx, "s1", "nmap -sV 127.0.0.1", "5901/tcp open vnc\n", "agent")
	s.IngestToolOutput(ctx, "s1", "nmap -sV 172.20.0.10", "5901/tcp open vnc\n", "agent")
	s.IngestToolOutput(ctx, "s1", "httpx -u http://localhost:6080", "http://localhost:6080/vnc.html\n", "agent")

	if nodes := s.ListGraphNodes("s1", "", ""); len(nodes) != 0 {
		t.Fatalf("expected sandbox/loopback introspection to be ignored, got %+v", nodes)
	}
}

// Sessions are engagements of different clients. Only a target that is the same machine
// for both of them may bring a finding of one into the other.
func TestMemorySearchDoesNotLeakOtherSessions(t *testing.T) {
	ctx := context.Background()
	s := memStore(t)
	record(t, s,
		Finding{SessionID: "clientA", Severity: "high", Title: "Password table readable", Target: "shop.acme.com", Evidence: "secret-one", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Domain admin", Target: "10.0.0.5", Evidence: "secret-two", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Resolver leaks zones", Evidence: "secret-three: 8.8.8.8 answers for 198.51.100.7", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Pivot", Target: "198.51.100.20", Evidence: "secret-five: reaches 10.0.0.7", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Shared login", Target: "a.acme.com b.acme.com", Evidence: "secret-six", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Relay", Evidence: "secret-seven: 198.51.100.30 forwards to vault.bank.com", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Admin on dc01.lab", Target: "dc01.lab", Evidence: "secret-eight", Source: "agent"},
		Finding{SessionID: "clientA", Severity: "high", Title: "Open proxy", Evidence: "secret-four on 198.51.100.100", Source: "agent"},
	)
	for _, target := range []string{
		"", "%", "_", "e", "password", "secret", "acme", "acme.com", "com", "%.acme.com", "*.acme.com",
		"10.0.0.5", "10.0.0.0/24", "0.0.0.0/0", "8.8.8.8", "198.51.100.7", "198.51.100.10",
		"198.51.100.20", "a.acme.com", "a.acme.com b.acme.com",
		"198.51.100.30", "vault.bank.com", "dc01.lab", "router.home.arpa", "git.intra",
	} {
		for _, item := range s.SearchMemory(ctx, "clientB", "", target, 20) {
			t.Errorf("target %q shows client B a finding of client A: %s", target, item.Text)
		}
	}
	for target, want := range map[string]string{"shop.acme.com": "secret-one", "198.51.100.100": "secret-four"} {
		items := s.SearchMemory(ctx, "clientB", "", target, 20)
		if len(items) != 1 || !strings.Contains(items[0].Text, want) || !strings.Contains(items[0].Text, "[prior session]") {
			t.Errorf("target %q = %+v, want the one earlier finding on that host", target, items)
		}
	}
}
