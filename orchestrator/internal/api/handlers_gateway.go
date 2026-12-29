package api

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
)

// hostnamePatternPattern allows a hostname glob: optional leading "*.", then
// dot-separated alphanumeric/hyphen labels. Rejects whitespace, slashes,
// schemes, and other junk before it reaches the gateway.
var hostnamePatternPattern = regexp.MustCompile(`^(\*\.)?([a-zA-Z0-9-]+\.)*[a-zA-Z0-9-]+$`)

type hostnameRuleRequest struct {
	List    string `json:"list"`    // "allow" | "block"
	Pattern string `json:"pattern"` // e.g. "*.example.com"
}

func decodeHostnameRule(w http.ResponseWriter, r *http.Request) (hostnameRuleRequest, bool) {
	var req hostnameRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, apperr.BodyInvalid, err)
		return req, false
	}
	if req.List != "allow" && req.List != "block" {
		reject(w, apperr.FieldInvalid, "list must be 'allow' or 'block'")
		return req, false
	}
	if len(req.Pattern) < 1 || len(req.Pattern) > 253 || !hostnamePatternPattern.MatchString(req.Pattern) {
		reject(w, apperr.FieldInvalid, "pattern must be a hostname or wildcard (e.g. example.com or *.example.com)")
		return req, false
	}
	return req, true
}

// HandleGatewayAddHostnameRule adds a hostname pattern to the allow/block list
// at runtime (in-memory; resets on restart). Body: {list, pattern}.
func HandleGatewayAddHostnameRule(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeHostnameRule(w, r)
		if !ok {
			return
		}
		if c == nil {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		hp, err := c.AddHostnameRule(req.List, req.Pattern)
		if err != nil {
			writeError(w, apperr.HostnameRuleNotAdded, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"allow": hp.Allow, "block": hp.Block, "status": "connected"})
	}
}

// HandleGatewayRemoveHostnameRule removes a hostname pattern. Body: {list, pattern}.
func HandleGatewayRemoveHostnameRule(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeHostnameRule(w, r)
		if !ok {
			return
		}
		if c == nil {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		hp, err := c.RemoveHostnameRule(req.List, req.Pattern)
		if err != nil {
			writeError(w, apperr.HostnameRuleNotRemoved, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"allow": hp.Allow, "block": hp.Block, "status": "connected"})
	}
}

// validNetwork reports whether s is a syntactically valid IP address or CIDR
// prefix. net/netip bound-checks octets and prefix length, so this rejects
// malformed input (out-of-range octets, bad masks) without a blacklist.
func validNetwork(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	_, err := netip.ParsePrefix(s)
	return err == nil
}

// HandleGatewayRules returns all currently active gateway policy rules.
func HandleGatewayRules(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c == nil {
			writeJSON(w, http.StatusOK, map[string]any{"rules": []gateway.RuleView{}, "status": "not_configured"})
			return
		}
		rules, err := c.ListRules()
		if err != nil {
			unreachable(w, "list gateway rules", err, map[string]any{"rules": []gateway.RuleView{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "status": "connected"})
	}
}

type addGatewayRuleRequest struct {
	Network string `json:"network"`
	TTLSecs uint64 `json:"ttl_secs"`
	Reason  string `json:"reason"`
	Source  string `json:"source,omitempty"` // "" / "manual" (operator) or "agent" (autonomous client; cannot override scope.block)
}

// HandleGatewayAddRule adds an operator-issued temporary rule. The reason
// field is mandatory — this is the orchestrator-side half of the defense in
// depth; the gateway itself also rejects an empty reason.
func HandleGatewayAddRule(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req addGatewayRuleRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		if req.Reason == "" {
			reject(w, apperr.FieldRequired, "reason is required")
			return
		}
		if req.Network == "" {
			reject(w, apperr.FieldRequired, "network is required")
			return
		}
		if len(req.Network) > 45 {
			reject(w, apperr.FieldTooLong, "network is too long (max 45 characters)")
			return
		}
		if req.TTLSecs < 1 || req.TTLSecs > 86400 {
			reject(w, apperr.FieldInvalid, "ttl_secs must be between 1 and 86400")
			return
		}
		if !reasonPattern.MatchString(req.Reason) {
			reject(w, apperr.FieldInvalid, "reason must be 1-500 characters and contain only alphanumeric, spaces, and basic punctuation")
			return
		}
		// Syntax-validate the target as an IP or CIDR before it ever reaches the
		// gateway/nftables. The gateway is the authority and re-validates, but a
		// structural check here rejects garbage with a clean 400 (instead of a
		// 502 round-trip) and keeps malformed input out of the nftables path.
		if !validNetwork(req.Network) {
			reject(w, apperr.FieldInvalid, "network must be a valid IP or CIDR (e.g. 10.0.0.5 or 10.0.0.0/24)")
			return
		}
		if req.Source != "" && req.Source != "manual" && req.Source != "agent" {
			reject(w, apperr.FieldInvalid, "source must be 'manual' or 'agent'")
			return
		}
		if c == nil {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		var (
			ruleID    string
			expiresAt int64
			err       error
		)
		if req.Source == "agent" {
			ruleID, expiresAt, err = c.AddTemporaryRule(req.Network, req.TTLSecs, req.Reason)
		} else {
			ruleID, expiresAt, err = c.AddManualRule(req.Network, req.TTLSecs, req.Reason)
		}
		if err != nil {
			writeError(w, apperr.RuleNotAdded, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rule_id": ruleID, "expires_at": expiresAt})
	}
}

// HandleGatewayRemoveRule removes a rule by ID.
func HandleGatewayRemoveRule(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ruleID := chi.URLParam(r, "id")
		if ruleID == "" {
			reject(w, apperr.FieldRequired, "rule id is required")
			return
		}
		if !isValidSessionID(ruleID) {
			writeError(w, apperr.RuleIDInvalid, nil)
			return
		}
		if c == nil {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		if err := c.RemoveRule(ruleID); err != nil {
			writeError(w, apperr.RuleNotRemoved, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": ruleID})
	}
}

// HandleGatewayFingerprintConfig returns the gateway's fingerprint-masking configuration.
func HandleGatewayFingerprintConfig(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c == nil {
			writeJSON(w, http.StatusOK, map[string]any{"status": "not_configured"})
			return
		}
		cfg, err := c.GetFingerprintConfig()
		if err != nil {
			unreachable(w, "read gateway fingerprint settings", err, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ttl_normalize":     cfg.TTLNormalize,
			"mac_randomization": cfg.MACRandomization,
			"status":            "connected",
		})
	}
}

// HandleGatewayHostnamePolicy returns the gateway's configured hostname
// allow/block patterns (operator visibility; the lists are config-level).
func HandleGatewayHostnamePolicy(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c == nil {
			writeJSON(w, http.StatusOK, map[string]any{"status": "not_configured"})
			return
		}
		hp, err := c.GetHostnamePolicy()
		if err != nil {
			unreachable(w, "read hostname policy", err, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"allow":  hp.Allow,
			"block":  hp.Block,
			"status": "connected",
		})
	}
}

// HandleGatewayEgressMode returns the gateway's current egress mode.
func HandleGatewayEgressMode(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c == nil {
			writeJSON(w, http.StatusOK, map[string]any{"status": "not_configured"})
			return
		}
		mode, err := c.GetEgressMode()
		if err != nil {
			unreachable(w, "read egress mode", err, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"mode": mode, "status": "connected"})
	}
}

type setEgressModeRequest struct {
	Mode string `json:"mode"`
}

// HandleGatewaySetEgressMode sets the gateway's egress mode. The body is
// {"mode":"block"|"allow"|"ask"}; an invalid mode is rejected with 400 before
// reaching the gateway.
func HandleGatewaySetEgressMode(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req setEgressModeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, apperr.BodyInvalid, err)
			return
		}
		switch req.Mode {
		case "block_all", "block_except_rules", "allow_all", "ask", "block", "rules_only", "allow", "ask_every_time":
		default:
			reject(w, apperr.FieldInvalid, "mode must be one of block_all, block_except_rules, allow_all, ask")
			return
		}
		if c == nil {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		mode, err := c.SetEgressMode(req.Mode)
		if err != nil {
			writeError(w, apperr.EgressModeNotChanged, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"mode": mode})
	}
}

// HandleGatewayAudit returns the most recent N audit log rows plus the
// chain-verification result.
func HandleGatewayAudit(c *gateway.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := 50
		if v := r.URL.Query().Get("limit"); v != "" {
			if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
				limit = clampLimit(parsed)
			}
		}
		if c == nil {
			writeJSON(w, http.StatusOK, map[string]any{"rows": []gateway.AuditRowView{}, "chain_verified": false, "status": "not_configured"})
			return
		}
		rows, verified, err := c.GetAuditLog(limit)
		if err != nil {
			unreachable(w, "read gateway audit log", err, map[string]any{"rows": []gateway.AuditRowView{}, "chain_verified": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "chain_verified": verified, "status": "connected"})
	}
}
