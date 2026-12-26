package eino

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
)

func TestParseBudgetAnswer(t *testing.T) {
	cases := []struct {
		in    string
		extra int
		stop  bool
	}{
		{"stop", 0, true},
		{"Dur, yeter", 0, true},
		{"15", 15, false},
		{"devam et 40", 30, false}, // clamped to per-decision max
		{"", budgetDefaultGrant, false},
		{"continue please", budgetDefaultGrant, false},
	}
	for _, c := range cases {
		extra, stop := parseBudgetAnswer(c.in)
		if extra != c.extra || stop != c.stop {
			t.Errorf("parseBudgetAnswer(%q) = (%d,%v), want (%d,%v)", c.in, extra, stop, c.extra, c.stop)
		}
	}
}

func TestParseBudgetAnswerOnlyStopsOnWholeStopAnswer(t *testing.T) {
	cases := []struct {
		in    string
		extra int
		stop  bool
	}{
		{"durum nedir, devam et", budgetDefaultGrant, false},
		{"finish the port scan first", budgetDefaultGrant, false},
		{"don't stop, 20 more", 20, false},
		{"stop", 0, true},
		{"dur", 0, true},
		{"bitir", 0, true},
		{"finish", 0, true},
		{"yeter", 0, true},
	}
	for _, c := range cases {
		extra, stop := parseBudgetAnswer(c.in)
		if extra != c.extra || stop != c.stop {
			t.Errorf("parseBudgetAnswer(%q) = (%d,%v), want (%d,%v)", c.in, extra, stop, c.extra, c.stop)
		}
	}
}

func TestGrantBudgetCapsAtTotal(t *testing.T) {
	if got := grantBudget(15, 10); got != 25 {
		t.Errorf("grantBudget(15,10)=%d want 25", got)
	}
	if got := grantBudget(110, 30); got != budgetMaxTotal {
		t.Errorf("grantBudget(110,30)=%d want %d", got, budgetMaxTotal)
	}
}

func TestIsBudgetExhausted(t *testing.T) {
	if !isBudgetExhausted(fmt.Errorf("node run: %w", adk.ErrExceedMaxIterations)) {
		t.Error("expected budget error to be recognised")
	}
	if isBudgetExhausted(errors.New("connection refused")) {
		t.Error("unrelated error must not be treated as budget exhaustion")
	}
}

func TestBudgetPauseQuestionOffersGrantOrStop(t *testing.T) {
	q := budgetPauseQuestion(15)
	for _, want := range []string{budgetPausePrefix, "15 steps", "stop"} {
		if !strings.Contains(q, want) {
			t.Errorf("pause question missing %q:\n%s", want, q)
		}
	}
}

func TestClaimRecognizesStepBudgetByPauseKindNotPrefix(t *testing.T) {
	store, err := agent.NewStore(databasetest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRunner(store, nil, nil, Config{StepBudget: 10})

	// 1. PauseKind=step_budget with non-English question text must grant steps.
	t1, err := store.Create("s1", "goal-1", 10)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Transition(t1.ID, agent.StatusPlanned, nil)
	_ = store.Transition(t1.ID, agent.StatusRunning, nil)
	_ = store.Transition(t1.ID, agent.StatusPaused, func(tk *agent.Task) {
		tk.PauseKind = agent.PauseStepBudget
		tk.Question = "Adım bütçesi doldu (10 adım)."
	})

	c1, err := r.claim(t1.ID, "15")
	if err != nil || c1 == nil {
		t.Fatalf("claim budget pause: c=%v err=%v", c1, err)
	}
	if c1.granted != 15 {
		t.Fatalf("expected granted=15 for PauseStepBudget regardless of question text, got %d", c1.granted)
	}

	// 2. PauseKind=question whose text happens to start with budgetPausePrefix must NOT grant steps or stop.
	t2, err := store.Create("s1", "goal-2", 10)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Transition(t2.ID, agent.StatusPlanned, nil)
	_ = store.Transition(t2.ID, agent.StatusRunning, nil)
	_ = store.Transition(t2.ID, agent.StatusPaused, func(tk *agent.Task) {
		tk.PauseKind = agent.PauseQuestion
		tk.Question = budgetPausePrefix + " appears in target log — should I inspect it?"
	})

	c2, err := r.claim(t2.ID, "15")
	if err != nil || c2 == nil {
		t.Fatalf("claim question pause: c=%v err=%v", c2, err)
	}
	if c2.granted != 0 {
		t.Fatalf("ordinary question pause must not be treated as step_budget, got granted=%d", c2.granted)
	}
}
