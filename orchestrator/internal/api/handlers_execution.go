package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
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
