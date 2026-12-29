// Package eino drives an agentic task: a native tool-calling loop on CloudWeGo's Eino
// ADK. Every tool call goes through one pipeline of validation, approval, execution
// and threat scan (pipeline.go), and every finish is checked before it counts.
package eino

import (
	"context"
	"sync"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
)

// Config is what a Runner is built from.
type Config struct {
	StepBudget   int
	ApprovalMode agent.ApprovalMode
	ModelBaseURL string // e.g. "http://localhost:11434/v1" or "https://openrouter.ai/api/v1"
	ModelName    string // e.g. "anthropic/claude-3.5-sonnet" or "gpt-oss:20b"
	ModelAPIKey  string // e.g. "sk-or-v1-..." or empty for local Ollama
	// ModelTimeout bounds every individual outbound call to the model — see
	// NewOllamaChatModel's doc comment for why this exists (its absence let a
	// single stalled model call hang a task's goroutine forever, found via
	// live long-form testing). <=0 falls back to a generous default.
	ModelTimeout time.Duration
	// ModelNumCtx is injected into every outbound call as Ollama's
	// options.num_ctx — see NewOllamaChatModel's doc comment. Should be the
	// same effective value conductor.NewEngineWithOverrides resolved for the
	// configured tier/override, so chat and agent agree on context size.
	// <=0 omits the field (server default, likely too small).
	ModelNumCtx int
	// ModelMaxTokens caps a single turn's completion size — see
	// resolveMaxTokens's doc comment for why this exists (a metered cloud
	// provider defaults to the model's absolute output ceiling when this is
	// unset and 402s if the key's remaining credit can't cover that worst
	// case, even though a real turn never needs anywhere near it). <=0 uses
	// resolveMaxTokens's own built-in default for a cloud target, uncapped
	// for a local one.
	ModelMaxTokens int
	// ModelThinking mirrors the resolved tier/override Thinking value the
	// conductor already applies to its own calls — see NewOllamaChatModel's
	// doc comment for why false maps to "medium" reasoning_effort here, not
	// a literal off (gpt-oss has no off switch, and the agent does
	// harder agentic work than the conductor's chat/intent classification).
	ModelThinking bool
	// PlanLLM answers the small questions around the loop: the parts of a goal, the
	// audit of a finish, a summary. Nil leaves them to plain code.
	PlanLLM agent.LLM
	// Persona is the identity and the principles of agent.yaml. An empty one falls
	// back to a single line of identity.
	Persona   agent.AgentPersona
	Knowledge *knowledge.Store
	// MCPExec runs the six cataloged pentest tools via the sandbox-resident
	// MCP server. nil disables those tools (main.go always wires a real one
	// today; kept optional so tests can omit it).
	MCPExec agent.MCPExecer
	// MCPList backs search_pentest_tools' discovery of the full sandbox-mcp
	// catalog (including tools beyond the six individually-typed ones). nil
	// disables search_pentest_tools/run_pentest_tool; main.go wires the same
	// *sandboxmcp.Client used for MCPExec's underlying calls here too.
	MCPList mcpLister

	// Retrieval selects prior memory folded into the task's Instruction once,
	// at Run() start. Nil disables memory injection. Typically
	// knowledge.NewStructuredRetrieval(Knowledge) / NewSemanticRetrieval.
	Retrieval knowledge.RetrievalStrategy
	// Skills is the declarative playbook registry folded into Instruction the
	// same way. Nil disables skill injection.
	Skills *skill.Registry
	// SubAgents are the specialists a task can hand a subtask to, by role. They have
	// none of their own: a handoff is one level deep.
	SubAgents map[string]*Runner
	// SubAgentHints maps a role name (same keys as SubAgents) to a short
	// routing-hint sentence, rendered
	// into the handoff tool's description alongside each role name.
	SubAgentHints map[string]string
	// Delegations bounds sub-agent concurrency and tracks addressable runs.
	// Required (together with a non-empty SubAgents) for the handoff tool to
	// be registered at all.
	Delegations *agent.DelegationCoordinator
	// ApprovalTimeout is how long a command waits for the operator before the
	// task pauses (default agent.DefaultApprovalTimeout).
	ApprovalTimeout time.Duration
	// SubAgentTimeout is the hard ceiling on one handoff sub-agent run
	// (default 10m).
	SubAgentTimeout time.Duration
	// SkillCurator, if set, is invoked asynchronously after a task finishes
	// successfully, to propose a candidate skill drafted from its trajectory.
	// Nil disables auto-skill-creation.
	SkillCurator func(ctx context.Context, traj skillcurator.Trajectory)
	// AllowedToolGroups optionally scopes which sandbox tool families this runner
	// receives ("shell", "scan", "browser", "terminal", "research", "catalog").
	// Empty grants all tool groups (used for the top-level generalist runner).
	AllowedToolGroups []string
}

// Runner drives tasks and answers the operator about them.
type Runner struct {
	store     *agent.Store
	validator *conductor.Validator
	exec      agent.Execer
	cfg       Config
	*control
}

// control is what the operator holds in hand. A runner and its specialists share one,
// so that an approval, a stop or a change of mode reaches whichever of them it is for.
type control struct {
	gate   *agent.Gate
	active *agent.ActiveRuns

	mu   sync.Mutex
	mode agent.ApprovalMode
}

var _ agent.TaskRunner = (*Runner)(nil)

// NewRunner wires a runner and takes its specialists under its control. A nil
// validator refuses nothing, for tests.
func NewRunner(store *agent.Store, validator *conductor.Validator, exec agent.Execer, cfg Config) *Runner {
	if cfg.StepBudget <= 0 {
		cfg.StepBudget = agent.DefaultStepBudget
	}
	if cfg.ApprovalMode == "" {
		cfg.ApprovalMode = agent.ModeAskPermission
	}
	if cfg.SubAgentTimeout <= 0 {
		cfg.SubAgentTimeout = agent.DefaultSubAgentTimeout
	}
	if len(cfg.SubAgents) > 0 && cfg.Delegations == nil {
		cfg.Delegations = agent.NewDelegationCoordinator(agent.DefaultConcurrentSubAgents)
	}
	shared := &control{gate: agent.NewGate(), active: agent.NewActiveRuns(), mode: cfg.ApprovalMode}
	for _, sub := range cfg.SubAgents {
		sub.control = shared
	}
	return &Runner{store: store, validator: validator, exec: exec, cfg: cfg, control: shared}
}

// CreateAndPlan creates a task that is ready to start. The loop plans while it acts,
// so there is no planning call of its own.
func (r *Runner) CreateAndPlan(_ context.Context, sessionID, goal string) (agent.Task, error) {
	return r.create(sessionID, goal, "")
}

func (r *Runner) create(sessionID, goal, parentTaskID string) (agent.Task, error) {
	task, err := r.store.CreateSubtask(sessionID, goal, r.cfg.StepBudget, parentTaskID)
	if err != nil {
		return agent.Task{}, err
	}
	if err := r.store.Transition(task.ID, agent.StatusPlanned, func(t *agent.Task) {
		// After a restart the store resumes only tasks that have a plan.
		t.Plan = []agent.PlanStep{{
			ID: "native-loop", Description: "Continue the native tool-calling workflow and verify prior side effects", Status: agent.StepPending,
		}}
	}); err != nil {
		return agent.Task{}, err
	}
	task, _ = r.store.Get(task.ID)
	return task, nil
}

// runSubtask runs one handed-over subtask of parent to its end. created hears the id of the new
// task before it starts. Even on error or non-completion (step budget exhaustion,
// timeout), the specialist task is returned as it ended, before it was closed, so the
// caller can transfer its command evidence and say why it stopped.
func (r *Runner) runSubtask(ctx context.Context, parent taskRef, target handoffTarget, created func(taskID string)) (agent.Task, error) {
	var (
		task agent.Task
		err  error
	)
	resuming := false
	if target.ResumeTaskID != "" {
		if existing, ok := r.store.Get(target.ResumeTaskID); ok && existing.SessionID == parent.sessionID && existing.ParentTaskID == parent.taskID {
			task = existing
			resuming = true
			// Grant a fresh follow-up slice of steps and move back to paused so
			// claim() treats this as a genuine continuation with prior history.
			extra := max(r.cfg.StepBudget, 10)
			r.store.Move(task.ID, agent.StatusPaused, func(t *agent.Task) {
				t.StepBudget = t.StepsUsed + extra
				t.PauseKind = ""
				t.Question = ""
			})
			task, _ = r.store.Get(task.ID)
		}
	}
	if !resuming {
		task, err = r.create(parent.sessionID, target.Goal, parent.taskID)
		if err != nil {
			return agent.Task{}, err
		}
	}
	created(task.ID)
	runErr := r.runBriefed(ctx, task.ID, specialistBrief(target))
	task, _ = r.store.Get(task.ID)
	// A specialist returning to its parent can never be resumed independently by
	// the UI; close any non-terminal state (such as StatusPaused from step budget
	// or ask_operator) so it does not leave a lingering question or decision card.
	if !task.Status.Terminal() {
		r.store.Move(task.ID, agent.StatusStopped, func(t *agent.Task) {
			t.Question = ""
		})
	}
	if runErr != nil {
		return task, runErr
	}
	if task.Status != agent.StatusCompleted {
		return task, apperr.New(apperr.TaskStateConflict, "the specialist ended %s: %s", task.Status, task.Question)
	}
	return task, nil
}

// Stop cancels a task's loop and marks it stopped.
func (r *Runner) Stop(taskID string) error { return r.active.Stop(r.store, r.gate, taskID) }

// Approve answers the pending approval of a task or of one of its specialists.
func (r *Runner) Approve(taskID, proposalID string, approved bool, reason string) error {
	return r.gate.Resolve(taskID, proposalID, approved, reason)
}

// ApprovalMode returns the mode in force.
func (c *control) ApprovalMode() agent.ApprovalMode {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mode
}

// SetApprovalMode changes the mode for every command from now on.
func (c *control) SetApprovalMode(mode agent.ApprovalMode) error {
	if mode != agent.ModeAskPermission && mode != agent.ModeAuto {
		return apperr.New(apperr.ApprovalModeInvalid, "invalid approval mode: %q", mode)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mode = mode
	return nil
}

// SetTaskAutoApprove sets one task's own AutoApproveNonCritical.
func (r *Runner) SetTaskAutoApprove(taskID string, enable bool) error {
	return r.store.Update(taskID, func(t *agent.Task) { t.AutoApproveNonCritical = enable })
}

// ResumeRecovered starts the tasks that a restart interrupted.
func (r *Runner) ResumeRecovered() (int, error) {
	started := 0
	for _, task := range r.store.Recoverable() {
		if err := r.Start(task.ID, "The orchestrator restarted. Reconstruct the workflow from the durable goal and plan; verify state before repeating side effects."); err != nil {
			return started, err
		}
		started++
	}
	return started, nil
}

// Roles returns the sorted specialist roles.
func (r *Runner) Roles() []string { return sortedRoles(r.cfg.SubAgents) }

// DelegationRuns lists the recent specialist runs.
func (r *Runner) DelegationRuns() []agent.DelegationRun { return r.cfg.Delegations.List() }

// InterruptDelegation cancels one specialist.
func (r *Runner) InterruptDelegation(id string) error { return r.cfg.Delegations.Interrupt(id) }

// Capabilities describes this engine to the operator.
func (r *Runner) Capabilities() agent.BackendCapabilities {
	retrieval := "disabled"
	if r.cfg.Retrieval != nil {
		retrieval = "configured"
	}
	skillCount := 0
	if r.cfg.Skills != nil {
		skillCount = len(r.cfg.Skills.All())
	}
	return agent.BackendCapabilities{
		Backend: "eino", ExecutionModel: "native_tool_loop", RecoveryModel: "reconstructive_checkpoint",
		Resumable: true, NativeToolCalling: true, ApprovalMode: r.ApprovalMode(),
		Roles: r.Roles(), MaxHandoffDepth: 1, MaxConcurrentSubAgents: agent.DefaultConcurrentSubAgents,
		MemoryEnabled: r.cfg.Knowledge != nil && r.cfg.Retrieval != nil, RetrievalModel: retrieval,
		SkillsEnabled: r.cfg.Skills != nil, SkillCount: skillCount,
		SkillGovernance: "versioned_threat_scanned_operator_approved",
		ContextWindow:   r.cfg.ModelNumCtx,
	}
}
