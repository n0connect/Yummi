package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/executor"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/orchestrator/internal/session"
)

// DecisionKind identifies what operator decision is waiting.
type DecisionKind string

const (
	DecisionCommand       DecisionKind = "command"
	DecisionOutputRelease DecisionKind = "output_release"
	DecisionEgress        DecisionKind = "egress"
	DecisionQuestion      DecisionKind = "question"
	DecisionStepBudget    DecisionKind = "step_budget"
)

// DecisionChoice describes one action the operator may take on a Decision.
type DecisionChoice struct {
	ID    string `json:"id"`
	Style string `json:"style,omitempty"`
}

// Decision is the unified operator-facing representation of every pending
// approval or pause across chat proposals, agent tasks, and command executions.
type Decision struct {
	ID               string           `json:"id"`
	Kind             DecisionKind     `json:"kind"`
	SessionID        string           `json:"session_id"`
	TaskID           string           `json:"task_id,omitempty"`
	SubTask          bool             `json:"sub_task,omitempty"`
	Subject          string           `json:"subject"`
	Reason           string           `json:"reason,omitempty"`
	Risk             string           `json:"risk,omitempty"`
	ForcedReason     string           `json:"forced_reason,omitempty"`
	Target           string           `json:"target,omitempty"`
	OutputPreview    string           `json:"output_preview,omitempty"`
	ThreatRule       string           `json:"threat_rule,omitempty"`
	ThreatRules      []string         `json:"threat_rules,omitempty"`
	PreviewTruncated bool             `json:"preview_truncated,omitempty"`
	MCPTool          string           `json:"mcp_tool,omitempty"`
	MCPArgs          string           `json:"mcp_args,omitempty"`
	CreatedAt        int64            `json:"created_at"`
	ExpiresAt        int64            `json:"expires_at,omitempty"`
	Choices          []DecisionChoice `json:"choices"`
}

// ResolveDecisionRequest is the input to POST /api/v1/decisions/{id}.
type ResolveDecisionRequest struct {
	DecisionID string `json:"-"`
	SessionID  string `json:"session_id,omitempty"`
	Choice     string `json:"choice"`
	Reason     string `json:"reason,omitempty"`
	// actor is who answers, for the audit trail. No client can set it.
	actor string
}

// ResolveDecisionResult is returned on a resolved decision.
type ResolveDecisionResult struct {
	ID        string       `json:"id"`
	Kind      DecisionKind `json:"kind"`
	SessionID string       `json:"session_id"`
	Choice    string       `json:"choice"`
	Resolved  bool         `json:"resolved"`
	Execution any          `json:"execution,omitempty"`
	Proposal  any          `json:"proposal,omitempty"`
	Reply     string       `json:"reply,omitempty"`
}

var decisionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,140}$`)

const (
	maxExecThreatPreviewRunes = 1200
	// maxDecisionReasonLen is the single ceiling for operator rejection reasons
	// and free-text pause answers sent to POST /api/v1/decisions/{id}.
	maxDecisionReasonLen = 10000
	// maxAutoEgressHolds bounds how often auto mode opens a target for one execution.
	// A command with many targets is held once for each; a name whose addresses keep
	// changing would be held without end.
	maxAutoEgressHolds = 32

	actorOperator = "user"
	actorAuto     = "auto"
)

// DecisionService is a thin coordination layer over the existing approval,
// task, and execution stores. It owns no duplicate storage: every list reads
// live store state, and every resolution delegates to the authoritative store
// under a per-decision single-shot lock so concurrent answers cannot race.
type DecisionService struct {
	approvals  *conductor.ApprovalStore
	executions *execution.Store
	tasks      *agent.Store
	runner     agent.TaskRunner
	gateway    *gateway.Client
	sessions   *session.Manager
	assistant  *conductor.Engine
	events     *EventHub

	mu       sync.Mutex
	inFlight map[string]struct{}
}

// NewDecisionService wires the thin decision facade over existing stores.
func NewDecisionService(
	approvals *conductor.ApprovalStore,
	executions *execution.Store,
	tasks *agent.Store,
	runner agent.TaskRunner,
	gw *gateway.Client,
	sessions *session.Manager,
	assistant *conductor.Engine,
	events *EventHub,
) *DecisionService {
	s := &DecisionService{
		approvals:  approvals,
		executions: executions,
		tasks:      tasks,
		runner:     runner,
		gateway:    gw,
		sessions:   sessions,
		assistant:  assistant,
		events:     events,
		inFlight:   make(map[string]struct{}),
	}
	executions.SetHoldHandler(s.answerUnattended)
	return s
}

// answerUnattended approves a held execution in place of the operator when the approval
// mode asks nobody. It takes the operator's own way, so that the target is opened, the
// execution goes on and the audit trail is written exactly as after a click. It does not
// claim the decision: the execution can be held again before the last claim is released.
func (s *DecisionService) answerUnattended(held execution.Record) {
	if s.runner == nil || !s.runner.ApprovalMode().Unattended() {
		return
	}
	resolve := s.ResolveExecutionThreat
	if held.Status == execution.StatusAwaitingEgressApproval {
		resolve = s.ResolveEgress
	}
	_, err := resolve(ResolveDecisionRequest{
		SessionID: normalizeSessionID(held.SessionID), Reason: "auto mode", actor: actorAuto,
	}, held.ID, true)
	logging.Failure("held execution not released in auto mode", err, "execution_id", held.ID)
}

func (s *DecisionService) tryClaim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inFlight == nil {
		s.inFlight = make(map[string]struct{})
	}
	if _, busy := s.inFlight[id]; busy {
		return false
	}
	s.inFlight[id] = struct{}{}
	return true
}

func (s *DecisionService) release(id string) {
	s.mu.Lock()
	delete(s.inFlight, id)
	s.mu.Unlock()
}

func (s *DecisionService) notifyChanged(sessionID, decisionID, action string) {
	if s == nil || s.events == nil {
		return
	}
	s.events.PublishDecisionChanged(sessionID, decisionID, action)
}

// List projects every currently pending decision for sessionID across all
// underlying stores, ordered oldest-first for deterministic one-card display.
func (s *DecisionService) List(sessionID string) []Decision {
	sid := normalizeSessionID(sessionID)
	out := make([]Decision, 0)
	if s == nil {
		return out
	}
	out = append(out, s.listProposalDecisions(sid)...)
	out = append(out, s.listTaskDecisions(sid)...)
	out = append(out, s.listExecutionDecisions(sid)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *DecisionService) listProposalDecisions(sessionID string) []Decision {
	if s.approvals == nil {
		return nil
	}
	items := s.approvals.List(sessionID)
	out := make([]Decision, 0, len(items))
	for _, item := range items {
		out = append(out, Decision{
			ID:           "prop_" + item.Proposal.ID,
			Kind:         DecisionCommand,
			SessionID:    item.SessionID,
			Subject:      item.Proposal.Command,
			Reason:       item.Proposal.Rationale,
			Risk:         item.Proposal.RiskLevel,
			ForcedReason: item.Proposal.ForceApprovalReason,
			CreatedAt:    item.CreatedAt.Unix(),
			ExpiresAt:    item.ExpiresAt.Unix(),
			Choices: []DecisionChoice{
				{ID: "approve", Style: "primary"},
				{ID: "deny", Style: "danger"},
			},
		})
	}
	return out
}

func (s *DecisionService) listTaskDecisions(sessionID string) []Decision {
	if s.tasks == nil {
		return nil
	}
	var out []Decision
	for _, tk := range s.tasks.ListBySession(sessionID, 100) {
		if d, ok := projectTaskDecision(tk); ok {
			out = append(out, d)
		}
	}
	return out
}

func projectTaskDecision(tk agent.Task) (Decision, bool) {
	sub := tk.ParentTaskID != ""
	if tk.Status == agent.StatusAwaitingApproval && tk.PendingProposalID != "" {
		if tk.PendingApprovalKind == agent.ApprovalThreat {
			return Decision{
				ID:               "taskout_" + tk.ID + "_" + tk.PendingProposalID,
				Kind:             DecisionOutputRelease,
				SessionID:        tk.SessionID,
				TaskID:           tk.ID,
				SubTask:          sub,
				Subject:          strings.TrimPrefix(tk.PendingCommand, "[THREAT_HOLD] "),
				Risk:             tk.PendingRisk,
				OutputPreview:    tk.PendingOutputPreview,
				ThreatRule:       tk.PendingThreatRule,
				ThreatRules:      tk.PendingThreatRules,
				PreviewTruncated: tk.PendingPreviewTruncated,
				CreatedAt:        tk.UpdatedAt,
				Choices: []DecisionChoice{
					{ID: "approve", Style: "primary"},
					{ID: "deny", Style: "danger"},
				},
			}, true
		}
		choices := []DecisionChoice{
			{ID: "approve", Style: "primary"},
			{ID: "deny", Style: "danger"},
		}
		if !sub {
			choices = append(choices, DecisionChoice{ID: "approve_auto", Style: "secondary"})
		}
		return Decision{
			ID:        "taskcmd_" + tk.ID + "_" + tk.PendingProposalID,
			Kind:      DecisionCommand,
			SessionID: tk.SessionID,
			TaskID:    tk.ID,
			SubTask:   sub,
			Subject:   tk.PendingCommand,
			Risk:      tk.PendingRisk,
			MCPTool:   tk.PendingMCPTool,
			MCPArgs:   tk.PendingMCPArgs,
			CreatedAt: tk.UpdatedAt,
			Choices:   choices,
		}, true
	}
	if tk.Status == agent.StatusPaused {
		pauseID := tk.PauseID
		if tk.PauseKind == agent.PauseStepBudget {
			return Decision{
				ID:        "budget_" + tk.ID + "_" + pauseID,
				Kind:      DecisionStepBudget,
				SessionID: tk.SessionID,
				TaskID:    tk.ID,
				SubTask:   sub,
				Subject:   tk.Question,
				CreatedAt: tk.UpdatedAt,
				Choices: []DecisionChoice{
					{ID: "grant_10", Style: "secondary"},
					{ID: "grant_20", Style: "secondary"},
					{ID: "grant_30", Style: "secondary"},
					{ID: "reply", Style: "primary"},
					{ID: "stop", Style: "ghost"},
				},
			}, true
		}
		if tk.Question != "" || tk.LastError != "" {
			return Decision{
				ID:        "pause_" + tk.ID + "_" + pauseID,
				Kind:      DecisionQuestion,
				SessionID: tk.SessionID,
				TaskID:    tk.ID,
				SubTask:   sub,
				Subject:   tk.Question,
				Reason:    tk.LastError,
				CreatedAt: tk.UpdatedAt,
				Choices: []DecisionChoice{
					{ID: "reply", Style: "primary"},
					{ID: "stop", Style: "ghost"},
				},
			}, true
		}
	}
	return Decision{}, false
}

func (s *DecisionService) listExecutionDecisions(sessionID string) []Decision {
	if s.executions == nil {
		return nil
	}
	var out []Decision
	for _, rec := range s.executions.ListBySession(sessionID, 100) {
		switch rec.Status {
		case execution.StatusAwaitingEgressApproval:
			out = append(out, Decision{
				ID:        "egress_" + rec.ID,
				Kind:      DecisionEgress,
				SessionID: rec.SessionID,
				Subject:   rec.Command,
				Target:    rec.EgressTarget,
				Risk:      "high",
				CreatedAt: rec.UpdatedAt,
				Choices: []DecisionChoice{
					{ID: "approve", Style: "primary"},
					{ID: "deny", Style: "danger"},
				},
			})
		case execution.StatusAwaitingThreatApproval:
			excerpt, rules, truncated := threatscan.PreviewAroundMatch(rec.Output, threatscan.ScopeContext, maxExecThreatPreviewRunes)
			firstRule := ""
			if len(rules) > 0 {
				firstRule = rules[0]
			}
			out = append(out, Decision{
				ID:               "execout_" + rec.ID,
				Kind:             DecisionOutputRelease,
				SessionID:        rec.SessionID,
				Subject:          rec.Command,
				Reason:           rec.SecurityBanner,
				Risk:             "high",
				OutputPreview:    modeltext.Visible(excerpt),
				ThreatRule:       firstRule,
				ThreatRules:      rules,
				PreviewTruncated: truncated,
				CreatedAt:        rec.UpdatedAt,
				Choices: []DecisionChoice{
					{ID: "approve", Style: "primary"},
					{ID: "deny", Style: "danger"},
				},
			})
		}
	}
	return out
}

// Resolve dispatches one unified operator decision atomically.
func (s *DecisionService) Resolve(ctx context.Context, req ResolveDecisionRequest) (ResolveDecisionResult, error) {
	if !decisionIDPattern.MatchString(req.DecisionID) {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionIDInvalid, "invalid decision id")
	}
	req.SessionID = strings.TrimSpace(req.SessionID)
	if req.SessionID == "" {
		return ResolveDecisionResult{}, apperr.New(apperr.FieldRequired, "session_id is required")
	}
	if !s.tryClaim(req.DecisionID) {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionAlreadyResolved, "decision %s is already being resolved", req.DecisionID)
	}
	defer s.release(req.DecisionID)
	req.actor = actorOperator

	kind, primary, secondary, ok := parseDecisionID(req.DecisionID)
	if !ok {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionIDInvalid, "unknown decision id format")
	}

	switch kind {
	case "prop":
		return s.resolveProposalDecision(ctx, req, primary)
	case "taskcmd":
		return s.resolveTaskDecision(req, DecisionCommand, primary, secondary)
	case "taskout":
		return s.resolveTaskDecision(req, DecisionOutputRelease, primary, secondary)
	case "egress":
		return s.resolveExecutionDecision(req, DecisionEgress, primary, s.ResolveEgress)
	case "execout":
		return s.resolveExecutionDecision(req, DecisionOutputRelease, primary, s.ResolveExecutionThreat)
	case "pause":
		return s.resolvePausedTaskDecision(req, DecisionQuestion, primary, secondary)
	case "budget":
		return s.resolvePausedTaskDecision(req, DecisionStepBudget, primary, secondary)
	default:
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionIDInvalid, "unknown decision prefix")
	}
}

func parseDecisionID(id string) (prefix, primary, secondary string, ok bool) {
	parts := strings.SplitN(id, "_", 3)
	if len(parts) < 2 || parts[1] == "" {
		return "", "", "", false
	}
	switch parts[0] {
	case "taskcmd", "taskout", "pause", "budget":
		if len(parts) != 3 || parts[2] == "" {
			return "", "", "", false
		}
		return parts[0], parts[1], parts[2], true
	case "prop", "egress", "execout":
		if len(parts) != 2 {
			return "", "", "", false
		}
		return parts[0], parts[1], "", true
	default:
		return "", "", "", false
	}
}

func checkSessionOwnership(requested, owner string) error {
	if strings.TrimSpace(requested) == "" {
		return apperr.New(apperr.FieldRequired, "session_id is required")
	}
	if normalizeSessionID(requested) != normalizeSessionID(owner) {
		return apperr.New(apperr.DecisionSessionMismatch, "decision belongs to another session")
	}
	return nil
}

func (s *DecisionService) resolveProposalDecision(ctx context.Context, req ResolveDecisionRequest, proposalID string) (ResolveDecisionResult, error) {
	if req.Choice != "approve" && req.Choice != "deny" {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionChoiceInvalid, "invalid choice %q for command decision", req.Choice)
	}
	sessionID := normalizeSessionID(req.SessionID)
	if s.approvals != nil {
		if owner, exists := s.approvals.OwnerSession(proposalID); exists && owner != sessionID {
			return ResolveDecisionResult{}, apperr.New(apperr.DecisionSessionMismatch, "proposal %s belongs to another session", proposalID)
		}
	}
	if req.Choice == "deny" {
		item, err := s.RejectProposal(sessionID, proposalID, req.Reason)
		if err != nil {
			return ResolveDecisionResult{}, err
		}
		return ResolveDecisionResult{
			ID: req.DecisionID, Kind: DecisionCommand, SessionID: item.SessionID,
			Choice: "deny", Resolved: true,
		}, nil
	}
	item, execPayload, assistantMsg, err := s.ApproveProposal(ctx, sessionID, proposalID)
	if err != nil {
		return ResolveDecisionResult{}, err
	}
	return ResolveDecisionResult{
		ID:        req.DecisionID,
		Kind:      DecisionCommand,
		SessionID: item.SessionID,
		Choice:    "approve",
		Resolved:  true,
		Reply:     localApprovalMessage(item.Proposal),
		Execution: execPayload,
		Proposal: map[string]any{
			"id":                item.Proposal.ID,
			"command":           item.Proposal.Command,
			"risk_level":        item.Proposal.RiskLevel,
			"requires_approval": false,
			"message":           assistantMsg,
		},
	}, nil
}

// ApproveProposal atomically approves one chat proposal, audits it, enqueues
// execution, and emits decision.changed. Backed by POST /api/v1/decisions/prop_<id>.
func (s *DecisionService) ApproveProposal(ctx context.Context, sessionID, proposalID string) (conductor.PendingProposal, any, string, error) {
	if s.approvals == nil {
		return conductor.PendingProposal{}, nil, "", apperr.New(apperr.ProposalsUnavailable, "approval store not configured")
	}
	sid := normalizeSessionID(sessionID)
	item, err := s.approvals.Approve(sid, proposalID)
	if err != nil {
		appendAuditSafe(s.sessions, sid, "assistant.proposal.approve_failed", "user", map[string]any{
			"proposal_id": proposalID,
			"error":       err.Error(),
		})
		return conductor.PendingProposal{}, nil, "", err
	}
	// Audit the approval before attempting execution so we always have a
	// record of intent even if Enqueue fails.
	appendAuditSafe(s.sessions, sid, "assistant.proposal.approved", "user", map[string]any{
		"proposal_id": proposalID,
		"command":     item.Proposal.Command,
		"risk_level":  item.Proposal.RiskLevel,
		"mode":        "assistant_loop",
	})
	s.notifyChanged(sid, "prop_"+proposalID, "approved")

	var executionPayload any
	assistantMessage := "Proposal approved. Run in terminal."
	if s.executions != nil {
		rec, enqErr := enqueueProposal(ctx, s.executions, sid, item.Proposal)
		if enqErr != nil {
			slog.Warn("approve: enqueue failed; falling back to manual terminal",
				"session", sid, "proposal", item.Proposal.ID, "error", enqErr)
			appendAuditSafe(s.sessions, sid, "assistant.proposal.enqueue_failed", "system", map[string]any{
				"proposal_id": proposalID,
				"error":       enqErr.Error(),
			})
		} else {
			executionPayload = map[string]any{
				"id":     rec.ID,
				"status": rec.Status,
			}
			assistantMessage = "Approved. Running in sandbox; result will appear in chat shortly."
		}
	}
	return item, executionPayload, assistantMessage, nil
}

// RejectProposal atomically removes one pending chat proposal, writes an audit
// row, emits decision.changed, and forwards the rejection (with optional reason)
// to the conductor's session history.
func (s *DecisionService) RejectProposal(sessionID, proposalID, reason string) (conductor.PendingProposal, error) {
	if s.approvals == nil {
		return conductor.PendingProposal{}, apperr.New(apperr.ProposalsUnavailable, "approval store not configured")
	}
	sid := normalizeSessionID(sessionID)
	item, err := s.approvals.Reject(sid, proposalID)
	if err != nil {
		return conductor.PendingProposal{}, err
	}
	trimmed := strings.TrimSpace(reason)
	appendAuditSafe(s.sessions, sid, "assistant.proposal.rejected", "user", map[string]any{
		"proposal_id": proposalID,
		"command":     item.Proposal.Command,
		"risk_level":  item.Proposal.RiskLevel,
		"reason":      trimmed,
	})
	if s.assistant != nil {
		s.assistant.RecordDecisionFeedback(sid, item.Proposal.Command, "rejected_command", trimmed)
	}
	s.notifyChanged(sid, "prop_"+proposalID, "rejected")
	return item, nil
}

func (s *DecisionService) resolveTaskDecision(req ResolveDecisionRequest, kind DecisionKind, taskID, proposalID string) (ResolveDecisionResult, error) {
	var approved, autoApproveRest bool
	switch req.Choice {
	case "approve":
		approved = true
	case "deny":
		approved = false
	case "approve_auto":
		if kind != DecisionCommand {
			return ResolveDecisionResult{}, apperr.New(apperr.DecisionChoiceInvalid, "approve_auto is not permitted for output_release decisions")
		}
		approved = true
		autoApproveRest = true
	default:
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionChoiceInvalid, "invalid choice %q for %s decision", req.Choice, kind)
	}

	sid, err := s.ResolveTaskApproval(req.SessionID, taskID, proposalID, approved, autoApproveRest, req.Reason)
	if err != nil {
		return ResolveDecisionResult{}, err
	}
	return ResolveDecisionResult{
		ID: req.DecisionID, Kind: kind, SessionID: sid, Choice: req.Choice, Resolved: true,
	}, nil
}

// ResolveTaskApproval resolves a task's pending command or output-release gate.
// Backed by POST /api/v1/decisions/task{cmd,out}_*.
func (s *DecisionService) ResolveTaskApproval(requestedSessionID, taskID, proposalID string, approved, autoApproveRest bool, reason string) (string, error) {
	if s.runner == nil {
		return "", apperr.New(apperr.AgentUnavailable, "agent runner not configured")
	}
	var ownerSession, pendingKind, pendingCmd string
	if s.tasks != nil {
		tk, ok := s.tasks.Get(taskID)
		if !ok {
			return "", apperr.New(apperr.TaskNotFound, "task %s not found", taskID)
		}
		if err := checkSessionOwnership(requestedSessionID, tk.SessionID); err != nil {
			return "", err
		}
		ownerSession = tk.SessionID
		pendingKind = tk.PendingApprovalKind
		pendingCmd = tk.PendingCommand
	}
	trimmed := strings.TrimSpace(reason)
	if err := s.runner.Approve(taskID, proposalID, approved, trimmed); err != nil {
		return "", err
	}
	if approved && autoApproveRest {
		if err := s.runner.SetTaskAutoApprove(taskID, true); err != nil {
			slog.Warn("decisions: SetTaskAutoApprove failed", "task", taskID, "error", err)
			return "", err
		}
	}
	eventName := "assistant.task.approved"
	action := "approved"
	if !approved {
		eventName = "assistant.task.rejected"
		action = "rejected"
	}
	appendAuditSafe(s.sessions, normalizeSessionID(ownerSession), eventName, "user", map[string]any{
		"task_id":     taskID,
		"proposal_id": proposalID,
		"kind":        pendingKind,
		"command":     pendingCmd,
		"approved":    approved,
		"reason":      trimmed,
	})
	s.notifyChanged(normalizeSessionID(ownerSession), taskID, action)
	return normalizeSessionID(ownerSession), nil
}

func (s *DecisionService) resolveExecutionDecision(
	req ResolveDecisionRequest,
	kind DecisionKind,
	execID string,
	resolve func(req ResolveDecisionRequest, execID string, approved bool) (execution.Record, error),
) (ResolveDecisionResult, error) {
	if req.Choice != "approve" && req.Choice != "deny" {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionChoiceInvalid, "invalid choice %q for %s decision", req.Choice, kind)
	}
	rec, err := resolve(req, execID, req.Choice == "approve")
	if err != nil {
		return ResolveDecisionResult{}, err
	}
	return ResolveDecisionResult{
		ID: req.DecisionID, Kind: kind, SessionID: rec.SessionID,
		Choice: req.Choice, Resolved: true, Execution: rec,
	}, nil
}

// ResolveEgress settles an execution held in StatusAwaitingEgressApproval.
// Backed by POST /api/v1/decisions/egress_<id>.
func (s *DecisionService) ResolveEgress(req ResolveDecisionRequest, execID string, approved bool) (execution.Record, error) {
	if s.executions == nil {
		return execution.Record{}, apperr.New(apperr.ExecutionUnavailable, "execution store not configured")
	}
	held, ok := s.executions.Get(execID)
	if !ok {
		return execution.Record{}, execution.ErrExecutionNotFound
	}
	if err := checkSessionOwnership(req.SessionID, held.SessionID); err != nil {
		return execution.Record{}, err
	}
	target := held.EgressTarget
	unlock := func() error {
		approvedIPs, err := held.ApprovedIPs()
		if err != nil {
			return err
		}
		if req.actor == actorAuto {
			if err := refuseUnattended(held, approvedIPs); err != nil {
				return err
			}
		}
		return executor.UnlockEgressTarget(s.gateway, target, held.Command, approvedIPs...)
	}
	rec, err := s.executions.ResolveEgress(execID, approved, unlock)
	if err != nil {
		appendAuditSafe(s.sessions, normalizeSessionID(held.SessionID), "assistant.execution.egress_resolve_failed", req.actor, map[string]any{
			"execution_id": execID,
			"target":       target,
			"approved":     approved,
			"error":        err.Error(),
		})
		return execution.Record{}, err
	}
	trimmed := strings.TrimSpace(req.Reason)
	appendAuditSafe(s.sessions, normalizeSessionID(rec.SessionID), "assistant.execution.egress_resolved", req.actor, map[string]any{
		"execution_id": rec.ID,
		"target":       target,
		"approved":     approved,
		"status":       rec.Status,
		"reason":       trimmed,
	})
	if !approved && s.assistant != nil {
		s.assistant.RecordDecisionFeedback(normalizeSessionID(rec.SessionID), rec.Command, "denied_egress:"+target, trimmed)
	}
	action := "approved"
	if !approved {
		action = "rejected"
	}
	s.notifyChanged(normalizeSessionID(rec.SessionID), "egress_"+rec.ID, action)
	return rec, nil
}

// refuseUnattended says why auto mode does not open the target of a held execution, or
// nil. Nobody reads the target there, so a command must not choose how much it opens,
// and one that gains nothing from an open target must not be held for ever.
func refuseUnattended(held execution.Record, approvedIPs []string) error {
	if executor.IsEgressRange(held.EgressTarget, approvedIPs...) {
		return apperr.New(apperr.EgressRangeRefused, "auto mode does not open the range %q", held.EgressTarget)
	}
	if held.EgressRepeated || held.EgressHolds > maxAutoEgressHolds {
		return apperr.New(apperr.EgressUnlockFailed, "target %q stays closed after it was opened %d times", held.EgressTarget, held.EgressHolds-1)
	}
	return nil
}

// ResolveExecutionThreat settles an execution held in StatusAwaitingThreatApproval.
// Backed by POST /api/v1/decisions/execout_<id>.
func (s *DecisionService) ResolveExecutionThreat(req ResolveDecisionRequest, execID string, approved bool) (execution.Record, error) {
	if s.executions == nil {
		return execution.Record{}, apperr.New(apperr.ExecutionUnavailable, "execution store not configured")
	}
	held, ok := s.executions.Get(execID)
	if !ok {
		return execution.Record{}, execution.ErrExecutionNotFound
	}
	if err := checkSessionOwnership(req.SessionID, held.SessionID); err != nil {
		return execution.Record{}, err
	}
	rec, err := s.executions.ResolveThreatApproval(execID, approved)
	if err != nil {
		appendAuditSafe(s.sessions, normalizeSessionID(held.SessionID), "assistant.execution.threat_resolve_failed", req.actor, map[string]any{
			"execution_id": execID,
			"approved":     approved,
			"error":        err.Error(),
		})
		return execution.Record{}, err
	}
	trimmed := strings.TrimSpace(req.Reason)
	appendAuditSafe(s.sessions, normalizeSessionID(rec.SessionID), "assistant.execution.threat_resolved", req.actor, map[string]any{
		"execution_id":    rec.ID,
		"approved":        approved,
		"status":          rec.Status,
		"security_banner": rec.SecurityBanner,
		"reason":          trimmed,
	})
	if !approved && s.assistant != nil {
		s.assistant.RecordDecisionFeedback(normalizeSessionID(rec.SessionID), rec.Command, "withheld_output", trimmed)
	}
	action := "approved"
	if !approved {
		action = "rejected"
	}
	s.notifyChanged(normalizeSessionID(rec.SessionID), "execout_"+rec.ID, action)
	return rec, nil
}

func (s *DecisionService) resolvePausedTaskDecision(req ResolveDecisionRequest, expectedKind DecisionKind, taskID, pauseID string) (ResolveDecisionResult, error) {
	if s.runner == nil || s.tasks == nil {
		return ResolveDecisionResult{}, apperr.New(apperr.AgentUnavailable, "agent runner not configured")
	}
	tk, ok := s.tasks.Get(taskID)
	if !ok {
		return ResolveDecisionResult{}, apperr.New(apperr.TaskNotFound, "task %s not found", taskID)
	}
	if err := checkSessionOwnership(req.SessionID, tk.SessionID); err != nil {
		return ResolveDecisionResult{}, err
	}
	if tk.Status != agent.StatusPaused || tk.PauseID != pauseID {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionAlreadyResolved, "pause decision %s is no longer active", req.DecisionID)
	}
	actualKind := DecisionQuestion
	if tk.PauseKind == agent.PauseStepBudget {
		actualKind = DecisionStepBudget
	}
	if actualKind != expectedKind {
		return ResolveDecisionResult{}, apperr.New(apperr.DecisionAlreadyResolved, "task %s pause kind changed", taskID)
	}

	answer, stop, err := pausedChoiceAnswer(expectedKind, req.Choice, req.Reason)
	if err != nil {
		return ResolveDecisionResult{}, err
	}
	if stop {
		if expectedKind == DecisionStepBudget {
			err = s.runner.Start(taskID, "stop")
		} else {
			err = s.runner.Stop(taskID)
		}
	} else {
		err = s.runner.Start(taskID, answer)
	}
	if err != nil {
		return ResolveDecisionResult{}, err
	}
	auditEvent := "assistant.task.answered"
	action := "answered"
	if stop {
		auditEvent = "assistant.task.stopped"
		action = "stopped"
	}
	appendAuditSafe(s.sessions, normalizeSessionID(tk.SessionID), auditEvent, "user", map[string]any{
		"task_id": taskID,
		"kind":    string(expectedKind),
		"choice":  req.Choice,
		"reason":  strings.TrimSpace(req.Reason),
	})
	s.notifyChanged(normalizeSessionID(tk.SessionID), req.DecisionID, action)
	return ResolveDecisionResult{
		ID: req.DecisionID, Kind: expectedKind, SessionID: normalizeSessionID(tk.SessionID),
		Choice: req.Choice, Resolved: true,
	}, nil
}

func pausedChoiceAnswer(kind DecisionKind, choice, reason string) (answer string, stop bool, err error) {
	switch choice {
	case "stop":
		return "", true, nil
	case "reply":
		return strings.TrimSpace(reason), false, nil
	case "grant_10", "grant_20", "grant_30":
		if kind != DecisionStepBudget {
			return "", false, apperr.New(apperr.DecisionChoiceInvalid, "step grant choice only valid for step_budget")
		}
		return strings.TrimPrefix(choice, "grant_"), false, nil
	default:
		return "", false, apperr.New(apperr.DecisionChoiceInvalid, "invalid choice %q for %s decision", choice, kind)
	}
}

// HandleListDecisions serves GET /api/v1/sessions/{sessionID}/decisions.
func HandleListDecisions(svc *DecisionService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "sessionID")
		if sessionID != "default" && !isValidSessionID(sessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		if svc == nil {
			writeJSON(w, http.StatusOK, []Decision{})
			return
		}
		writeJSON(w, http.StatusOK, svc.List(sessionID))
	}
}

// HandleResolveDecision serves POST /api/v1/decisions/{id}.
func HandleResolveDecision(svc *DecisionService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svc == nil {
			writeError(w, apperr.ProposalsUnavailable, nil)
			return
		}
		id := chi.URLParam(r, "id")
		if !decisionIDPattern.MatchString(id) {
			writeError(w, apperr.DecisionIDInvalid, nil)
			return
		}
		var req ResolveDecisionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		req.SessionID = strings.TrimSpace(req.SessionID)
		if req.SessionID == "" {
			reject(w, apperr.FieldRequired, "session_id is required")
			return
		}
		if req.SessionID != "default" && !isValidSessionID(req.SessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		if len(req.Reason) > maxDecisionReasonLen {
			reject(w, apperr.FieldTooLong, "reason cannot exceed %d characters", maxDecisionReasonLen)
			return
		}
		req.DecisionID = id
		res, err := svc.Resolve(r.Context(), req)
		if err != nil {
			writeError(w, decisionErrorCode(err), err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

func decisionErrorCode(err error) *apperr.Code {
	if code := apperr.CodeOf(err); code != nil {
		return code
	}
	return apperr.DecisionNotFound
}

// PublishDecisionChanged notifies WebSocket subscribers that a session's
// pending decision set changed.
func (h *EventHub) PublishDecisionChanged(sessionID, decisionID, action string) {
	if h == nil {
		return
	}
	h.publish("decision.changed", "decision."+action, time.Now().Unix(), normalizeSessionID(sessionID), "", map[string]any{
		"id":         decisionID,
		"session_id": normalizeSessionID(sessionID),
		"action":     action,
	}, true)
}
