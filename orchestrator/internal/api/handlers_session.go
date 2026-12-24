package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
	"github.com/n0connect/yummi/orchestrator/internal/session"
)

// --- Session Handlers ---

func HandleListSessions(sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessions, err := sm.List()
		if err != nil {
			writeError(w, apperr.StoreRead, err)
			return
		}
		writeJSON(w, http.StatusOK, sessions)
	}
}

// Invalidate the operator's global conversation list without broadcasting
// conversation contents across session-filtered streams. Replay heals reconnects.
func publishSessionChange(hubs []*EventHub, event, id string) {
	for _, hub := range hubs {
		if hub != nil {
			hub.publish("session.changed", event, time.Now().Unix(), "", "", map[string]string{"id": id}, true)
		}
	}
}

func HandleCreateSession(sm *session.Manager, hubs ...*EventHub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		if req.Name == "" {
			reject(w, apperr.FieldRequired, "name is required")
			return
		}
		if !isValidName(req.Name) {
			reject(w, apperr.FieldInvalid, "name must be 1-100 characters and only contain alphanumeric, spaces, underscores, or dashes")
			return
		}

		s := session.Session{
			ID:           uuid.New().String(),
			Name:         req.Name,
			CreatedAt:    time.Now().Unix(),
			UpdatedAt:    time.Now().Unix(),
			Status:       "active",
			GatewayLevel: 0,
		}

		if err := sm.Create(&s); err != nil {
			writeError(w, apperr.StoreWrite, err)
			return
		}
		publishSessionChange(hubs, "session.created", s.ID)
		writeJSON(w, http.StatusCreated, s)
	}
}

func HandleGetSession(sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		s, err := sm.Get(id)
		if err != nil {
			writeError(w, apperr.SessionNotFound, err)
			return
		}
		writeJSON(w, http.StatusOK, s)
	}
}

// HandleListMessages returns a session's persisted conversation in
// chronological order, so the UI can rehydrate a chat on reload or when the
// operator switches sessions in the sidebar.
func HandleListMessages(sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		limit := 200
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil {
				limit = clampLimit(v)
			}
		}
		msgs, err := sm.ListMessages(normalizeSessionID(id), limit)
		if err != nil {
			writeError(w, apperr.StoreRead, err)
			return
		}
		writeJSON(w, http.StatusOK, msgs)
	}
}

func HandleUpdateSession(sm *session.Manager, hubs ...*EventHub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		var req struct {
			Name         *string `json:"name,omitempty"`
			Status       *string `json:"status,omitempty"`
			GatewayLevel *int    `json:"gateway_level,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}

		s, err := sm.Get(id)
		if err != nil {
			writeError(w, apperr.SessionNotFound, err)
			return
		}

		if req.Name != nil {
			if !isValidName(*req.Name) {
				reject(w, apperr.FieldInvalid, "name must be 1-100 characters and only contain alphanumeric, spaces, underscores, or dashes")
				return
			}
			s.Name = *req.Name
		}
		if req.Status != nil {
			status := *req.Status
			if status != "active" && status != "closed" {
				reject(w, apperr.FieldInvalid, "status must be either active or closed")
				return
			}
			s.Status = status
		}
		if req.GatewayLevel != nil {
			lvl := *req.GatewayLevel
			if lvl < 0 || lvl > 5 {
				reject(w, apperr.FieldInvalid, "gateway_level must be between 0 and 5")
				return
			}
			s.GatewayLevel = lvl
		}
		s.UpdatedAt = time.Now().Unix()

		if err := sm.Update(s); err != nil {
			writeError(w, apperr.StoreWrite, err)
			return
		}
		publishSessionChange(hubs, "session.updated", s.ID)
		writeJSON(w, http.StatusOK, s)
	}
}

func HandleDeleteSession(sm *session.Manager, hubs ...*EventHub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !isValidSessionID(id) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		if err := sm.Delete(id); err != nil {
			writeError(w, apperr.StoreWrite, err)
			return
		}
		publishSessionChange(hubs, "session.deleted", id)
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- Target Handlers ---

func HandleListTargets(ks *knowledge.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "sessionID")
		if !isValidSessionID(sessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		writeJSON(w, http.StatusOK, ks.ListTargets(sessionID))
	}
}

func HandleCreateTarget(ks *knowledge.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "sessionID")
		if !isValidSessionID(sessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		var req struct {
			Value   string `json:"value"`
			InScope bool   `json:"in_scope"`
			Notes   string `json:"notes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		if req.Value == "" {
			reject(w, apperr.FieldRequired, "value is required")
			return
		}
		targetVal := scope.ExtractTarget("dummy " + req.Value)
		if targetVal == "" || len(req.Value) > 253 {
			reject(w, apperr.FieldInvalid, "value must be a valid IP, CIDR, hostname, or URL (max 253 chars)")
			return
		}
		if len(req.Notes) > 1000 {
			reject(w, apperr.FieldTooLong, "notes cannot exceed 1000 characters")
			return
		}

		t := knowledge.Target{
			ID:        uuid.New().String(),
			SessionID: sessionID,
			Value:     targetVal,
			InScope:   req.InScope,
			Notes:     req.Notes,
			CreatedAt: time.Now().Unix(),
		}

		if err := ks.CreateTarget(r.Context(), t); err != nil {
			writeError(w, apperr.StoreWrite, err)
			return
		}
		writeJSON(w, http.StatusCreated, t)
	}
}

// --- Finding Handlers ---

func HandleListFindings(ks *knowledge.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "sessionID")
		if !isValidSessionID(sessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		writeJSON(w, http.StatusOK, ks.ListFindings(sessionID))
	}
}

func HandleCreateFinding(ks *knowledge.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "sessionID")
		if !isValidSessionID(sessionID) {
			writeError(w, apperr.SessionIDInvalid, nil)
			return
		}
		var req struct {
			Severity    string `json:"severity"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Evidence    string `json:"evidence"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		if req.Title == "" || req.Severity == "" {
			reject(w, apperr.FieldRequired, "title and severity are required")
			return
		}
		if !isValidSeverity(req.Severity) {
			reject(w, apperr.FieldInvalid, "severity must be one of: info, low, medium, high, critical")
			return
		}
		if !titlePattern.MatchString(req.Title) {
			reject(w, apperr.FieldInvalid, "title must be 1-200 characters and contain only alphanumeric, spaces, and basic punctuation")
			return
		}
		if len(req.Description) > 5000 {
			reject(w, apperr.FieldTooLong, "description cannot exceed 5000 characters")
			return
		}
		if len(req.Evidence) > 10000 {
			reject(w, apperr.FieldTooLong, "evidence cannot exceed 10000 characters")
			return
		}

		f := knowledge.Finding{
			ID:          uuid.New().String(),
			SessionID:   sessionID,
			Severity:    req.Severity,
			Title:       req.Title,
			Description: req.Description,
			Evidence:    req.Evidence,
			Source:      "manual",
			CreatedAt:   time.Now().Unix(),
		}

		if err := ks.RecordFinding(r.Context(), f); err != nil {
			writeError(w, apperr.StoreWrite, err)
			return
		}
		writeJSON(w, http.StatusCreated, f)
	}
}

func HandleListAudit(sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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

		events, err := sm.ListAudit(sessionID, limit)
		if err != nil {
			writeError(w, apperr.StoreRead, err)
			return
		}
		writeJSON(w, http.StatusOK, events)
	}
}
