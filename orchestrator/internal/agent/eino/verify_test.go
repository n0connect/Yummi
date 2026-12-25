package eino

import (
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

func TestVerify_NonZeroExitIsFailure(t *testing.T) {
	o, reason := verify(agent.ToolResult{Content: "boom", IsError: true})
	if o != outcomeFailure || reason == "" {
		t.Fatalf("got %v reason=%q", o, reason)
	}
}

func TestVerify_ZeroExitWithFailurePattern_DowngradedToFailure(t *testing.T) {
	cases := []string{
		"bash: nmapp: command not found",
		"Note: Host seems down. 0 hosts up",
	}
	for _, c := range cases {
		if o, _ := verify(agent.ToolResult{Content: c, IsError: false}); o != outcomeFailure {
			t.Errorf("expected failure for %q", c)
		}
	}
}

func TestVerify_CleanOutputIsSuccess(t *testing.T) {
	if o, _ := verify(agent.ToolResult{Content: "PORT 80/tcp open http", IsError: false}); o != outcomeSuccess {
		t.Fatal("expected success")
	}
}

func TestVerifyDetectsGatewayBlocked(t *testing.T) {
	result := agent.ToolResult{
		IsError: true,
		Content: `GATEWAY_BLOCKED: target "8.8.8.8" is not in scope`,
	}
	outcome, reason := verify(result)
	if outcome != outcomeBlocked {
		t.Fatalf("expected outcomeBlocked, got %v", outcome)
	}
	if reason == "" {
		t.Fatal("expected a non-empty reason")
	}
}

func TestVerifyStillClassifiesGenericFailures(t *testing.T) {
	result := agent.ToolResult{IsError: true, Content: "command not found: nmpa"}
	outcome, _ := verify(result)
	if outcome != outcomeFailure {
		t.Fatalf("expected outcomeFailure for a non-gateway error, got %v", outcome)
	}
}
