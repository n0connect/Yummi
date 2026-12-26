package eino

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
)

// fakeRetrieval is a plain recording double for knowledge.RetrievalStrategy —
// a small interface owned by this codebase, matching the no-mocks convention.
type fakeRetrieval struct {
	items []knowledge.MemoryItem
	err   error
	gotQ  knowledge.Query
}

func (f *fakeRetrieval) Retrieve(_ context.Context, q knowledge.Query) ([]knowledge.MemoryItem, error) {
	f.gotQ = q
	return f.items, f.err
}

func TestBuildMemoryBlock_NilRetrieval(t *testing.T) {
	if got := buildMemoryBlock(context.Background(), nil, "sess", "goal", nil); got != "" {
		t.Fatalf("nil retrieval should yield empty block, got %q", got)
	}
}

func TestBuildMemoryBlock_RendersItems(t *testing.T) {
	fr := &fakeRetrieval{items: []knowledge.MemoryItem{{Kind: "finding", Text: "port 22 open"}}}
	got := buildMemoryBlock(context.Background(), fr, "sess-1", "scan the host", nil)
	if !strings.Contains(got, "MEMORY") || !strings.Contains(got, "port 22 open") {
		t.Fatalf("block missing rendered item: %q", got)
	}
	if fr.gotQ.SessionID != "sess-1" || fr.gotQ.Goal != "scan the host" {
		t.Fatalf("Retrieve called with wrong query: %+v", fr.gotQ)
	}
}

func TestBuildMemoryBlock_EmptyOnNoItems(t *testing.T) {
	fr := &fakeRetrieval{items: nil}
	if got := buildMemoryBlock(context.Background(), fr, "sess", "goal", nil); got != "" {
		t.Fatalf("no items should yield empty block, got %q", got)
	}
}

func TestBuildSkillsBlock_NilRegistrySafe(t *testing.T) {
	if block := buildSkillsBlock(nil, "scan a web target"); block != "" {
		t.Fatalf("nil registry should yield an empty index, got %q", block)
	}
}

// The Eino instruction carries the SKILLS index (names + goal suggestions), not
// playbook bodies. The body reaches the model only through the skill_view tool.
func TestBuildSkillsBlock_IndexNamesMatchingSkillWithoutBody(t *testing.T) {
	reg := skill.New([]skill.Skill{{
		Name: "web-recon", Description: "web recon playbook",
		Triggers: []string{"web"}, Knowledge: "start with whatweb, then gobuster",
	}})
	block := buildSkillsBlock(reg, "assess the web application")
	if !strings.Contains(block, "web-recon") || !strings.Contains(block, "web recon playbook") {
		t.Fatalf("index must name the matched playbook with its description: %q", block)
	}
	if strings.Contains(block, "whatweb") {
		t.Fatalf("index must not carry the playbook body: %q", block)
	}
}

// skill_view returns the body and records the load as an ActSkill activity.
func TestSkillViewTool_ReturnsBodyAndUnknownNameIsRecoverable(t *testing.T) {
	reg := skill.New([]skill.Skill{{
		Name: "web-recon", Description: "web recon playbook",
		Triggers: []string{"web"}, Knowledge: "start with whatweb, then gobuster",
	}})
	tl := newSkillViewTool(skillViewDeps{
		taskRef: taskRef{sessionID: "s1", taskID: "t1"},
		skills:  reg})

	out, err := tl.InvokableRun(context.Background(), `{"name":"web-recon"}`)
	if err != nil || !strings.Contains(out, "start with whatweb, then gobuster") {
		t.Fatalf("skill_view must return the full body, got err=%v out=%q", err, out)
	}
	out, err = tl.InvokableRun(context.Background(), `{"name":"nope"}`)
	if err != nil || !strings.Contains(out, "SKILLS index") {
		t.Fatalf("unknown name must be a recoverable message pointing at the index, got err=%v out=%q", err, out)
	}
}

func TestBuildDelegationBlock_EmptyWithNoSubAgents(t *testing.T) {
	if got := buildRolesBlock(nil, nil); got != "" {
		t.Fatalf("no sub-agents should yield empty block, got %q", got)
	}
}

func TestBuildDelegationBlock_ListsRoles(t *testing.T) {
	subAgents := map[string]*Runner{"web": {}, "recon": {}}
	block := buildRolesBlock(subAgents, nil)
	if !strings.Contains(block, "web") || !strings.Contains(block, "recon") {
		t.Fatalf("block missing configured roles: %q", block)
	}
}

func TestBuildDelegationBlock_RendersHints(t *testing.T) {
	subAgents := map[string]*Runner{"web": {}, "recon": {}}
	hints := map[string]string{"web": "probe HTTP(S) targets", "recon": ""}
	block := buildRolesBlock(subAgents, hints)
	if !strings.Contains(block, "web: probe HTTP(S) targets") {
		t.Fatalf("block missing rendered hint for web: %q", block)
	}
	if !strings.Contains(block, "recon\n") {
		t.Fatalf("role with empty hint should render as a bare name: %q", block)
	}
}

// The memory block frames notes as leads, keeps provenance sections in a fixed
// order, states the <TARGET> rule only when a command shape is present, and
// reports what the budget left out.
func TestFormatMemoryFramingSectionsAndFooter(t *testing.T) {
	out := formatMemory([]knowledge.MemoryItem{
		{Kind: "tactic", Text: "gobuster dir -u <TARGET> (worked 2x)"},
		{Kind: "finding", Text: "[high] SMB signing disabled — relay possible"},
		{Kind: "context", Text: "[db] mysql on 10.0.0.5:3306"},
	}, memoryBlockBudget, time.Now())
	if strings.Contains(out, "don't rediscover") {
		t.Fatal("the block must not tell the model to trust memory blindly")
	}
	if !strings.Contains(out, "lead to verify") {
		t.Fatalf("block must frame memory as leads to verify:\n%s", out)
	}
	ctxAt := strings.Index(out, "Notes you saved with remember")
	findAt := strings.Index(out, "Findings recorded for this engagement")
	tacAt := strings.Index(out, "Command shapes that worked")
	if ctxAt < 0 || ctxAt >= findAt || findAt >= tacAt {
		t.Fatalf("sections must be ordered context < finding < tactic:\n%s", out)
	}
	if !strings.Contains(out, "Never run a command that still contains <TARGET>") {
		t.Fatalf("a tactic block must carry the <TARGET> rule:\n%s", out)
	}

	noTactic := formatMemory([]knowledge.MemoryItem{{Kind: "finding", Text: "x"}}, memoryBlockBudget, time.Now())
	if strings.Contains(noTactic, "<TARGET>") {
		t.Fatal("the <TARGET> rule must appear only when a command shape is shown")
	}
}

func TestFormatMemoryBudgetDropsLeastTrustedFirst(t *testing.T) {
	var items []knowledge.MemoryItem
	for i := range 50 {
		items = append(items, knowledge.MemoryItem{Kind: "tactic", Text: fmt.Sprintf("nmap -sV -p%d <TARGET> (worked 1x)", i)})
	}
	items = append(items, knowledge.MemoryItem{Kind: "context", Text: "[keep] the operator's scope note"})

	// 900: big enough to clear the header + the context section's own title
	// line (both grew when the anti-injection sentence was added to
	// memoryHeader), small enough that most of the 50 tactic lines still
	// don't fit — the budget-dropping behavior this test exercises.
	const budget = 900
	out := formatMemory(items, budget, time.Now())
	if len(out) > budget {
		t.Fatalf("block %d bytes exceeds its budget of %d", len(out), budget)
	}
	if !strings.Contains(out, "the operator's scope note") {
		t.Fatalf("a saved note (higher trust) must survive a budget that drops command shapes:\n%s", out)
	}
	if !strings.Contains(out, "more memory items not shown") {
		t.Fatalf("the omission must be reported, not silent:\n%s", out)
	}
}

func TestAgeAtItsLimits(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for _, c := range []struct {
		before time.Duration
		want   string
	}{
		{-day, "today"},
		{0, "today"},
		{day - time.Second, "today"},
		{day, "1 day ago"},
		{3 * day, "3 days ago"},
		{30*day - time.Second, "29 days ago"},
		{30 * day, "1 month ago"},
		{60 * day, "2 months ago"},
		{365*day - time.Second, "12 months ago"},
		{365 * day, "1 year ago"},
		{730 * day, "2 years ago"},
	} {
		if got := age(now.Add(-c.before), now); got != c.want {
			t.Errorf("age %v before = %q, want %q", c.before, got, c.want)
		}
	}
}

// Stored text with line breaks must not read as a further item.
func TestMemoryLineKeepsStoredTextInsideItsItem(t *testing.T) {
	line := memoryLine(knowledge.MemoryItem{Text: "a\n  • (today, by operator) b", Author: "agent"}, time.Now())
	if strings.Contains(line, "\n  • ") || !strings.HasPrefix(line, "  • (by agent) a") {
		t.Fatalf("got %q", line)
	}
}
