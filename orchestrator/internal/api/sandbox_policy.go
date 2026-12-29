package api

// Package api ...
import (
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
)

var webSearchEnabled atomic.Bool

func init() {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("YUMMI_WEB_SEARCH_ENABLED")))
	webSearchEnabled.Store(v == "true" || v == "1" || v == "enabled" || v == "on")
}

// IsWebSearchEnabled reports the orchestrator-authoritative web-search toggle.
func IsWebSearchEnabled() bool { return webSearchEnabled.Load() }

// SetWebSearchEnabled updates the orchestrator-authoritative web-search toggle.
// Storing the toggle inside the orchestrator (rather than sandbox /tmp) ensures
// UID 1000 sandbox commands cannot re-enable research after an operator turns it off.
func SetWebSearchEnabled(enabled bool) { webSearchEnabled.Store(enabled) }

// NewSandboxPolicyRouter exposes gateway and read-only policy decisions only.
// It deliberately has no operator routes, rule mutation, sessions, execution or
// approval endpoints. POST checks a literal IP; it does not grant access or
// resolve a hostname.
func NewSandboxPolicyRouter(pc *gateway.Client) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/hostname-policy", HandleGatewayHostnamePolicy(pc))
	mux.HandleFunc("GET /v1/web-search-policy", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": IsWebSearchEnabled()})
	})
	mux.HandleFunc("POST /v1/egress/check", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		var input struct {
			IP string `json:"ip"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil {
			reject(w, apperr.FieldRequired, "a literal IP is required")
			return
		}
		if _, err := netip.ParseAddr(input.IP); err != nil || dec.Decode(new(any)) != io.EOF {
			reject(w, apperr.FieldRequired, "a literal IP is required")
			return
		}
		if pc == nil {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		verdict, err := pc.CheckEgress(input.IP)
		if err != nil || (verdict != "allow" && verdict != "block" && verdict != "needs_approval") {
			writeError(w, apperr.GatewayUnavailable, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"verdict": verdict})
	})
	return mux
}
