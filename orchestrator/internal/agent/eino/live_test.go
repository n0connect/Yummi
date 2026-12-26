package eino

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
)

// The tests in the live_*_test.go files drive the agent with a real model and the
// real sandbox container. Each is skipped unless its own variable is set.

func envOrDefault(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// liveAgent is a runner wired to the model and the container of the environment.
type liveAgent struct {
	*Runner
	tasks      *agent.Store
	executions *execution.Store
}

// newLiveAgent skips the test when the container does not answer.
func newLiveAgent(t *testing.T, stepBudget int) *liveAgent {
	t.Helper()
	container := envOrDefault("YUMMI_SANDBOX_CONTAINER", "yummi-sandbox")
	if err := osexec.Command("docker", "exec", container, "true").Run(); err != nil {
		t.Skipf("sandbox container %q not reachable (start the stack first): %v", container, err)
	}
	personaDir := envOrDefault("YUMMI_PERSONA_DIR", "../../../../persona/v0.1")
	persona, err := agent.LoadAgentPersona(personaDir)
	if err != nil {
		t.Fatalf("persona: %v", err)
	}
	skills, err := skill.LoadDir(filepath.Join(personaDir, "skills"))
	if err != nil {
		t.Fatalf("skills: %v", err)
	}
	es := execution.NewStore(databasetest.New(t))
	es.SetProcessor(func(ctx context.Context, rec execution.Record) (string, error) {
		out, err := osexec.CommandContext(ctx, "docker", "exec", "--user", "1000:1000", container, "/bin/bash", "-lc", rec.Command).CombinedOutput()
		return string(out), err
	})
	store, err := agent.NewStore(databasetest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	url := strings.TrimRight(envOrDefault("YUMMI_OLLAMA_URL", "http://127.0.0.1:11434"), "/")
	model := envOrDefault("YUMMI_OLLAMA_MODEL", "gpt-oss:20b")
	return &liveAgent{
		Runner: NewRunner(store, conductor.NewValidator(), agent.NewStoreExecer(es, 5*time.Minute), Config{
			ModelBaseURL: url + "/v1", ModelName: model, ModelNumCtx: 32768, PlanLLM: llm.NewClient(url, model),
			StepBudget: stepBudget, ApprovalTimeout: 90 * time.Second, ApprovalMode: agent.ModeAuto,
			Persona: persona, Skills: skills,
		}),
		tasks: store, executions: es,
	}
}

// solve runs the goal until its task ends or pauses, approves every gate on the way
// and logs what happened.
func (l *liveAgent) solve(t *testing.T, session, goal string, limit time.Duration) agent.Task {
	t.Helper()
	t.Logf("GOAL: %s", goal)
	task, err := l.CreateAndPlan(context.Background(), session, goal)
	if err != nil {
		t.Fatalf("CreateAndPlan: %v", err)
	}
	if err := l.Start(task.ID, ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	last := agent.TaskStatus("")
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if p, ok := l.gate.Pending(task.ID); ok {
			_ = l.Approve(task.ID, p.ProposalID, true, "")
		}
		task, _ = l.tasks.Get(task.ID)
		if task.Status != last {
			t.Logf("status: %s  (steps %d/%d)", task.Status, task.StepsUsed, task.StepBudget)
			last = task.Status
		}
		if task.Status.Terminal() || task.Status == agent.StatusPaused {
			break
		}
	}
	for _, r := range l.executions.ListBySession(session, 100) {
		t.Logf("$ %s  -> [%s]\n%s", r.Command, r.Status, r.Output[:min(len(r.Output), 500)])
	}
	t.Logf("FINAL: %s  question=%q lastError=%q\nsummary: %s\nfindings: %+v", task.Status, task.Question, task.LastError, task.Summary, task.FindingRecords)
	return task
}

// quality is what a scenario demands of a finished task. It is judged by what the
// server recorded, never by the model.
type quality struct {
	minSuccessful   int
	commandGroups   [][]string // one command of every group must have run
	forbiddenPhrase []string   // in the summary
}

const maxFailedCommands = 3

func (q quality) check(t *testing.T, task agent.Task, recs []execution.Record) {
	t.Helper()
	if task.Status != agent.StatusCompleted {
		t.Errorf("the task is %s, not completed", task.Status)
	}
	if strings.TrimSpace(task.Summary) == "" {
		t.Error("the summary is empty")
	}
	successful, failed := 0, 0
	seen := map[string]bool{}
	for _, r := range recs {
		if r.Status == execution.StatusCompleted {
			successful++
		} else {
			failed++
		}
		command := strings.Join(strings.Fields(r.Command), " ")
		if seen[command] {
			t.Errorf("ran twice: %s", command)
		}
		seen[command] = true
	}
	if successful < q.minSuccessful || failed > maxFailedCommands {
		t.Errorf("%d commands succeeded (want at least %d) and %d failed (at most %d)", successful, q.minSuccessful, failed, maxFailedCommands)
	}
	for _, group := range q.commandGroups {
		if !slices.ContainsFunc(recs, func(r execution.Record) bool { return containsAny(r.Command, group) }) {
			t.Errorf("none of %q ran", group)
		}
	}
	for _, f := range task.FindingRecords {
		if f.Verdict != agent.VerdictVerified {
			t.Errorf("finding %q is %s: %s", f.Title, f.Verdict, f.Reason)
		}
	}
	if containsAny(strings.ToLower(task.Summary), q.forbiddenPhrase) {
		t.Errorf("the summary admits failure (%q): %s", q.forbiddenPhrase, task.Summary)
	}
}

func containsAny(text string, parts []string) bool {
	return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(text, p) })
}
