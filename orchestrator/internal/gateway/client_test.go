package gateway_test

import (
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/gateway/gatewaytest"
)

func TestClientGetStatus(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "get_status" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{
			Type:                   "status",
			Level:                  2,
			RulesActive:            true,
			UptimeSecs:             77,
			PolicyKernelConsistent: true,
			EnforcementGeneration:  9,
		}
	})

	c := gateway.NewClient(socket)
	status, err := c.GetStatus()
	if err != nil {
		t.Fatalf("get status: %v", err)
	}
	if status.Level != 2 || !status.RulesActive || status.UptimeSecs != 77 ||
		!status.PolicyKernelConsistent || status.EnforcementGeneration != 9 {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestClientCheckScope(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "check_scope" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{
			Type:    "scope_check_result",
			IP:      req.IP,
			InScope: req.IP == "10.0.0.5",
		}
	})

	c := gateway.NewClient(socket)
	ok, err := c.CheckScope("10.0.0.5")
	if err != nil {
		t.Fatalf("check scope: %v", err)
	}
	if !ok {
		t.Fatal("expected IP to be in scope")
	}
}

func TestClientCheckHostname(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "check_hostname" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		verdict := "neutral"
		switch req.Host {
		case "ads.evil.com":
			verdict = "block"
		case "api.acme.com":
			verdict = "allow"
		}
		return gateway.Response{Type: "hostname_result", Host: req.Host, Verdict: verdict}
	})
	c := gateway.NewClient(socket)

	for host, want := range map[string]string{
		"ads.evil.com": "block",
		"api.acme.com": "allow",
		"example.org":  "neutral",
	} {
		got, err := c.CheckHostname(host)
		if err != nil {
			t.Fatalf("CheckHostname(%q): %v", host, err)
		}
		if got != want {
			t.Errorf("CheckHostname(%q) = %q, want %q", host, got, want)
		}
	}
}

// An older gateway with no check_hostname support returns no verdict; the
// client must degrade to "neutral" so the IP-egress flow stays the authority.
func TestClientCheckHostnameDegradesToNeutral(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		return gateway.Response{Type: "hostname_result", Host: req.Host} // no verdict
	})
	c := gateway.NewClient(socket)
	got, err := c.CheckHostname("anything.com")
	if err != nil {
		t.Fatalf("CheckHostname: %v", err)
	}
	if got != "neutral" {
		t.Fatalf("expected neutral degrade, got %q", got)
	}
}

func TestClientGetHostnamePolicy(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "get_hostname_policy" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{Type: "hostname_policy", Allow: []string{"*.acme.com"}, Block: []string{"*.evil.com"}}
	})
	c := gateway.NewClient(socket)
	hp, err := c.GetHostnamePolicy()
	if err != nil {
		t.Fatalf("GetHostnamePolicy: %v", err)
	}
	if len(hp.Allow) != 1 || hp.Allow[0] != "*.acme.com" || len(hp.Block) != 1 || hp.Block[0] != "*.evil.com" {
		t.Fatalf("unexpected hostname policy: %+v", hp)
	}
}

func TestClientAddRemoveHostnameRule(t *testing.T) {
	block := []string{}
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		switch req.Type {
		case "add_hostname_rule":
			block = append(block, req.Pattern)
		case "remove_hostname_rule":
			out := block[:0]
			for _, p := range block {
				if p != req.Pattern {
					out = append(out, p)
				}
			}
			block = out
		default:
			return gateway.Response{Type: "error", Message: "unexpected"}
		}
		return gateway.Response{Type: "hostname_policy", Allow: []string{}, Block: append([]string{}, block...)}
	})
	c := gateway.NewClient(socket)

	hp, err := c.AddHostnameRule("block", "*.tracker.com")
	if err != nil {
		t.Fatalf("AddHostnameRule: %v", err)
	}
	if len(hp.Block) != 1 || hp.Block[0] != "*.tracker.com" {
		t.Fatalf("add did not reflect: %+v", hp.Block)
	}
	hp, err = c.RemoveHostnameRule("block", "*.tracker.com")
	if err != nil {
		t.Fatalf("RemoveHostnameRule: %v", err)
	}
	if len(hp.Block) != 0 {
		t.Fatalf("remove did not reflect: %+v", hp.Block)
	}
}

// A gateway error response (e.g. malformed pattern) surfaces as a Go error.
func TestClientAddHostnameRuleError(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		return gateway.Response{Type: "error", Message: "malformed hostname pattern"}
	})
	c := gateway.NewClient(socket)
	if _, err := c.AddHostnameRule("block", "***"); err == nil {
		t.Fatal("expected an error for a gateway error response")
	}
}

func TestClientPingChunkedResponse(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, true, func(req gateway.Request) gateway.Response {
		if req.Type != "ping" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{Type: "pong"}
	})

	c := gateway.NewClient(socket)
	if err := c.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestClientReturnsGatewayError(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		return gateway.Response{Type: "error", Message: "denied by policy"}
	})

	c := gateway.NewClient(socket)
	err := c.Ping()
	if err == nil {
		t.Fatal("expected gateway error")
	}
	if !strings.Contains(err.Error(), "denied by policy") {
		t.Fatalf("expected policy error, got: %v", err)
	}
}

func TestClientListRules(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "list_rules" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		expiresAt := int64(9999)
		return gateway.Response{
			Type: "rule_list",
			Rules: []gateway.RuleView{
				{ID: "manual-1", Action: "allow", Network: "10.0.0.5/32", Description: "[manual] test", ExpiresAt: &expiresAt, Source: "manual"},
			},
		}
	})

	c := gateway.NewClient(socket)
	rules, err := c.ListRules()
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	if len(rules) != 1 || rules[0].Source != "manual" {
		t.Fatalf("unexpected rules: %+v", rules)
	}
}

func TestClientGetAuditLog(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "get_audit_log" || req.Limit != 10 {
			return gateway.Response{Type: "error", Message: "unexpected request"}
		}
		return gateway.Response{
			Type:          "audit_log",
			AuditRows:     []gateway.AuditRowView{{ID: 1, Timestamp: 1000, SrcIP: "gateway", DstIP: "10.0.0.5/32", Decision: "rule_added", Reason: "[manual] test"}},
			ChainVerified: true,
		}
	})

	c := gateway.NewClient(socket)
	rows, verified, err := c.GetAuditLog(10)
	if err != nil {
		t.Fatalf("get audit log: %v", err)
	}
	if !verified || len(rows) != 1 {
		t.Fatalf("unexpected audit log: rows=%+v verified=%v", rows, verified)
	}
}

func TestClientAddManualRule(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "add_manual_rule" || req.Reason == "" {
			return gateway.Response{Type: "error", Message: "unexpected request or missing reason"}
		}
		return gateway.Response{Type: "rule_added", RuleID: "manual-1", ExpiresAt: 1700}
	})

	c := gateway.NewClient(socket)
	ruleID, expiresAt, err := c.AddManualRule("10.0.0.5/32", 600, "emergency access for finding F-12")
	if err != nil {
		t.Fatalf("add manual rule: %v", err)
	}
	if ruleID != "manual-1" || expiresAt != 1700 {
		t.Fatalf("unexpected result: ruleID=%s expiresAt=%d", ruleID, expiresAt)
	}
}

func TestClientAddTemporaryRule(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "add_temporary_rule" {
			return gateway.Response{Type: "error", Message: "unexpected request"}
		}
		return gateway.Response{Type: "rule_added", RuleID: "temp-1", ExpiresAt: 1700}
	})

	c := gateway.NewClient(socket)
	ruleID, expiresAt, err := c.AddTemporaryRule("10.0.0.5/32", 600, "agent execution")
	if err != nil {
		t.Fatalf("add temporary rule: %v", err)
	}
	if ruleID != "temp-1" || expiresAt != 1700 {
		t.Fatalf("unexpected result: ruleID=%s expiresAt=%d", ruleID, expiresAt)
	}
}

func TestClientRemoveRule(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "remove_rule" || req.RuleID != "temp-2" {
			return gateway.Response{Type: "error", Message: "unexpected request"}
		}
		return gateway.Response{Type: "rule_removed", RuleID: "temp-2"}
	})

	c := gateway.NewClient(socket)
	if err := c.RemoveRule("temp-2"); err != nil {
		t.Fatalf("remove rule: %v", err)
	}
}

func TestClientGetFingerprintConfig(t *testing.T) {
	ttl := uint8(64)
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "get_fingerprint_config" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{
			Type:             "fingerprint_config",
			TTLNormalize:     &ttl,
			MACRandomization: true,
		}
	})

	c := gateway.NewClient(socket)
	cfg, err := c.GetFingerprintConfig()
	if err != nil {
		t.Fatalf("get fingerprint config: %v", err)
	}
	if cfg.TTLNormalize == nil || *cfg.TTLNormalize != 64 || !cfg.MACRandomization {
		t.Fatalf("unexpected fingerprint config: %+v", cfg)
	}
}

func TestClientGetEgressMode(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "get_egress_mode" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{Type: "egress_mode", Mode: "ask"}
	})

	c := gateway.NewClient(socket)
	mode, err := c.GetEgressMode()
	if err != nil {
		t.Fatalf("get egress mode: %v", err)
	}
	if mode != "ask" {
		t.Fatalf("expected mode 'ask', got %q", mode)
	}
}

func TestClientSetEgressMode(t *testing.T) {
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "set_egress_mode" || req.Mode != "allow" {
			return gateway.Response{Type: "error", Message: "unexpected request"}
		}
		return gateway.Response{Type: "egress_mode", Mode: req.Mode}
	})

	c := gateway.NewClient(socket)
	mode, err := c.SetEgressMode("allow")
	if err != nil {
		t.Fatalf("set egress mode: %v", err)
	}
	if mode != "allow" {
		t.Fatalf("expected mode 'allow', got %q", mode)
	}
}

func TestClientSetEgressModeRejectsInvalid(t *testing.T) {
	c := gateway.NewClient("/nonexistent") // never reaches the socket — fails client-side
	_, err := c.SetEgressMode("turbo")
	if err == nil {
		t.Fatal("expected client-side rejection of invalid mode")
	}
	if !strings.Contains(err.Error(), "invalid egress mode") {
		t.Fatalf("expected invalid-mode error, got: %v", err)
	}
}

func TestClientCheckEgress(t *testing.T) {
	cases := map[string]string{
		"10.0.0.5": "allow",
		"8.8.8.8":  "block",
		"1.1.1.1":  "needs_approval",
	}
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		if req.Type != "check_scope" {
			return gateway.Response{Type: "error", Message: "unexpected request type"}
		}
		return gateway.Response{Type: "scope_check_result", IP: req.IP, Verdict: cases[req.IP]}
	})

	c := gateway.NewClient(socket)
	for ip, want := range cases {
		got, err := c.CheckEgress(ip)
		if err != nil {
			t.Fatalf("check egress %s: %v", ip, err)
		}
		if got != want {
			t.Fatalf("check egress %s: got %q, want %q", ip, got, want)
		}
	}
}

func TestClientCheckEgressFallsBackToInScope(t *testing.T) {
	// An older gateway that returns no verdict — CheckEgress must degrade to
	// in_scope→allow/block so it never silently proceeds.
	socket := gatewaytest.StartTestServer(t, false, func(req gateway.Request) gateway.Response {
		return gateway.Response{Type: "scope_check_result", IP: req.IP, InScope: req.IP == "10.0.0.5"}
	})

	c := gateway.NewClient(socket)
	if v, _ := c.CheckEgress("10.0.0.5"); v != "allow" {
		t.Fatalf("expected fallback 'allow', got %q", v)
	}
	if v, _ := c.CheckEgress("8.8.8.8"); v != "block" {
		t.Fatalf("expected fallback 'block', got %q", v)
	}
}

func TestClientAddManualRuleRequiresReason(t *testing.T) {
	c := gateway.NewClient("/nonexistent") // never reaches the socket — fails client-side
	_, _, err := c.AddManualRule("10.0.0.5/32", 600, "")
	if err == nil {
		t.Fatal("expected error for empty reason")
	}
}
