package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
	"github.com/n0connect/yummi/orchestrator/internal/session"
)

// taskCreatorFunc creates an agent task from a chat start_task intent and
// returns the new task id.
type taskCreatorFunc func(ctx context.Context, sessionID, goal string) (string, error)

// steerableTaskStatus reports whether a task is actively mid-loop in a way
// an operator chat message can usefully steer — as opposed to StatusPlanned
// (not started yet — nothing running to steer) or StatusPaused (already
// stopped and waiting on the operator via its own ask_operator/resume flow,
// which is a different, already-correct path).
func steerableTaskStatus(status agent.TaskStatus) bool {
	switch status {
	case agent.StatusRunning, agent.StatusAwaitingApproval:
		return true
	default:
		return false
	}
}

// findPausedTaskAwaitingAnswer returns the most recent paused task that has
// an open question for the operator (budget pause or ask_operator).
func findPausedTaskAwaitingAnswer(taskStore *agent.Store, sessionID string) (agent.Task, bool) {
	if taskStore == nil || sessionID == "" {
		return agent.Task{}, false
	}
	for _, t := range taskStore.ListBySession(sessionID, 10) {
		if t.Status == agent.StatusPaused && strings.TrimSpace(t.Question) != "" {
			return t, true
		}
	}
	return agent.Task{}, false
}

// findActiveTask returns the most recently created non-terminal, steerable
// task for a session, if any.
func findActiveTask(taskStore *agent.Store, sessionID string) (agent.Task, bool) {
	if taskStore == nil || sessionID == "" {
		return agent.Task{}, false
	}
	for _, t := range taskStore.ListBySession(sessionID, 10) {
		if steerableTaskStatus(t.Status) {
			return t, true
		}
	}
	return agent.Task{}, false
}

// applyStartTask converts a start_task chat response into a created task.
// Falls back to ask_clarification when the goal is missing or creation fails.
func applyStartTask(ctx context.Context, resp conductor.ChatResponse, sessionID string, create taskCreatorFunc) conductor.ChatResponse {
	if resp.Intent != "start_task" || create == nil {
		return resp
	}
	goal := strings.TrimSpace(resp.TaskGoal)
	if goal == "" {
		goal = strings.TrimSpace(resp.Message)
	}
	if goal == "" {
		resp.Intent = "ask_clarification"
		resp.Message = "I need a clear goal to start a task. What should be accomplished?"
		return resp
	}
	taskID, err := create(ctx, sessionID, goal)
	if err != nil {
		resp.Intent = "decline"
		logging.Failure("plan task from chat", err)
		resp.Message = "Task planning failed: " + apperr.Public(err)
		return resp
	}
	resp.TaskID = taskID
	// A start_task response may still contain the model's draft single-command
	// proposals. The task runner owns execution from this point; surfacing the
	// drafts would let auto mode execute them a second time outside the task.
	resp.Proposals = nil
	resp.Warnings = nil
	return resp
}

type chatRequest struct {
	Message   string `json:"message"`
	SessionID string `json:"session_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
	// FromFeedback marks an auto-generated turn (the UI feeding a
	// command's output back to the conductor). It still flows into the
	// model's in-memory context, but is NOT persisted to chat_messages —
	// otherwise a reloaded conversation would replay verbose synthetic
	// tool-output turns as if the operator had typed them.
	FromFeedback bool `json:"from_feedback,omitempty"`
}

func decodeChatRequest(w http.ResponseWriter, r *http.Request) (chatRequest, bool) {
	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, apperr.BodyInvalid, err)
		return req, false
	}
	if len(req.Message) > 10000 {
		reject(w, apperr.FieldTooLong, "message is too long (max 10000 characters)")
		return req, false
	}
	if !checkOptionalSessionID(w, req.SessionID) {
		return req, false
	}
	if req.TurnID == "" {
		req.TurnID = uuid.NewString()
	} else if _, err := uuid.Parse(req.TurnID); err != nil {
		writeError(w, apperr.TurnIDInvalid, err)
		return req, false
	}
	return req, true
}

func writeChatReply(w http.ResponseWriter, sessionID, turnID string, resp conductor.ChatResponse) {
	writeJSON(w, http.StatusOK, map[string]any{
		"reply":      resp.Message,
		"session_id": sessionID,
		"turn_id":    turnID,
		"data":       resp,
	})
}

// maybePersistChatTurn persists this turn so the conversation survives a
// reload, restart, or session switch. Skips auto-feedback turns (kept out of
// the durable thread on purpose) and the legacy "default" ad-hoc bucket.
// Best-effort — a persistence failure never blocks the reply the operator
// already has.
func maybePersistChatTurn(sm *session.Manager, sessionID, message string, resp conductor.ChatResponse, fromFeedback bool) {
	if sm != nil && sessionID != "" && sessionID != "default" && !fromFeedback {
		persistChatTurn(sm, sessionID, message, resp)
	}
}

func tryHandleActiveTaskChat(
	w http.ResponseWriter,
	req chatRequest,
	sessionID string,
	sm *session.Manager,
	taskRunner agent.TaskRunner,
	taskStore *agent.Store,
) bool {
	if req.FromFeedback || taskStore == nil {
		return false
	}
	// A task paused with an open question is WAITING FOR THIS REPLY. The
	// operator's message is the answer: resume the task with it, instead of
	// letting the conductor answer in chat (which left the task waiting
	// while a different voice replied). Covers budget pauses and ask_operator.
	if taskRunner != nil {
		if paused, ok := findPausedTaskAwaitingAnswer(taskStore, sessionID); ok {
			if err := taskRunner.Start(paused.ID, req.Message); err != nil {
				slog.Warn("failed to resume paused task with operator answer", "task_id", paused.ID, "error", err)
			} else {
				reply := "Your answer was passed to the agent, and the task is resuming."
				if conductor.LikelyTurkish(req.Message) {
					reply = "Yanıtınız agent'a iletildi, görev devam ediyor."
				}
				appendAuditSafe(sm, sessionID, "assistant.task_answered", "assistant", map[string]any{
					"task_id": paused.ID,
					"message": req.Message,
				})
				resp := conductor.ChatResponse{Intent: "task_resumed", Message: reply, TaskID: paused.ID}
				maybePersistChatTurn(sm, sessionID, req.Message, resp, false)
				writeChatReply(w, sessionID, req.TurnID, resp)
				return true
			}
		}
	}
	// A chat message for a session with an already-running task is STEERING,
	// not a new request — route it straight into that task's PendingGuidance
	// (see Task's doc comment) and skip conductor classification entirely.
	// Deterministic (a status check, not a model judgment call) specifically
	// because an LLM intent classifier kept misreading it as a fresh
	// start_task and launching a SECOND, independent task against the same
	// target — confirmed live. Skipped for FromFeedback turns (synthetic
	// command-output replay, not operator-authored) and plain informational
	// chit-chat has nowhere else to go anyway once a task owns the session.
	if activeTask, ok := findActiveTask(taskStore, sessionID); ok {
		if err := taskStore.AppendGuidance(activeTask.ID, req.Message); err != nil {
			slog.Warn("failed to queue operator guidance", "task_id", activeTask.ID, "error", err)
		}
		reply := "Guidance sent — the agent will see it on its next step."
		if conductor.LikelyTurkish(req.Message) {
			reply = "Yönlendirme gönderildi — agent bir sonraki adımda görecek."
		}
		appendAuditSafe(sm, sessionID, "assistant.guidance", "assistant", map[string]any{
			"task_id": activeTask.ID,
			"message": req.Message,
		})
		resp := conductor.ChatResponse{Intent: "guidance_queued", Message: reply, TaskID: activeTask.ID}
		maybePersistChatTurn(sm, sessionID, req.Message, resp, false)
		writeChatReply(w, sessionID, req.TurnID, resp)
		return true
	}
	return false
}

func runConductorTurn(ctx context.Context, assistant *conductor.Engine, sessionID string, req chatRequest) (conductor.ChatResponse, error) {
	if sessionID == "" {
		return assistant.Chat(ctx, req.Message), nil
	}
	if req.FromFeedback {
		return assistant.ChatWithHistoryFeedbackTurn(ctx, sessionID, req.TurnID, req.Message)
	}
	return assistant.ChatWithHistoryTurn(ctx, sessionID, req.TurnID, req.Message)
}

// launchTaskFromChat handles start_task responses: when the model decides the
// request needs a multi-step task, create one (and plan it) via the agent
// runner and start the loop immediately. Single-command requests fall through
// to the proposal/approval flow untouched.
func launchTaskFromChat(ctx context.Context, resp conductor.ChatResponse, sessionID, message string, taskRunner agent.TaskRunner) conductor.ChatResponse {
	if taskRunner == nil {
		return resp
	}
	creator := func(ctx context.Context, sid, goal string) (string, error) {
		task, err := taskRunner.CreateAndPlan(ctx, sid, goal)
		if err != nil {
			return "", err
		}
		return task.ID, nil
	}
	resp = applyStartTask(ctx, resp, sessionID, creator)
	if resp.TaskID == "" {
		return resp
	}
	// Start the task loop and return immediately. The UI tracks live
	// progress via the /ws/events WebSocket (task.status events).
	if err := taskRunner.Start(resp.TaskID, ""); err != nil {
		slog.Warn("agent task start failed from chat", "task_id", resp.TaskID, "error", err)
		resp.Intent = "decline"
		if conductor.LikelyTurkish(message) {
			resp.Message = "Görev başlatılamadı: " + apperr.Public(err)
		} else {
			resp.Message = "Failed to start task: " + apperr.Public(err)
		}
		return resp
	}
	resp.Intent = "explain"
	if conductor.LikelyTurkish(message) {
		resp.Message = "Görev başlatıldı. Plan ve adımlar aşağıda canlı olarak görüntüleniyor."
	} else {
		resp.Message = "Task started. Plan and progress are streaming live below."
	}
	return resp
}

func HandleChat(assistant *conductor.Engine, approvals *conductor.ApprovalStore, executions *execution.Store, sm *session.Manager, taskRunner agent.TaskRunner, taskStore *agent.Store, chatTimeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeChatRequest(w, r)
		if !ok {
			return
		}
		sessionID := normalizeSessionID(req.SessionID)
		if assistant == nil {
			resp := conductor.ChatResponse{
				Intent:     "ask_clarification",
				Message:    "Assistant is not ready yet. Persona could not be loaded.",
				Confidence: 0.2,
			}
			appendAuditSafe(sm, sessionID, "assistant.unavailable", "assistant", map[string]any{"message": req.Message})
			writeChatReply(w, sessionID, req.TurnID, resp)
			return
		}
		// The UI uses "default" as a sentinel for ad-hoc chat state.
		// Only validate persisted sessions explicitly chosen by ID.
		if req.SessionID != "" && sessionID != "default" && sm != nil {
			if _, err := sm.Get(sessionID); err != nil {
				writeError(w, apperr.SessionNotFound, nil)
				return
			}
		}
		if tryHandleActiveTaskChat(w, req, sessionID, sm, taskRunner, taskStore) {
			return
		}
		// Restore prior conversation into the conductor's in-memory history
		// before this turn, so a process restart doesn't make the model answer
		// cold. Idempotent: SeedHistory only fills when the in-memory history is
		// empty (i.e. the first turn after a restart for this session).
		if sm != nil && sessionID != "" {
			if persisted, err := sm.ListMessages(sessionID, maxSeedMessages); err == nil && len(persisted) > 0 {
				assistant.SeedHistory(sessionID, toLLMHistory(persisted))
			}
		}
		if !req.FromFeedback {
			appendLatestTerminalTaskOutcome(assistant, taskStore, sessionID)
		}

		// chatTimeout is caller-supplied (main.go), not hardcoded here, because
		// it must differ by a full order of magnitude between a cloud and a
		// local model: a real OpenRouter call returns in seconds regardless of
		// prompt size, while this handler's one request can chain THREE
		// sequential local LLM calls worst case (conductor's own intent
		// classification, CreateAndPlan's planning call, and its one
		// parse-retry) — live-reproduced failing at the old flat 90s on a
		// real local 20B model under genuine (non-pathological) load. The
		// server's WriteTimeout is sized in lockstep with this value (see
		// main.go) to keep the same ~30s serialization margin either way.
		chatCtx, chatCancel := context.WithTimeout(r.Context(), chatTimeout)
		defer chatCancel()

		resp, turnErr := runConductorTurn(chatCtx, assistant, sessionID, req)
		if turnErr != nil {
			if errors.Is(turnErr, conductor.ErrTurnInProgress) {
				writeError(w, apperr.TurnInProgress, turnErr)
				return
			}
			writeError(w, apperr.ChatTurnFailed, turnErr)
			return
		}

		resp = launchTaskFromChat(chatCtx, resp, sessionID, req.Message, taskRunner)
		mode := agent.ModeAskPermission
		if taskRunner != nil {
			mode = taskRunner.ApprovalMode()
		}
		pendingProposals, autoExecutedCount, approvalWarning := processChatProposals(
			r.Context(), sessionID, resp.Proposals, mode, approvals, executions, sm,
		)
		resp.Proposals = pendingProposals
		approvalRequiredCount := len(pendingProposals)
		if approvalWarning != "" {
			resp.Warnings = append(resp.Warnings, approvalWarning)
		}
		appendAuditSafe(sm, sessionID, "assistant.chat", "assistant", map[string]any{
			"intent":                  resp.Intent,
			"message":                 req.Message,
			"proposal_count":          len(resp.Proposals),
			"approval_required_count": approvalRequiredCount,
			"auto_executed_count":     autoExecutedCount,
			"confidence":              resp.Confidence,
		})
		maybePersistChatTurn(sm, sessionID, req.Message, resp, req.FromFeedback)

		writeJSON(w, http.StatusOK, map[string]any{
			"reply":                   resp.Message,
			"session_id":              sessionID,
			"turn_id":                 req.TurnID,
			"approval_required_count": approvalRequiredCount,
			"data":                    resp,
		})
	}
}

// enqueueProposal queues one approved proposal (shell or cataloged MCP tool)
// under assistant_loop mode.
func enqueueProposal(ctx context.Context, executions *execution.Store, sessionID string, proposal conductor.Proposal) (execution.Record, error) {
	ctx = execution.ContextWithRationale(ctx, proposal.Rationale)
	// The conductor suggests plain commands, and a tool it names in one
	// is not a program that a shell could find.
	if tool, args, ok := sandboxmcp.CallFromShell(proposal.Command); ok {
		return executions.EnqueueMCP(ctx, sessionID, proposal.ID, tool, args, proposal.Command, "assistant_loop")
	}
	return executions.Enqueue(ctx, sessionID, proposal.ID, proposal.Command, "assistant_loop")
}

// processChatProposals enforces the server-side approval policy for single-command
// proposals using the same agent.NeedsApproval rule as the agent pipeline.
// Proposals allowed under auto mode are audited as actor "auto" and queued once
// without entering the operator approval store; gated proposals are stored and
// returned for an explicit operator click.
func processChatProposals(
	ctx context.Context,
	sessionID string,
	proposals []conductor.Proposal,
	mode agent.ApprovalMode,
	approvals *conductor.ApprovalStore,
	executions *execution.Store,
	sm *session.Manager,
) (pending []conductor.Proposal, autoCount int, warning string) {
	for i := range proposals {
		p := proposals[i]
		p.ID = uuid.NewString()
		if !agent.NeedsApproval(p, mode, false) && executions != nil {
			appendAuditSafe(sm, sessionID, "assistant.proposal.auto_approved", "auto", map[string]any{
				"proposal_id": p.ID,
				"command":     p.Command,
				"risk_level":  p.RiskLevel,
				"mode":        "assistant_loop",
			})
			if _, err := enqueueProposal(ctx, executions, sessionID, p); err == nil {
				autoCount++
				continue
			} else {
				slog.Warn("chat: auto-enqueue failed; holding proposal for operator approval",
					"session", sessionID, "proposal", p.ID, "error", err)
				appendAuditSafe(sm, sessionID, "assistant.proposal.enqueue_failed", "system", map[string]any{
					"proposal_id": p.ID,
					"error":       err.Error(),
				})
			}
		}
		p.RequiresApproval = true
		if approvals != nil {
			approvals.Put(sessionID, p)
		}
		pending = append(pending, p)
	}
	if len(pending) > 0 && approvals == nil {
		warning = "approval store unavailable; cannot approve pending proposals"
	}
	return pending, autoCount, warning
}

func appendLatestTerminalTaskOutcome(assistant *conductor.Engine, store *agent.Store, sessionID string) {
	if assistant == nil || store == nil || sessionID == "" {
		return
	}
	task, ok := latestCompletedTask(store, sessionID)
	if !ok {
		return
	}
	assistant.AppendTaskOutcome(sessionID, task.ID, task.Summary, task.Findings)
}

func latestCompletedTask(store *agent.Store, sessionID string) (agent.Task, bool) {
	if store == nil || sessionID == "" {
		return agent.Task{}, false
	}
	for _, task := range store.ListBySession(sessionID, 10) {
		if task.Status == agent.StatusCompleted {
			return task, true
		}
	}
	return agent.Task{}, false
}

// maxSeedMessages bounds how many persisted turns are pulled back into the
// conductor's in-memory history on restart. The conductor itself caps to
// maxHistoryPerSession; this is a DB-read ceiling a little above that.
const maxSeedMessages = 40

// toLLMHistory converts persisted chat turns into the conductor's message
// shape, keeping only the user/assistant turns that form LLM context (system
// rows are UI notices, not model turns).
func toLLMHistory(msgs []session.ChatMessage) []llm.Message {
	out := make([]llm.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		out = append(out, llm.Message{Role: m.Role, Content: m.Content})
	}
	return out
}

// persistChatTurn durably records the operator's message and the assistant's
// reply. The assistant turn carries a small JSON payload (intent + proposals +
// task id) so the UI can rebuild a richer message on reload, not just plain
// text. All best-effort; failures are logged, never surfaced.
func persistChatTurn(sm *session.Manager, sessionID, userMessage string, resp conductor.ChatResponse) {
	if strings.TrimSpace(userMessage) != "" {
		if err := sm.AppendMessage(sessionID, "user", userMessage, ""); err != nil {
			slog.Warn("persist user chat message failed", "session", sessionID, "error", err)
		}
	}
	payload := ""
	if buf, err := json.Marshal(map[string]any{
		"intent":    resp.Intent,
		"proposals": resp.Proposals,
		"task_id":   resp.TaskID,
	}); err == nil {
		payload = string(buf)
	}
	if err := sm.AppendMessage(sessionID, "assistant", resp.Message, payload); err != nil {
		slog.Warn("persist assistant chat message failed", "session", sessionID, "error", err)
	}
}

// HandleChatApprove runs a command the operator approved in the chat.
func HandleChatApprove(approvals *conductor.ApprovalStore, executions *execution.Store, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if approvals == nil {
			writeError(w, apperr.ProposalsUnavailable, nil)
			return
		}

		var req struct {
			SessionID  string `json:"session_id,omitempty"`
			ProposalID string `json:"proposal_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		if !checkOptionalSessionID(w, req.SessionID) {
			return
		}
		if req.ProposalID == "" {
			reject(w, apperr.FieldRequired, "proposal_id is required")
			return
		}
		if !isValidSessionID(req.ProposalID) {
			writeError(w, apperr.ProposalIDInvalid, nil)
			return
		}

		sessionID := normalizeSessionID(req.SessionID)
		item, err := approvals.Approve(sessionID, req.ProposalID)
		if err != nil {
			appendAuditSafe(sm, sessionID, "assistant.proposal.approve_failed", "user", map[string]any{
				"proposal_id": req.ProposalID,
				"error":       err.Error(),
			})
			writeError(w, apperr.ProposalNotFound, err)
			return
		}
		// Audit the approval before attempting execution so we always have a
		// record of intent even if Enqueue fails.
		appendAuditSafe(sm, sessionID, "assistant.proposal.approved", "user", map[string]any{
			"proposal_id": req.ProposalID,
			"command":     item.Proposal.Command,
			"risk_level":  item.Proposal.RiskLevel,
			"mode":        "assistant_loop",
		})

		var executionPayload any = nil
		assistantMessage := "Proposal approved. Run in terminal."
		if executions != nil {
			rec, err := enqueueProposal(r.Context(), executions, sessionID, item.Proposal)
			if err != nil {
				slog.Warn("approve: enqueue failed; falling back to manual terminal",
					"session", sessionID, "proposal", item.Proposal.ID, "error", err)
				appendAuditSafe(sm, sessionID, "assistant.proposal.enqueue_failed", "system", map[string]any{
					"proposal_id": req.ProposalID,
					"error":       err.Error(),
				})
			} else {
				executionPayload = map[string]any{
					"id":     rec.ID,
					"status": rec.Status,
				}
				assistantMessage = "Approved. Running in sandbox; result will appear in chat shortly."
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"reply": localApprovalMessage(item.Proposal),
			"data": map[string]any{
				"intent":  "suggest_command",
				"message": assistantMessage,
				"proposal": map[string]any{
					"id":                item.Proposal.ID,
					"command":           item.Proposal.Command,
					"risk_level":        item.Proposal.RiskLevel,
					"requires_approval": false,
				},
				"execution": executionPayload,
			},
		})
	}
}
