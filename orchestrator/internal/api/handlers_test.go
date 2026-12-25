package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/gateway/gatewaytest"
	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
)

// A target the gateway reports in scope is already open in its packet filter, so
// the direct-exec endpoint asks and changes nothing.
func TestHandleSandboxExecChecksScopeWithoutChangingRules(t *testing.T) {
	var requests []string
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		requests = append(requests, req.Type)
		return gateway.Response{Type: "scope_check_result", IP: req.IP, InScope: true}
	})
	pc := gateway.NewClient(socket)
	bridge := sandbox.NewBridge("yummi-sandbox-test-nonexistent") // Exec will fail — fine, we only assert the gateway traffic

	body := strings.NewReader(`{"command":"nmap -sV 10.0.0.5"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sandbox/exec", body)
	w := httptest.NewRecorder()
	HandleSandboxExec(bridge, pc, nil).ServeHTTP(w, req)

	if len(requests) != 1 || requests[0] != "check_scope" {
		t.Fatalf("gateway requests = %v, want exactly one check_scope", requests)
	}
}

func TestHandleSandboxExecBlocksTargetedCommandWhenGatewayUnavailable(t *testing.T) {
	h := HandleSandboxExec(sandbox.NewBridge("unused-container"), nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sandbox/exec", strings.NewReader(`{"command":"nmap -sV 10.0.0.1"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when gateway is unavailable, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "gateway scope check unavailable") {
		t.Fatalf("expected gateway unavailable error, got: %s", w.Body.String())
	}
}
