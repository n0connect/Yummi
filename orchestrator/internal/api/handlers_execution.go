package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/executor"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/session"
)

func HandleListExecutions(store *execution.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeError(w, apperr.ExecutionUnavailable, nil)
			return
		}
		sessionID := chi.URLParam(r, "sessionID")
		if !isValidSessionID(sessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil {
				writeError(w, apperr.LimitInvalid, err)
				return
			}
			limit = clampLimit(v)
		}
		records := store.ListBySession(normalizeSessionID(sessionID), limit)
		writeJSON(w, http.StatusOK, records)
	}
}

func HandleGetExecution(store *execution.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeError(w, apperr.ExecutionUnavailable, nil)
			return
		}
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.ExecutionIDInvalid, nil)
			return
		}
		record, ok := store.Get(id)
		if !ok {
			writeError(w, apperr.ExecutionNotFound, nil)
			return
		}
		writeJSON(w, http.StatusOK, record)
	}
}

func HandleCancelExecution(store *execution.Store, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeError(w, apperr.ExecutionUnavailable, nil)
			return
		}
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.ExecutionIDInvalid, nil)
			return
		}
		rec, err := store.Cancel(id)
		if err != nil {
			appendAuditSafe(sm, normalizeSessionID(rec.SessionID), "assistant.execution.cancel_failed", "user", map[string]any{
				"execution_id": id,
				"error":        err.Error(),
			})
			writeError(w, codeFor(err, apperr.ExecutionNotCanceled, execution.ErrExecutionNotFound, execution.ErrExecutionTerminal), err)
			return
		}

		appendAuditSafe(sm, normalizeSessionID(rec.SessionID), "assistant.execution.cancel_requested", "user", map[string]any{
			"execution_id": rec.ID,
			"proposal_id":  rec.ProposalID,
			"status":       rec.Status,
		})
		writeJSON(w, http.StatusOK, rec)
	}
}

// HandleResolveEgress settles an execution held in the egress-approval state
// (gateway Ask mode). On approval it opens a temporary gateway allow rule for
// the target and the execution resumes; on denial it ends as failed. This is
// the operator-facing half of the egress "ask" round-trip — the orchestrator
// holds the command fail-closed until the operator decides here.
func HandleResolveEgress(store *execution.Store, pc *gateway.Client, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeError(w, apperr.ExecutionUnavailable, nil)
			return
		}
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.ExecutionIDInvalid, nil)
			return
		}
		var req struct {
			Approved bool `json:"approved"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}

		// Snapshot the target before resolving (ResolveEgress clears it on the
		// approved path) so the audit entry records what was decided.
		held, _ := store.Get(id)
		target := held.EgressTarget

		unlock := func() error {
			approved, err := held.ApprovedIPs()
			if err != nil {
				return err
			}
			return executor.UnlockEgressTarget(pc, target, held.Command, approved...)
		}
		rec, err := store.ResolveEgress(id, req.Approved, unlock)
		if err != nil {
			appendAuditSafe(sm, normalizeSessionID(held.SessionID), "assistant.execution.egress_resolve_failed", "user", map[string]any{
				"execution_id": id,
				"target":       target,
				"approved":     req.Approved,
				"error":        err.Error(),
			})
			writeError(w, codeFor(err, apperr.EgressNotResolved, execution.ErrExecutionNotFound, execution.ErrNotAwaitingEgress), err)
			return
		}

		appendAuditSafe(sm, normalizeSessionID(rec.SessionID), "assistant.execution.egress_resolved", "user", map[string]any{
			"execution_id": rec.ID,
			"target":       target,
			"approved":     req.Approved,
			"status":       rec.Status,
		})
		writeJSON(w, http.StatusOK, rec)
	}
}

// HandleResolveThreatApproval settles a content-layer hold on a completed
// single-command assistant execution. Approving lets the UI feed the already
// sanitized output back into the conductor; rejecting keeps it out of the LLM
// context while preserving it for the operator's audit trail.
func HandleResolveThreatApproval(store *execution.Store, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeError(w, apperr.ExecutionUnavailable, nil)
			return
		}
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.ExecutionIDInvalid, nil)
			return
		}
		var req struct {
			Approved bool `json:"approved"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}

		held, _ := store.Get(id)
		rec, err := store.ResolveThreatApproval(id, req.Approved)
		if err != nil {
			appendAuditSafe(sm, normalizeSessionID(held.SessionID), "assistant.execution.threat_resolve_failed", "user", map[string]any{
				"execution_id": id,
				"approved":     req.Approved,
				"error":        err.Error(),
			})
			writeError(w, codeFor(err, apperr.ThreatNotResolved, execution.ErrExecutionNotFound, execution.ErrNotAwaitingThreat), err)
			return
		}
		appendAuditSafe(sm, normalizeSessionID(rec.SessionID), "assistant.execution.threat_resolved", "user", map[string]any{
			"execution_id":    rec.ID,
			"approved":        req.Approved,
			"status":          rec.Status,
			"security_banner": rec.SecurityBanner,
		})
		writeJSON(w, http.StatusOK, rec)
	}
}
