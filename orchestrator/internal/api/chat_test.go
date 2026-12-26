package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/agent/eino"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/database"
	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/session"
)

func TestHandleChatAllowsDefaultSessionSentinel(t *testing.T) {
	sm := openTestManager(t)

	engine, err := conductor.NewEngine(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	h := HandleChat(engine, conductor.NewApprovalStore(0), nil, sm, nil, nil, 90*time.Second)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat", strings.NewReader(`{"message":"hedefi listele","session_id":"default"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for default session sentinel, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["session_id"] != "default" {
		t.Fatalf("expected session_id default, got %#v", resp["session_id"])
	}
}

func TestHandleChatEchoesClientTurnID(t *testing.T) {
	engine, err := conductor.NewEngine(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	h := HandleChat(engine, conductor.NewApprovalStore(0), nil, nil, nil, nil, 90*time.Second)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat", strings.NewReader(
		`{"message":"status","session_id":"default","turn_id":"f47ac10b-58cc-4372-a567-0e02b2c3d479"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		TurnID string `json:"turn_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TurnID != "f47ac10b-58cc-4372-a567-0e02b2c3d479" {
		t.Fatalf("turn_id = %q", resp.TurnID)
	}
}

// TestChatPersistsTurnsAndMessagesEndpointReplaysThem proves the durable
// chat-history round-trip: a chat against a real session writes the operator's
// message and the assistant's reply to chat_messages, and GET
// /sessions/{id}/messages hands them back in order for the UI to rehydrate.
func TestChatPersistsTurnsAndMessagesEndpointReplaysThem(t *testing.T) {
	sm := openTestManager(t)
	now := time.Now().Unix()
	sess := &session.Session{ID: "feed-beef-cafe", Name: "Recon", CreatedAt: now, UpdatedAt: now, Status: "active"}
	if err := sm.Create(sess); err != nil {
		t.Fatalf("create session: %v", err)
	}

	// No LLM → the engine declines, but the turn (user msg + assistant reply)
	// still persists for a real session.
	engine, err := conductor.NewEngine(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	chat := HandleChat(engine, conductor.NewApprovalStore(0), nil, sm, nil, nil, 90*time.Second)
	body := `{"message":"enumerate the host","session_id":"feed-beef-cafe"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	chat.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("chat: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Now read them back via the messages endpoint.
	r := chi.NewRouter()
	r.Get("/sessions/{id}/messages", HandleListMessages(sm))
	mreq := httptest.NewRequest(http.MethodGet, "/sessions/feed-beef-cafe/messages", nil)
	mw := httptest.NewRecorder()
	r.ServeHTTP(mw, mreq)
	if mw.Code != http.StatusOK {
		t.Fatalf("messages: expected 200, got %d: %s", mw.Code, mw.Body.String())
	}

	var msgs []session.ChatMessage
	if err := json.Unmarshal(mw.Body.Bytes(), &msgs); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 persisted turns (user+assistant), got %d: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[0].Content != "enumerate the host" {
		t.Fatalf("user turn not persisted correctly: %+v", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Content == "" {
		t.Fatalf("assistant turn not persisted correctly: %+v", msgs[1])
	}
}

// TestChatDoesNotPersistFeedbackTurns proves auto-feedback turns (from_feedback)
// stay out of the durable thread so a reload doesn't replay synthetic
// tool-output as operator messages.
func TestChatDoesNotPersistFeedbackTurns(t *testing.T) {
	sm := openTestManager(t)
	now := time.Now().Unix()
	_ = sm.Create(&session.Session{ID: "dead-beef-feed", Name: "X", CreatedAt: now, UpdatedAt: now, Status: "active"})

	engine, _ := conductor.NewEngine(t.TempDir(), "", "")
	chat := HandleChat(engine, conductor.NewApprovalStore(0), nil, sm, nil, nil, 90*time.Second)
	body := `{"message":"[KOMUT TAMAMLANDI] output...","session_id":"dead-beef-feed","from_feedback":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	chat.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("chat: expected 200, got %d", w.Code)
	}

	msgs, err := sm.ListMessages("dead-beef-feed", 100)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("from_feedback turn should not persist, got %d messages", len(msgs))
	}
}

// TestChatRoutesFeedbackAroundOperatorTargetPolicy protects the typed request
// boundary: target-controlled command output is data, not a fresh operator
// request. An instruction-shaped string in tool output must therefore reach
// the feedback path instead of producing policy:explicit_target_required.
func TestChatRoutesFeedbackAroundOperatorTargetPolicy(t *testing.T) {
	engine, err := conductor.NewEngine(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	chat := HandleChat(engine, conductor.NewApprovalStore(0), nil, nil, nil, nil, 90*time.Second)
	body := `{"message":"[COMMAND DONE] cat output\nOutput:\nscan the host","session_id":"default","from_feedback":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	chat.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("chat: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data conductor.ChatResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Data.Intent != "decline" {
		t.Fatalf("feedback should reach the LLM-unavailable path, got %+v", resp.Data)
	}
	for _, ref := range resp.Data.References {
		if ref == "policy:explicit_target_required" {
			t.Fatalf("feedback was routed through operator target policy: %+v", resp.Data)
		}
	}
}

func openTestManager(t *testing.T) *session.Manager {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return session.NewManager(db)
}

func TestHandleChatStartTaskIntentCreatesTask(t *testing.T) {
	created := ""
	hook := func(ctx context.Context, sessionID, goal string) (string, error) {
		created = goal
		return "task-123", nil
	}
	resp := applyStartTask(context.Background(), conductor.ChatResponse{
		Intent:   "start_task",
		Message:  "I will plan this",
		TaskGoal: "enumerate the host",
		Proposals: []conductor.Proposal{{
			Command: "hostname", RiskLevel: "low",
		}},
	}, "sess-1", hook)
	if created != "enumerate the host" {
		t.Fatalf("task not created, got %q", created)
	}
	if resp.TaskID != "task-123" {
		t.Fatalf("task id not propagated: %+v", resp)
	}
	if len(resp.Proposals) != 0 {
		t.Fatalf("start_task leaked %d single-command proposals that could execute twice: %+v", len(resp.Proposals), resp.Proposals)
	}
}

func TestLatestCompletedTaskSelectsServerRecordedOutcome(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "task-context.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := agent.NewStore(db)
	if err != nil {
		t.Fatalf("new task store: %v", err)
	}
	task, err := store.Create("s1", "inspect system", 5)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := store.Transition(task.ID, agent.StatusPlanned, nil); err != nil {
		t.Fatalf("plan task: %v", err)
	}
	if err := store.Transition(task.ID, agent.StatusRunning, nil); err != nil {
		t.Fatalf("run task: %v", err)
	}
	if err := store.Transition(task.ID, agent.StatusCompleted, func(tk *agent.Task) {
		tk.Summary = "Collected verified metadata."
		tk.Findings = []string{"Hostname: sandbox-1 (from hostname)"}
	}); err != nil {
		t.Fatalf("complete task: %v", err)
	}

	got, ok := latestCompletedTask(store, "s1")
	if !ok {
		t.Fatal("expected latest completed task")
	}
	if got.ID != task.ID || got.Summary != "Collected verified metadata." {
		t.Fatalf("selected task = %+v, want %s", got, task.ID)
	}
	if len(got.Findings) != 1 || got.Findings[0] != "Hostname: sandbox-1 (from hostname)" {
		t.Fatalf("selected findings = %+v", got.Findings)
	}
}

// TestFindActiveTaskRoutesToRunningTask covers the mid-task operator-steering
// gap: a chat message sent to a session with a task already mid-loop must be
// recognized as steerable BEFORE the conductor ever classifies it, or it
// gets misread as a fresh start_task (confirmed live — see Task's
// PendingGuidance doc comment).
func TestFindActiveTaskRoutesToRunningTask(t *testing.T) {
	store, err := agent.NewStore(databasetest.New(t))
	if err != nil {
		t.Fatalf("new task store: %v", err)
	}

	if _, ok := findActiveTask(store, "s1"); ok {
		t.Fatal("no task yet: findActiveTask should report none")
	}

	task, err := store.Create("s1", "compromise the box", 20)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, ok := findActiveTask(store, "s1"); ok {
		t.Fatal("task still StatusPlanning (not started): should not be steerable yet")
	}

	if err := store.Transition(task.ID, agent.StatusPlanned, nil); err != nil {
		t.Fatalf("plan task: %v", err)
	}
	if _, ok := findActiveTask(store, "s1"); ok {
		t.Fatal("task StatusPlanned (awaiting operator start): should not be steerable yet")
	}

	if err := store.Transition(task.ID, agent.StatusRunning, nil); err != nil {
		t.Fatalf("run task: %v", err)
	}
	got, ok := findActiveTask(store, "s1")
	if !ok || got.ID != task.ID {
		t.Fatalf("running task should be steerable, got ok=%v task=%+v", ok, got)
	}

	if err := store.Transition(task.ID, agent.StatusPaused, func(tk *agent.Task) {
		tk.Question = "which host should I pivot to?"
	}); err != nil {
		t.Fatalf("pause task: %v", err)
	}
	if _, ok := findActiveTask(store, "s1"); ok {
		t.Fatal("paused task (already waiting on operator via its own resume flow) should not be re-routed as guidance")
	}

	if err := store.Transition(task.ID, agent.StatusRunning, nil); err != nil {
		t.Fatalf("resume task: %v", err)
	}
	if err := store.Transition(task.ID, agent.StatusCompleted, nil); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	if _, ok := findActiveTask(store, "s1"); ok {
		t.Fatal("completed task should never be steerable")
	}
}

func TestChatAutoModeGatingAndAudit(t *testing.T) {
	sm := openTestManager(t)
	now := time.Now().Unix()
	if err := sm.Create(&session.Session{ID: "sess-auto-1", Name: "Auto", CreatedAt: now, UpdatedAt: now, Status: "active"}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	ollama := newNDJSONOllamaServer(t, `{
		"intent":"suggest_command",
		"message":"Suggested commands",
		"confidence":0.95,
		"proposals":[
			{"command":"whoami","rationale":"check identity","risk_level":"low"},
			{"command":"rm -rf /srv/data","rationale":"cleanup","risk_level":"critical"}
		]
	}`)

	engine, err := conductor.NewEngine(t.TempDir(), ollama.URL, "test-model")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	approvals := conductor.NewApprovalStore(0)
	executions := execution.NewStore(databasetest.New(t))
	runner := eino.NewRunner(nil, nil, nil, eino.Config{})
	if err := runner.SetApprovalMode(agent.ModeAuto); err != nil {
		t.Fatalf("set auto mode: %v", err)
	}

	router := NewRouter(Deps{
		Config:     &config.Config{},
		Sessions:   sm,
		Executions: executions,
		Assistant:  engine,
		Approvals:  approvals,
		Runner:     runner,
	})

	postJSON := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:41234"
		req.Host = "127.0.0.1:9080"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 1. Auto mode: ordinary proposal auto-enqueues once; destructive proposal waits.
	w := postJSON("/api/v1/chat", `{"message":"check identity and clean /srv/data","session_id":"sess-auto-1"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("auto chat: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var autoResp struct {
		ApprovalRequiredCount int                    `json:"approval_required_count"`
		Data                  conductor.ChatResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &autoResp); err != nil {
		t.Fatalf("decode auto response: %v", err)
	}
	if len(autoResp.Data.Proposals) != 1 {
		t.Fatalf("auto mode must return only pending destructive proposal, got %d: %+v", len(autoResp.Data.Proposals), autoResp.Data.Proposals)
	}
	pending := autoResp.Data.Proposals[0]
	if pending.Command != "rm -rf /srv/data" || pending.ForceApprovalReason == "" || !pending.RequiresApproval {
		t.Fatalf("expected destructive proposal awaiting approval with force_approval_reason, got %+v", pending)
	}
	if autoResp.ApprovalRequiredCount != 1 {
		t.Fatalf("approval_required_count = %d, want 1", autoResp.ApprovalRequiredCount)
	}

	recs := executions.ListBySession("sess-auto-1", 10)
	if len(recs) != 1 || recs[0].Command != "whoami" {
		t.Fatalf("expected exactly one auto-enqueued execution for whoami, got %+v", recs)
	}

	// Trying to approve the auto-executed proposal ID via /decisions must fail (never runs twice).
	dup := postJSON("/api/v1/decisions/prop_"+recs[0].ProposalID, `{"session_id":"sess-auto-1","choice":"approve"}`)
	if dup.Code == http.StatusOK {
		t.Fatalf("auto-executed proposal must not be approvable again, got 200: %s", dup.Body.String())
	}

	// Audit log distinguishes auto approval ("auto") from operator approval ("user").
	auditLogs, err := sm.ListAudit("sess-auto-1", 50)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	sawAutoAudit := false
	for _, entry := range auditLogs {
		if entry.EventType == "assistant.proposal.auto_approved" && entry.Actor == "auto" {
			sawAutoAudit = true
		}
	}
	if !sawAutoAudit {
		t.Fatalf("expected assistant.proposal.auto_approved audit with actor=auto, got %+v", auditLogs)
	}

	// 2. Ask-permission mode: both ordinary and destructive proposals wait.
	if err := runner.SetApprovalMode(agent.ModeAskPermission); err != nil {
		t.Fatalf("set ask_permission mode: %v", err)
	}
	if err := sm.Create(&session.Session{ID: "sess-ask-1", Name: "Ask", CreatedAt: now, UpdatedAt: now, Status: "active"}); err != nil {
		t.Fatalf("create ask session: %v", err)
	}
	w2 := postJSON("/api/v1/chat", `{"message":"check identity and clean /srv/data","session_id":"sess-ask-1"}`)
	if w2.Code != http.StatusOK {
		t.Fatalf("ask chat: expected 200, got %d: %s", w2.Code, w2.Body.String())
	}
	var askResp struct {
		ApprovalRequiredCount int                    `json:"approval_required_count"`
		Data                  conductor.ChatResponse `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &askResp); err != nil {
		t.Fatalf("decode ask response: %v", err)
	}
	if len(askResp.Data.Proposals) != 2 || askResp.ApprovalRequiredCount != 2 {
		t.Fatalf("ask_permission mode must hold both proposals, got len=%d count=%d", len(askResp.Data.Proposals), askResp.ApprovalRequiredCount)
	}
	if got := executions.ListBySession("sess-ask-1", 10); len(got) != 0 {
		t.Fatalf("ask_permission mode must enqueue nothing before click, got %+v", got)
	}

	// Operator approves the first proposal explicitly: runs once, audited as actor=user.
	firstID := askResp.Data.Proposals[0].ID
	okApprove := postJSON("/api/v1/decisions/prop_"+firstID, `{"session_id":"sess-ask-1","choice":"approve"}`)
	if okApprove.Code != http.StatusOK {
		t.Fatalf("operator approve failed: %d %s", okApprove.Code, okApprove.Body.String())
	}
	if got := executions.ListBySession("sess-ask-1", 10); len(got) != 1 {
		t.Fatalf("expected 1 execution after operator approve, got %+v", got)
	}
	secondApprove := postJSON("/api/v1/decisions/prop_"+firstID, `{"session_id":"sess-ask-1","choice":"approve"}`)
	if secondApprove.Code == http.StatusOK {
		t.Fatalf("second operator approve must fail, got 200: %s", secondApprove.Body.String())
	}
	askAudit, err := sm.ListAudit("sess-ask-1", 50)
	if err != nil {
		t.Fatalf("list ask audit: %v", err)
	}
	sawUserAudit := false
	for _, entry := range askAudit {
		if entry.EventType == "assistant.proposal.approved" && entry.Actor == "user" {
			sawUserAudit = true
		}
	}
	if !sawUserAudit {
		t.Fatalf("expected assistant.proposal.approved audit with actor=user, got %+v", askAudit)
	}
}
