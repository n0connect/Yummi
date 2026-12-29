package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/executor"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/orchestrator/internal/session"
)

// HandleGatewayStatus reports the trust-boundary daemon's current state.
// Returns a degraded response rather than an error when gateway is unavailable,
// so the UI can display the connectivity state without 5xx noise.
func HandleGatewayStatus(pc *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if pc == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"level":                    0,
				"rules_active":             false,
				"policy_kernel_consistent": false,
				"enforcement_generation":   0,
				"status":                   "not_configured",
			})
			return
		}

		status, err := pc.GetStatus()
		if err != nil {
			unreachable(w, "read gateway status", err, map[string]any{
				"level":                    0,
				"rules_active":             false,
				"policy_kernel_consistent": false,
				"enforcement_generation":   0,
				"status":                   "disconnected",
			})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"level":                    status.Level,
			"rules_active":             status.RulesActive,
			"uptime_secs":              status.UptimeSecs,
			"policy_kernel_consistent": status.PolicyKernelConsistent,
			"enforcement_generation":   status.EnforcementGeneration,
			"last_reconcile_error":     status.LastReconcileError,
			"status":                   "connected",
		})
	}
}

func HandleSandboxStatus(bridge *sandbox.Bridge) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if bridge == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"container": "",
				"status":    "not_configured",
			})
			return
		}

		status := "healthy"
		if err := bridge.Ping(r.Context()); err != nil {
			logging.Failure("ping sandbox", err)
			status = "unreachable"
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"container": bridge.ContainerName(),
			"status":    status,
		})
	}
}

// HandleSandboxUpload copies one operator-supplied file onto the sandbox
// desktop (bridge.UploadFile's desktopDir) — e.g. a VPN config or a private
// key the operator wants available to tools running inside the sandbox.
// Deliberately NOT routed through executor.RunScopedCommand/gateway: this
// never touches the network, local host-to-sandbox filesystem copy only, the
// same reasoning sandboxmcp.NeedsTarget already applies to pure local-file
// MCP tools (checksec_audit, consolidate_hosts, ...). multipart/form-data,
// field name "file" (optional "session_id" field for audit attribution);
// size is bounded by BodyLimit's existing 8 MiB cap.
//
// Every other side-effecting operator action in this codebase leaves an
// audit trail (the gateway's own hash-chained log for scope/rule decisions,
// appendAuditSafe for a blocked sandbox/exec) — a silent file landing in the
// sandbox would be the one exception. Logged on both outcomes (sm may be
// nil, e.g. in tests exercising the handler directly — appendAuditSafe
// degrades to a no-op rather than panicking, same as every other caller).
func HandleSandboxUpload(bridge *sandbox.Bridge, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if bridge == nil {
			writeError(w, apperr.SandboxUnavailable, nil)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeError(w, apperr.FieldRequired, apperr.Wrap(apperr.FieldRequired, err, "file field is required"))
			return
		}
		defer func() { _ = file.Close() }()
		sessionID := normalizeSessionID(r.FormValue("session_id"))

		safeName, err := sandbox.SanitizeUploadFilename(header.Filename)
		if err != nil {
			writeError(w, apperr.FileInvalid, err)
			return
		}
		if err := bridge.UploadFile(r.Context(), safeName, file); err != nil {
			appendAuditSafe(sm, sessionID, "sandbox.upload.failed", "operator", map[string]any{
				"filename": safeName, "size": header.Size, "error": err.Error(),
			})
			writeError(w, apperr.SandboxUploadFailed, err)
			return
		}
		appendAuditSafe(sm, sessionID, "sandbox.upload", "operator", map[string]any{
			"filename": safeName, "size": header.Size,
		})
		writeJSON(w, http.StatusOK, map[string]any{"filename": safeName, "status": "uploaded"})
	}
}

// HandleSandboxExec runs a single command in the sandbox Kali container.
// All commands pass through a gateway scope check before execution; fail-closed
// if gateway is unavailable.
func HandleSandboxExec(bridge *sandbox.Bridge, pc *gateway.Client, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if bridge == nil {
			writeError(w, apperr.SandboxUnavailable, nil)
			return
		}

		var req struct {
			Command            string `json:"command"`
			SessionID          string `json:"session_id,omitempty"`
			ConfirmDestructive bool   `json:"confirm_destructive,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		if req.Command == "" {
			reject(w, apperr.FieldRequired, "command is required")
			return
		}

		sessionID := normalizeSessionID(req.SessionID)

		// Enforce the destructive-command floor on direct /sandbox/exec calls
		// so autonomous external clients (such as brain/) cannot bypass the
		// validator's destructive guard without explicit confirmation.
		if !req.ConfirmDestructive {
			v := conductor.NewValidator()
			checked := v.ValidateChatResponse(conductor.ChatResponse{
				Intent: "suggest_command",
				Proposals: []conductor.Proposal{{
					Command: req.Command,
				}},
			})
			if len(checked.Proposals) > 0 && checked.Proposals[0].ForceApprovalReason != "" {
				appendAuditSafe(sm, sessionID, "sandbox.exec.blocked", "validator", map[string]any{
					"command": req.Command,
					"reason":  checked.Proposals[0].ForceApprovalReason,
				})
				reject(w, apperr.FieldInvalid, "destructive command blocked without confirm_destructive=true: %s", checked.Proposals[0].ForceApprovalReason)
				return
			}
		}

		// All scope decisions and the nftables unlock happen inside
		// RunScopedCommand — gateway is the sole authority. This is fail-closed:
		// if gateway is unavailable, the command is rejected.
		result, err := executor.RunScopedCommand(r.Context(), bridge, pc, req.Command)
		if err != nil {
			if errors.Is(err, executor.ErrOutOfScope) {
				appendAuditSafe(sm, sessionID, "sandbox.exec.blocked", "gateway", map[string]any{
					"command": req.Command,
					"error":   err.Error(),
				})
				writeError(w, apperr.OutOfScope, nil)
				return
			}
			appendAuditSafe(sm, sessionID, "sandbox.exec.blocked", "gateway", map[string]any{
				"command": req.Command,
				"error":   err.Error(),
			})
			writeError(w, apperr.ScopeCheckUnavailable, err)
			return
		}

		appendAuditSafe(sm, sessionID, "sandbox.exec.completed", "orchestrator", map[string]any{
			"command":     req.Command,
			"exit_code":   result.ExitCode,
			"duration_ms": result.Duration,
		})

		stdout := result.Stdout
		stderr := result.Stderr
		threatMsg := threatscan.FirstThreatMessage(stdout+"\n"+stderr, threatscan.ScopeContext)
		if threatMsg != "" {
			if banner := threatscan.Banner(stdout + "\n" + stderr); banner != "" {
				stdout = banner + "\n\n" + stdout
			}
		}

		resp := map[string]any{
			"exit_code":   result.ExitCode,
			"stdout":      stdout,
			"stderr":      stderr,
			"duration_ms": result.Duration,
		}
		if threatMsg != "" {
			resp["threat_warning"] = threatMsg
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// HandleGetWebSearch reports whether web research is currently enabled.
// GET /api/v1/system/web-search
func HandleGetWebSearch(_ *sandbox.Bridge) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": IsWebSearchEnabled()})
	}
}

// HandleSetWebSearch updates whether web research is dynamically enabled.
// State is stored in the orchestrator and served to sandbox-MCP via the
// read-only :9081 policy listener so UID 1000 sandbox commands cannot alter it.
// POST /api/v1/system/web-search {"enabled": true|false}
func HandleSetWebSearch(_ *sandbox.Bridge, sm *session.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		SetWebSearchEnabled(req.Enabled)
		appendAuditSafe(sm, "default", "system.web_search", "operator", map[string]any{
			"enabled": req.Enabled,
		})
		writeJSON(w, http.StatusOK, map[string]any{"enabled": req.Enabled})
	}
}
