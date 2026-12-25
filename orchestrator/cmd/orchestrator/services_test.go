package main

import (
	"testing"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
)

// The loop must outwait the sandbox, also when the operator raised the limit.
// Otherwise it cancels a command that is still allowed to run.
func TestAgentWaitsLongerThanTheSandbox(t *testing.T) {
	for _, configured := range []time.Duration{0, time.Minute, 30 * time.Minute} {
		svc := &services{bridge: sandbox.NewBridge("")}
		svc.bridge.SetTimeout(configured)
		if wait, limit := svc.commandHardCap(), svc.bridge.Timeout(); wait <= limit {
			t.Errorf("configured %s: the loop waits %s, the sandbox runs %s", configured, wait, limit)
		}
	}
}
