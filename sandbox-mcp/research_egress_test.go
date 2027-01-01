package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestResearchFailurePreservesOnlyTypedApproval(t *testing.T) {
	err := fmt.Errorf("wrapped HTTP error: %w", &researchEgressError{Kind: "egress_approval_required", Target: "1.1.1.1", IPs: []string{"1.1.1.1"}})
	var actual researchEgressError
	result, _, callErr := failResult(researchFailure(err, "unavailable"))
	if text := contentText(t, result, callErr); !result.IsError || json.Unmarshal([]byte(text), &actual) != nil || actual.Target != "1.1.1.1" || len(actual.IPs) != 1 {
		t.Fatalf("approval lost across HTTP error: %q", text)
	}
	result, _, callErr = failResult(researchFailure(fmt.Errorf("provider credential body must remain private"), "unavailable"))
	if got := contentText(t, result, callErr); got != "unavailable (SB-RES-003)" {
		t.Fatalf("ordinary error details escaped: %s", got)
	}
}
