package agent

import "context"

// LLM is a plain chat call, for the small questions around the tool-calling loop.
type LLM interface {
	Chat(ctx context.Context, system, user string) (string, error)
}

// ApprovalMode controls when the agent pauses for operator approval. There are
// exactly two modes.
type ApprovalMode string

const (
	// ModeAskPermission: every command waits for the operator's approval.
	ModeAskPermission ApprovalMode = "ask_permission"
	// ModeAuto: nothing waits for the operator, whatever the command, its output or
	// its target. What the gateway blocks stays blocked.
	ModeAuto ApprovalMode = "auto"
)

// Unattended reports whether nobody is asked in this mode. Every question to the
// operator depends on it. An unknown mode asks.
func (m ApprovalMode) Unattended() bool { return m == ModeAuto }

// TaskRunner is what the API needs from the engine that drives the tasks.
type TaskRunner interface {
	// CreateAndPlan creates a top-level task that is ready to start.
	CreateAndPlan(ctx context.Context, sessionID, goal string) (Task, error)
	// Start launches a planned or paused task. operatorMessage is the operator's
	// answer to a paused task, and may be empty.
	Start(taskID string, operatorMessage string) error
	// Stop cancels a task's loop and marks it stopped.
	Stop(taskID string) error
	// Approve answers the pending approval of a task or of one of its specialists.
	Approve(taskID, proposalID string, approved bool, reason string) error
	ApprovalMode() ApprovalMode
	// SetApprovalMode changes the mode for every command from now on, those of the
	// specialists included.
	SetApprovalMode(mode ApprovalMode) error
	// SetTaskAutoApprove sets one task's own AutoApproveNonCritical (see Task).
	SetTaskAutoApprove(taskID string, enable bool) error
	// ResumeRecovered starts the top-level tasks that a restart interrupted, and
	// returns how many.
	ResumeRecovered() (int, error)
	// Roles returns the sorted specialist roles a task can delegate to.
	Roles() []string
	// DelegationRuns lists the recent specialist runs.
	DelegationRuns() []DelegationRun
	// InterruptDelegation cancels one specialist, not its parent or siblings.
	InterruptDelegation(id string) error
	// Capabilities describes the engine to the operator, so that no client has to
	// guess.
	Capabilities() BackendCapabilities
}

// BackendCapabilities is the operator-visible contract of the engine.
type BackendCapabilities struct {
	Backend                string       `json:"backend"`
	ExecutionModel         string       `json:"execution_model"`
	RecoveryModel          string       `json:"recovery_model"`
	Resumable              bool         `json:"resumable"`
	NativeToolCalling      bool         `json:"native_tool_calling"`
	ApprovalMode           ApprovalMode `json:"approval_mode"`
	Roles                  []string     `json:"roles"`
	MaxHandoffDepth        int          `json:"max_handoff_depth"`
	MaxConcurrentSubAgents int          `json:"max_concurrent_sub_agents"`
	MemoryEnabled          bool         `json:"memory_enabled"`
	RetrievalModel         string       `json:"retrieval_model"`
	SkillsEnabled          bool         `json:"skills_enabled"`
	SkillCount             int          `json:"skill_count"`
	// ContextWindow is the model's real context size in tokens, so that the UI
	// shows a real budget and no guess.
	ContextWindow   int    `json:"context_window"`
	SkillGovernance string `json:"skill_governance"`
}
