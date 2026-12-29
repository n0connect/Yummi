package eino

import "testing"

func TestLoopGuardDetectsExactDuplicate(t *testing.T) {
	g := &loopGuard{}
	if msg := g.check("nmap -sV 198.51.100.10"); msg != "" {
		t.Fatalf("first run should not be blocked, got: %s", msg)
	}
	if msg := g.check("nmap -sV 198.51.100.10"); msg == "" {
		t.Fatal("exact repeat should be blocked")
	}
}

func TestLoopGuardDetectsStuckRepeats(t *testing.T) {
	g := &loopGuard{}
	cmd := "whoami"
	var lastMsg string
	for i := 0; i < 3; i++ {
		lastMsg = g.check(cmd)
	}
	if lastMsg == "" {
		t.Fatal("3 identical commands should trip stuck detection")
	}
}

func TestLoopGuardDetectsToolThrash(t *testing.T) {
	g := &loopGuard{}
	cmds := []string{"ps -ef", "ps -ejH", "ps aux", "ps -el"}
	var lastMsg string
	for _, c := range cmds {
		lastMsg = g.check(c)
	}
	if lastMsg == "" {
		t.Fatal("4 trivially-different invocations of the same tool should trip thrash detection")
	}
}

func TestLoopGuardAllowsDistinctProgress(t *testing.T) {
	g := &loopGuard{}
	cmds := []string{
		"nmap -sV 198.51.100.10",
		"whatweb http://198.51.100.10",
		"gobuster dir -u http://198.51.100.10 -w /tmp/wordlist.txt",
		"curl -s http://198.51.100.10/robots.txt",
	}
	for _, c := range cmds {
		if msg := g.check(c); msg != "" {
			t.Fatalf("distinct commands making progress should never be blocked, got: %s (cmd=%s)", msg, c)
		}
	}
}

func TestLoopGuardAllowsStatefulInteractiveWorkflowsAndDistinctURLs(t *testing.T) {
	g := &loopGuard{}
	// 1. browser_snapshot -> browser_interact -> browser_snapshot must NOT be blocked.
	if msg := g.check("browser_snapshot"); msg != "" {
		t.Fatalf("first snapshot blocked: %s", msg)
	}
	g.recordResult("browser_snapshot", "page before click")
	if msg := g.check("browser_interact click @e3"); msg != "" {
		t.Fatalf("interact blocked: %s", msg)
	}
	g.recordResult("browser_interact click @e3", "clicked")
	if msg := g.check("browser_snapshot"); msg != "" {
		t.Fatalf("post-click snapshot must not be blocked: %s", msg)
	}
	g.recordResult("browser_snapshot", "page after click")

	// 2. Four distinct term_run commands inside a live shell must NOT be blocked.
	for _, cmd := range []string{
		"term_run[rev]: id",
		"term_run[rev]: ls -la /home",
		"term_run[rev]: cat /home/user.txt",
		"term_run[rev]: find / -perm -4000 2>/dev/null",
	} {
		if msg := g.check(cmd); msg != "" {
			t.Fatalf("distinct term_run %q must not be blocked: %s", cmd, msg)
		}
		g.recordResult(cmd, "output for "+cmd)
	}

	// 3. Four curl_probe calls against distinct URLs must NOT trigger tool thrash.
	for _, url := range []string{
		"curl_probe http://198.51.100.10/robots.txt",
		"curl_probe http://198.51.100.10/login",
		"curl_probe http://198.51.100.10/api/health",
		"curl_probe http://198.51.100.10/admin",
	} {
		if msg := g.check(url); msg != "" {
			t.Fatalf("distinct curl_probe %q must not be blocked: %s", url, msg)
		}
	}

	// 4. Repeating the exact same stateful call with zero state change DOES block.
	g2 := &loopGuard{}
	_ = g2.check("browser_snapshot")
	g2.recordResult("browser_snapshot", "identical DOM")
	_ = g2.check("browser_snapshot")
	g2.recordResult("browser_snapshot", "identical DOM")
	if msg := g2.check("browser_snapshot"); msg == "" {
		t.Fatal("consecutive identical stateful calls with zero output change should be blocked")
	}

	// 5. Four tweaked curl calls against the same host that all return identical
	// zero-progress output block the 5th attempt even when paths differ.
	g3 := &loopGuard{}
	for _, cmd := range []string{
		"curl -s http://198.51.100.10/a",
		"curl -s http://198.51.100.10/b",
		"curl -s http://198.51.100.10/c",
		"curl -s http://198.51.100.10/d",
	} {
		if msg := g3.check(cmd); msg != "" {
			t.Fatalf("attempt %q should run before zero-progress limit: %s", cmd, msg)
		}
		g3.recordResult(cmd, "500 Internal Server Error")
	}
	if msg := g3.check("curl -s http://198.51.100.10/e"); msg == "" {
		t.Fatal("expected zero-progress brake after 4 identical outputs on same tool+host")
	}
}
