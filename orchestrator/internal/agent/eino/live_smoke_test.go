package eino

import (
	"os"
	"testing"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

// TestRunnerLive_RealModelRealContainer passes when the agent reaches a clean end.
// The gateway is not involved: the goal concerns the container alone.
//
//	make test-agent-live
func TestRunnerLive_RealModelRealContainer(t *testing.T) {
	if os.Getenv("YUMMI_LIVE") != "1" {
		t.Skip("live smoke: set YUMMI_LIVE=1 (needs Ollama + yummi-sandbox container)")
	}
	final := newLiveAgent(t, 6).solve(t, "live-session",
		"Identify which user we run as and the OS/kernel version on the local container (127.0.0.1), then summarize.", 10*time.Minute)
	if final.Status != agent.StatusCompleted {
		t.Fatalf("live run did not complete cleanly: %s (lastError=%q)", final.Status, final.LastError)
	}
}
