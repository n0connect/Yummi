package agent

import (
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/conductor"
)

// The limits of the agent loop, for both engines. A Config field that is left at
// zero means the value here.
const (
	// DefaultStepBudget is how many steps a task may take.
	DefaultStepBudget = 15
	// DefaultApprovalTimeout is how long a task waits for the operator before it
	// pauses. A single command proposed in the chat waits just as long.
	DefaultApprovalTimeout = conductor.DefaultApprovalTTL
	// DefaultHardCap is how long the loop waits for one command or tool call.
	DefaultHardCap = 10 * time.Minute
	// DefaultSubAgentTimeout is the wall clock of one specialist run.
	DefaultSubAgentTimeout = 10 * time.Minute
	// DefaultConcurrentSubAgents is how many specialists run at the same time.
	DefaultConcurrentSubAgents = 3
)
