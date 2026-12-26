package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/agent/eino"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
)

// An operator reply must reach a task that is waiting for one, and must not
// be mistaken for an answer when no question is open.
func TestFindPausedTaskAwaitingAnswer(t *testing.T) {
	store, err := agent.NewStore(databasetest.New(t))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	task, err := store.CreateSubtask("sess-answer", "goal", 15, "")
	if err != nil {
		t.Fatalf("CreateSubtask: %v", err)
	}
	if _, ok := findPausedTaskAwaitingAnswer(store, "sess-answer"); ok {
		t.Fatal("a planned task must not be treated as awaiting an answer")
	}
	if err := store.Transition(task.ID, agent.StatusPlanned, nil); err != nil {
		t.Fatalf("Transition planned: %v", err)
	}
	if err := store.Transition(task.ID, agent.StatusRunning, nil); err != nil {
		t.Fatalf("Transition running: %v", err)
	}
	if err := store.Transition(task.ID, agent.StatusPaused, func(x *agent.Task) { x.Question = "Step budget exhausted (15 steps)." }); err != nil {
		t.Fatalf("Transition paused: %v", err)
	}
	got, ok := findPausedTaskAwaitingAnswer(store, "sess-answer")
	if !ok || got.ID != task.ID {
		t.Fatalf("paused task with a question should be found; got ok=%v id=%s", ok, got.ID)
	}
	if _, ok := findPausedTaskAwaitingAnswer(store, "other-session"); ok {
		t.Fatal("must not match tasks from another session")
	}
}

func TestChatNeverRoutesToPausedSpecialistWhileParentRunsOrAfterFinish(t *testing.T) {
	store, err := agent.NewStore(databasetest.New(t))
	if err != nil {
		t.Fatal(err)
	}

	// Real local HTTP server mimicking Ollama chat so the conductor can reply normally.
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"{\"intent\":\"answer\",\"message\":\"conductor reply\"}"},"done":true}`))
	}))
	t.Cleanup(llmSrv.Close)

	assistant, err := conductor.NewEngine("", llmSrv.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	runner := eino.NewRunner(store, nil, nil, eino.Config{ModelBaseURL: llmSrv.URL + "/v1", ModelName: "test"})
	router := NewRouter(Deps{
		Config:    &config.Config{OperatorAllowedPeers: "127.0.0.1/32"},
		Assistant: assistant,
		Tasks:     store,
		Runner:    runner,
	})

	parent, err := store.Create("sess-b2", "parent assessment", 15)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Transition(parent.ID, agent.StatusPlanned, nil)
	_ = store.Transition(parent.ID, agent.StatusRunning, nil)

	// Simulate a paused specialist (e.g. loaded from an older DB) with an open question.
	sub, err := store.CreateSubtask("sess-b2", "specialist recon", 5, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Transition(sub.ID, agent.StatusPlanned, nil)
	_ = store.Transition(sub.ID, agent.StatusRunning, nil)
	_ = store.Transition(sub.ID, agent.StatusPaused, func(x *agent.Task) {
		x.PauseKind = agent.PauseStepBudget
		x.Question = "Step budget exhausted (5 steps)."
	})

	if _, ok := findPausedTaskAwaitingAnswer(store, "sess-b2"); ok {
		t.Fatal("findPausedTaskAwaitingAnswer must ignore specialist sub-tasks")
	}

	// 1. While parent is running, chat message must steer the parent, NOT resume the specialist.
	w1 := doDecisionReq(t, router, http.MethodPost, "/api/v1/chat", map[string]any{
		"session_id": "sess-b2",
		"message":    "focus on port 443",
	})
	if w1.Code != http.StatusOK {
		t.Fatalf("chat while parent running: %d %s", w1.Code, w1.Body.String())
	}
	var resp1 struct {
		Data struct {
			Intent string `json:"intent"`
			TaskID string `json:"task_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.Data.Intent != "guidance_queued" || resp1.Data.TaskID != parent.ID {
		t.Fatalf("chat while parent running routed to %+v, want guidance_queued for parent %s", resp1.Data, parent.ID)
	}
	gotSub, _ := store.Get(sub.ID)
	if gotSub.Status != agent.StatusPaused {
		t.Fatalf("specialist must not be resumed by chat while parent runs; status=%s", gotSub.Status)
	}

	// 2. After parent finishes, chat message must go to conductor, NOT resume the specialist.
	_ = store.Transition(parent.ID, agent.StatusCompleted, func(x *agent.Task) { x.Summary = "done" })
	w2 := doDecisionReq(t, router, http.MethodPost, "/api/v1/chat", map[string]any{
		"session_id": "sess-b2",
		"message":    "what should we check next?",
	})
	if w2.Code != http.StatusOK {
		t.Fatalf("chat after parent finished: %d %s", w2.Code, w2.Body.String())
	}
	var resp2 struct {
		Data struct {
			Intent string `json:"intent"`
			TaskID string `json:"task_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if resp2.Data.Intent == "task_resumed" || resp2.Data.TaskID == sub.ID {
		t.Fatalf("chat after parent finished was hijacked by specialist: %+v", resp2.Data)
	}
	if !strings.Contains(w2.Body.String(), "conductor reply") {
		t.Fatalf("expected normal conductor reply after parent finished, got %s", w2.Body.String())
	}
}
