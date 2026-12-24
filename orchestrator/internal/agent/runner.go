package agent

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
)

// LLM is the minimal model interface the runner needs.
// *llm.Client satisfies it.
type LLM interface {
	Chat(ctx context.Context, system, user string) (string, error)
}

// Execer starts a supervisable command execution.
// A non-nil error from Start/Run is an infrastructure failure; a
// ToolResult.IsError=true means the command ran but failed and the agent loop
// should continue.
type Execer interface {
	// Start enqueues a command and returns a handle to supervise it.
	Start(ctx context.Context, sessionID, command string) (ExecHandle, error)
	// Run is a convenience helper: Start + a single bounded wait.
	Run(ctx context.Context, sessionID, command string) (ToolResult, error)
}

// MCPExecer starts a supervisable MCP tool-call execution — the
// structured-argument sibling of Execer for the cataloged pentest tools
// exposed by the sandbox-resident MCP server.
type MCPExecer interface {
	RunMCPTool(ctx context.Context, sessionID, tool string, args map[string]any, displayCommand string) (ToolResult, error)
}

// ExecHandle supervises one running command.
type ExecHandle interface {
	// Wait blocks up to soft; returns (result, true) when the command reaches a
	// terminal state, or (zero, false) if soft elapsed while it is still running.
	Wait(soft time.Duration) (ToolResult, bool)
	// EgressHold reports whether the command is currently held awaiting operator
	// egress approval (gateway Ask mode), and the target it's blocked on. This
	// lets the loop distinguish "command is slow" from "command is blocked on
	// the operator" after a non-done Wait, so it surfaces an accurate prompt
	// instead of a misleading "still running".
	EgressHold() (target string, held bool)
	// Cancel requests cancellation of the running command.
	Cancel()
}

// ApprovalMode controls when the agent pauses for operator approval. There are
// exactly two modes — no risk-based gating.
type ApprovalMode string

const (
	// ModeAskPermission gates EVERY command (regardless of content) on the operator.
	ModeAskPermission ApprovalMode = "ask_permission"
	// ModeAuto runs every command autonomously with no approval gate.
	ModeAuto ApprovalMode = "auto"
)

// Config tunes the runner.
type Config struct {
	StepBudget             int           // max loop iterations per task (default 15)
	ApprovalTimeout        time.Duration // how long to block on the gate (default 20m)
	TokenBudget            int           // rough token budget for memory compression (default 6000)
	SoftTimeout            time.Duration // per-Wait window before consulting the LLM (default 60s)
	SubAgentTimeout        time.Duration // hard ceiling on one HANDOFF sub-agent run (default 10m)
	MaxHandoffsPerStep     int           // max targets accepted in one HANDOFF fan-out (default 4)
	MaxConcurrentSubAgents int           // process-local global specialist concurrency (default 3)
	MaxConsecutiveFailures int           // back-to-back failures before REPEATED_FAILURE escalation (default 3)
	ApprovalMode           ApprovalMode  // ask_permission (default) or auto
	Persona                AgentPersona  // document-driven model persona (loaded from agent.yaml)
	Retry                  RetryConfig   // LLM retry backoff (zero → defaultRetryConfig)

	// Knowledge is the world-model store the loop records findings to and reads
	// memory from. Nil disables knowledge recording/retrieval (degraded mode).
	Knowledge *knowledge.Store
	// Retrieval selects prior memory injected into the step prompt. Nil disables
	// memory injection. Typically knowledge.NewStructuredRetrieval(Knowledge).
	Retrieval knowledge.RetrievalStrategy

	// Skills is the declarative playbook registry; relevant skills are injected
	// into the plan and step prompts. Nil disables skill injection. A sub-agent
	// is typically given a Subset scoped to its role.
	Skills *skill.Registry

	// SubAgents maps a role name to a specialized sub-agent the brain may hand
	// a focused subtask to via [HANDOFF]. The value is SubAgentRunner, not the
	// concrete *Runner, so a sub-agent can be built on EITHER agentic backend
	// — see SubAgentRunner's doc comment for why this matters. Empty/nil
	// disables delegation — and sub-agents themselves are built with an empty
	// map, capping handoff depth at exactly 1 (no recursion).
	SubAgents map[string]SubAgentRunner
	// SubAgentHints maps a role name (same keys as SubAgents) to the short,
	// one-sentence SubAgentDef.RoutingHint describing when to hand work to
	// that role. Purely presentational: rendered into the DELEGATION prompt
	// block alongside each role name so the model can pick a target without
	// guessing from the bare name. A role missing from this map (or an empty
	// hint) just renders as a bare name, same as before this field existed.
	SubAgentHints map[string]string
	// Delegations is normally created by NewRunner for a top-level runner. It
	// may be supplied to share one quota/lifecycle registry across runners.
	Delegations *DelegationCoordinator

	// SkillCurator, if set, is invoked asynchronously (never blocking the
	// graph) after a task finishes successfully, to propose a candidate skill
	// drafted from its trajectory. Nil disables auto-skill-creation. Fired
	// from both top-level and sub-agent task completions (finishNode is
	// shared by both).
	SkillCurator func(ctx context.Context, traj skillcurator.Trajectory)

	// MCPExec dispatches an [MCP_TOOL] action through the sandbox-resident
	// MCP server — the structured-argument sibling of the Execer the Runner
	// constructor takes for plain shell commands (RUN_COMMAND). Nil disables
	// MCP_TOOL entirely: toolNode falls back to treating any such action as
	// unsupported, and MCPCatalog below should also be left empty so the
	// model is never told about a capability that isn't wired up.
	MCPExec MCPExecer
	// LocalModel marks the model driving this Runner as local (no
	// YUMMI_EINO_MODEL_BASE_URL cloud override) — gates local-only prompt
	// simplifications, currently just ProtocolReference's extra MCP_TOOL
	// worked example (see its doc comment). false (the default, and every
	// cloud-overridden Runner) reproduces the exact pre-existing prompt.
	LocalModel bool
	// MCPCatalog is ONE compact, pre-rendered line of available tool names
	// (built once in main.go via sandboxmcp.Client.ListTools — never a live
	// per-step call), appended to the step system prompt when non-empty. See
	// StepSystemPrompt's doc comment for why this must stay compact: graph
	// re-renders its full system prompt every step with no conversation
	// history to amortize the cost against.
	MCPCatalog string
	// MCPSchemaHints maps a tool name to its comma-joined argument field
	// names (also built once in main.go, from the same ListTools call) — NOT
	// injected into the prompt at all. Consulted only when an [MCP_TOOL] call
	// actually fails (see node_tool.go), to turn a terse schema-validation
	// rejection into something the model can self-correct from on its next
	// attempt, without paying for a schema dump on every successful step.
	MCPSchemaHints map[string]string
}

// Runner drives agentic task loops. One goroutine per running task.
// Runner implements the Agent interface for single-agent use.
type Runner struct {
	store     *Store
	llm       LLM
	validator *conductor.Validator
	exec      Execer
	gate      *Gate
	cfg       Config

	mu     sync.Mutex
	active map[string]context.CancelFunc
}

// Static assertion: *Runner must keep satisfying SubAgentRunner. If a future
// change to either interface breaks this, the build fails here instead of at
// cmd/orchestrator/main.go's wiring (or worse, only at a live HANDOFF).
var _ SubAgentRunner = (*Runner)(nil)

// NewRunner wires the loop driver. validator may be nil (no scope filtering —
// tests only; production always passes the engine's validator).
func NewRunner(store *Store, llm LLM, validator *conductor.Validator, exec Execer, cfg Config) *Runner {
	if cfg.StepBudget <= 0 {
		cfg.StepBudget = 15
	}
	if cfg.ApprovalTimeout <= 0 {
		cfg.ApprovalTimeout = 20 * time.Minute
	}
	if cfg.TokenBudget <= 0 {
		cfg.TokenBudget = 6000
	}
	if cfg.SoftTimeout <= 0 {
		cfg.SoftTimeout = 60 * time.Second
	}
	if cfg.SubAgentTimeout <= 0 {
		cfg.SubAgentTimeout = 10 * time.Minute
	}
	if cfg.MaxHandoffsPerStep <= 0 {
		cfg.MaxHandoffsPerStep = 4
	}
	if cfg.MaxConcurrentSubAgents <= 0 {
		cfg.MaxConcurrentSubAgents = 3
	}
	if len(cfg.SubAgents) > 0 && cfg.Delegations == nil {
		cfg.Delegations = NewDelegationCoordinator(cfg.MaxConcurrentSubAgents)
	}
	if cfg.MaxConsecutiveFailures <= 0 {
		cfg.MaxConsecutiveFailures = 3
	}
	if cfg.ApprovalMode == "" {
		cfg.ApprovalMode = ModeAskPermission
	}
	if cfg.Retry.MaxAttempts <= 0 {
		cfg.Retry = defaultRetryConfig
	}
	return &Runner{
		store:     store,
		llm:       llm,
		validator: validator,
		exec:      exec,
		gate:      NewGate(),
		cfg:       cfg,
		active:    make(map[string]context.CancelFunc),
	}
}

// ── Agent interface ──────────────────────────────────────────────────────────

// Name returns the agent's stable identifier.
func (r *Runner) Name() string { return "yummi" }

// Handoffs returns the configured sub-agents as the delegation set, or nil when
// none are configured (single-agent use, and every sub-agent).
func (r *Runner) Handoffs() map[string]Agent {
	if len(r.cfg.SubAgents) == 0 {
		return nil
	}
	out := make(map[string]Agent, len(r.cfg.SubAgents))
	for role, sub := range r.cfg.SubAgents {
		out[role] = sub
	}
	return out
}

// Roles returns the sorted sub-agent role names available for delegation
// (empty for a plain runner). Used by the read API / TRACE view.
func (r *Runner) Roles() []string {
	hs := r.Handoffs()
	roles := make([]string, 0, len(hs))
	for k := range hs {
		roles = append(roles, k)
	}
	sort.Strings(roles)
	return roles
}

// SubResult is what a sub-agent returns to the orchestrator after a handoff.
type SubResult struct {
	Summary  string
	Findings []string
}

// SubAgentRunner is what a specialist sub-agent must offer to receive a
// HANDOFF: the full TaskRunner surface (so the delegating runner can resolve
// its gate, propagate an approval-mode change, and read its capabilities —
// node_handoff.go's Approve/SetApprovalMode fallbacks need exactly this) plus
// RunSubtask, the synchronous "run one focused subtask and return its
// result" entry point a handoff actually drives.
//
// Both backends already implement TaskRunner (cmd/orchestrator/main.go wires
// either one as the top-level agent.TaskRunner interchangeably) — RunSubtask
// is the one method Eino's EinoRunner previously lacked, which is why every
// sub-agent used to run on the graph engine regardless of which backend drove
// the top-level task: HANDOFF had nowhere else to dispatch to. With both
// backends satisfying this interface, cmd/orchestrator/main.go builds the
// sub-agent roster on the SAME backend as the top-level task, so a handoff
// never crosses from one engine's semantics into the other's.
//
// Recursion is capped at depth 1 the same way on either backend: a sub-agent
// is itself built with an empty SubAgents map, so its own handoff
// tool/action is never registered or accepted — nothing about this is
// backend-specific, it is the empty-SubAgents convention both engines share.
type SubAgentRunner interface {
	TaskRunner
	RunSubtask(ctx context.Context, sessionID, goal, parentTaskID string, created func(string)) (SubResult, error)
}

// RunSubtask creates, plans, and synchronously runs a focused subtask on this
// runner, returning the resulting task's summary and findings. created (if
// non-nil) is called with the new task's ID as soon as planning creates it —
// used to bind a DelegationCoordinator entry to its real child task before
// the run completes. graph.go's handoffNode and the Eino backend's handoff
// tool both delegate through this via the SubAgentRunner interface — see its
// doc comment. The sub-agent shares the caller's Store and Knowledge, so its
// findings/tactics join the one world model automatically.
func (r *Runner) RunSubtask(ctx context.Context, sessionID, goal, parentTaskID string, created func(string)) (SubResult, error) {
	return r.runSubtask(ctx, sessionID, goal, parentTaskID, created)
}

func (r *Runner) runSubtask(ctx context.Context, sessionID, goal, parentTaskID string, created func(string)) (SubResult, error) {
	// parentTaskID is threaded straight into task creation (persisted on the
	// Task row itself) rather than mutated on the shared Runner config — the
	// latter raced under concurrent handoffs from different parent tasks on
	// the same Runner, since Config.ParentTaskID was one field shared across
	// every call. It also nests this sub-run's plan/command/finding activity
	// under the orchestrator's handoff span in the TRACE view.
	task, err := r.createAndPlan(ctx, sessionID, goal, parentTaskID)
	if err != nil {
		return SubResult{}, err
	}
	if created != nil {
		created(task.ID)
	}
	if err := r.Run(ctx, &task); err != nil {
		return SubResult{}, err
	}
	t, _ := r.store.Get(task.ID)
	return SubResult{Summary: t.Summary, Findings: t.Findings}, nil
}

// DelegationRuns exposes the bounded specialist lifecycle history.
func (r *Runner) DelegationRuns() []DelegationRun {
	if r == nil {
		return []DelegationRun{}
	}
	r.mu.Lock()
	coordinator := r.cfg.Delegations
	r.mu.Unlock()
	return coordinator.List()
}

// InterruptDelegation cancels one addressable specialist without stopping its
// parent or sibling specialists.
func (r *Runner) InterruptDelegation(id string) error {
	if r == nil {
		return apperr.New(apperr.AgentUnavailable, "agent runner unavailable")
	}
	r.mu.Lock()
	coordinator := r.cfg.Delegations
	r.mu.Unlock()
	return coordinator.Interrupt(id)
}

func (r *Runner) Capabilities() BackendCapabilities {
	if r == nil {
		return BackendCapabilities{Backend: "graph", ExecutionModel: "graph_state_machine", RecoveryModel: "durable_graph_checkpoint"}
	}
	r.mu.Lock()
	cfg := r.cfg
	r.mu.Unlock()
	skillCount := 0
	if cfg.Skills != nil {
		skillCount = len(cfg.Skills.All())
	}
	retrieval := "disabled"
	if cfg.Retrieval != nil {
		retrieval = "configured"
	}
	return BackendCapabilities{
		Backend: "graph", ExecutionModel: "graph_state_machine", RecoveryModel: "durable_graph_checkpoint",
		Resumable: true, NativeToolCalling: false, ApprovalMode: cfg.ApprovalMode,
		Roles: r.Roles(), MaxHandoffDepth: 1, MaxConcurrentSubAgents: cfg.MaxConcurrentSubAgents,
		MemoryEnabled: cfg.Knowledge != nil && cfg.Retrieval != nil, RetrievalModel: retrieval,
		SkillsEnabled: cfg.Skills != nil, SkillCount: skillCount,
		SkillGovernance: "versioned_threat_scanned_operator_approved",
		// cfg.TokenBudget is resolvedNumCtx/2 (see main.go) — undo the halving
		// to report the model's real context window, not the compression
		// headroom threshold.
		ContextWindow: cfg.TokenBudget * 2,
	}
}

// Run executes a task synchronously, blocking until completion.
// The task must already be in StatusPlanned or StatusPaused.
func (r *Runner) Run(ctx context.Context, task *Task) error {
	t, ok := r.store.Get(task.ID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrTaskNotFound, task.ID)
	}
	if t.Status != StatusPlanned && t.Status != StatusPaused {
		return apperr.New(apperr.TaskStateConflict, "task %s is %s; expected planned or paused", task.ID, t.Status)
	}
	if err := r.store.Transition(task.ID, StatusRunning, func(t *Task) {
		t.Question = ""
		t.Checkpoint.ResumeAfterRestart = false
	}); err != nil {
		return err
	}
	s := r.buildState(task.ID)
	err := Execute(ctx, s, nodeStep)
	if err != nil && ctx.Err() != nil {
		r.store.Move(task.ID, StatusStopped, func(t *Task) { t.LastError = "planning was canceled" })
	}
	return err
}

// ── Public API ───────────────────────────────────────────────────────────────

// Gate exposes the approval gate for the API layer.
func (r *Runner) Gate() *Gate { return r.gate }

// CreateAndPlan creates a top-level task and runs the planning LLM call
// synchronously. Callers that want async planning wrap this in a goroutine.
func (r *Runner) CreateAndPlan(ctx context.Context, sessionID, goal string) (Task, error) {
	return r.createAndPlan(ctx, sessionID, goal, "")
}

// createAndPlan is the shared implementation behind CreateAndPlan (top-level
// task, parentTaskID "") and RunSubtask (sub-agent task, parentTaskID set).
func (r *Runner) createAndPlan(ctx context.Context, sessionID, goal, parentTaskID string) (Task, error) {
	if r.llm == nil {
		return Task{}, apperr.New(apperr.ModelNotConfigured, "LLM not configured")
	}
	task, err := r.store.CreateSubtask(sessionID, goal, r.cfg.StepBudget, parentTaskID)
	if err != nil {
		return Task{}, err
	}

	var skills string
	var selectedSkills []skill.Skill
	if r.cfg.Skills != nil {
		// The planner sees the full SKILLS index so it can plan around any
		// playbook. The goal's matched playbooks also contribute their reviewed
		// constraints (plan_step_limit), which is why Select still runs here.
		selectedSkills = r.cfg.Skills.Select(goal, nil, 3)
		skills = r.cfg.Skills.Index(goal, nil, skill.DefaultIndexBudget) + r.cfg.Skills.Render(selectedSkills)
	}
	system, user := BuildPlanPrompt(r.cfg.Persona, skills, goal)
	raw, err := r.llm.Chat(ctx, system, user)
	if err == nil {
		if _, perr := ParsePlan(raw); perr != nil {
			// One retry with a format reminder.
			raw, err = r.llm.Chat(ctx, system, user+
				"\n\nIMPORTANT: Your previous response was not valid JSON. Reply ONLY with the JSON object.")
		}
	}
	if err != nil {
		r.store.Fail(task.ID, err)
		return Task{}, apperr.Wrap(apperr.PlanningFailed, err, "plan LLM call")
	}
	steps, perr := ParsePlan(raw)
	if perr != nil {
		r.store.Fail(task.ID, perr)
		return Task{}, perr
	}
	// Deterministic under-decomposition guard: when the operator's goal
	// explicitly enumerates N parts ("1) ... 2) ... 3) ...") but the model
	// produced fewer steps than that, it collapsed multiple requested parts
	// into one — the exact failure that makes "give it two tasks and it does
	// one" happen, and it happens at PLANNING time, before the per-step
	// ledger can help. Re-asking the model was proven insufficient (it
	// re-collapsed a 3-part goal to 1 step even when explicitly told one step
	// per part), so decompose deterministically from the operator's own
	// enumeration markers instead — no model judgment involved. Only fires on
	// explicitly enumerated goals; a single free-form instruction is never
	// touched (SplitEnumeratedParts returns nil).
	enumParts := SplitEnumeratedParts(goal)
	if len(enumParts) < 2 && LikelyMultiPart(goal) {
		// No explicit "1) ... 2) ..." markers — this is the common case in
		// real operator phrasing ("scan X and also check Y", "X'i tara ve
		// Y'yi kontrol et"), which the marker regex above cannot see at all.
		// A narrow, separately-scoped audit call catches the same
		// under-decomposition failure for natural-language multi-part goals
		// instead of leaving them with zero protection. Gated by
		// LikelyMultiPart so this extra round-trip is only spent when the
		// goal actually contains coordinating language — most real goals are
		// single-intent and must not pay for an audit call that can only
		// ever come back negative. Best-effort: nil on any failure, so a
		// single-intent goal (or an LLM hiccup) never adds spurious steps.
		if audited := AuditGoalParts(ctx, r.llm, goal); len(audited) >= 2 {
			enumParts = audited
		}
	}
	if len(enumParts) > len(steps) {
		synthesized := make([]PlanStep, len(enumParts))
		for i, part := range enumParts {
			synthesized[i] = PlanStep{ID: fmt.Sprintf("s%d", i+1), Description: part, Status: StepPending}
		}
		steps = synthesized
		r.store.RecordActivity(ActivityEvent{
			SessionID: task.SessionID, TaskID: task.ID, ParentTaskID: parentTaskID,
			Kind: ActPlan, Summary: fmt.Sprintf("decomposed %d enumerated parts (model gave fewer)", len(enumParts)),
		})
	}
	if limit := selectedPlanStepLimit(selectedSkills); limit > 0 {
		// A single-technique skill's step cap (e.g. largest-files' plan_step_limit:1)
		// is meant to keep ONE focused technique from ballooning — it must not
		// clamp an operator's EXPLICIT multi-part enumeration down below the
		// number of parts they asked for. Found live: "1) find largest files
		// 2) count CPUs 3) list users" selected the largest-files skill, whose
		// limit of 1 silently truncated the correctly-decomposed 3-step plan
		// back to 1, re-hiding parts 2 and 3. The enumeration count is a hard
		// floor the skill cap cannot cut beneath.
		if len(enumParts) > limit {
			limit = len(enumParts)
		}
		if len(steps) > limit {
			steps = steps[:limit]
		}
	}
	// See agent.ScaledStepBudget's own doc comment for the formula and the
	// live evidence behind it — shared with the eino backend so a scaling
	// change only needs to happen once. Folded into the same Transition call
	// below so stepNode's task.StepBudget is correct from the very first
	// real step, not just from the second onward.
	effectiveStepBudget := ScaledStepBudget(r.cfg.StepBudget, len(enumParts))
	if err := r.store.Transition(task.ID, StatusPlanned, func(t *Task) {
		t.Plan = steps
		t.StepBudget = effectiveStepBudget
	}); err != nil {
		return Task{}, err
	}
	task, _ = r.store.Get(task.ID)
	r.store.RecordActivity(ActivityEvent{
		SessionID: task.SessionID, TaskID: task.ID, ParentTaskID: task.ParentTaskID,
		Kind: ActPlan, Summary: fmt.Sprintf("%d steps planned", len(steps)),
	})
	return task, nil
}

func selectedPlanStepLimit(selected []skill.Skill) int {
	limit := 0
	for _, selectedSkill := range selected {
		if selectedSkill.PlanStepLimit > 0 && (limit == 0 || selectedSkill.PlanStepLimit < limit) {
			limit = selectedSkill.PlanStepLimit
		}
	}
	return limit
}

// Start launches the step loop for a planned or paused task asynchronously.
// operatorMessage is optional operator input for a task paused via
// [ASK_OPERATOR] — see loop's checkpoint handling for why this is the only
// way that answer can reach the model (resuming into the "ask" node itself
// would just re-pause immediately, discarding it).
func (r *Runner) Start(taskID string, operatorMessage string) error {
	task, ok := r.store.Get(taskID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	if task.Status != StatusPlanned && task.Status != StatusPaused {
		return apperr.New(apperr.TaskStateConflict, "task %s is %s; can only start planned or paused tasks", taskID, task.Status)
	}
	if err := r.store.Transition(taskID, StatusRunning, func(t *Task) {
		t.Question = ""
		t.Checkpoint.ResumeAfterRestart = false
	}); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.active[taskID] = cancel
	r.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			r.mu.Lock()
			delete(r.active, taskID)
			r.mu.Unlock()
		}()
		r.loop(ctx, taskID, operatorMessage)
	}()
	return nil
}

// Stop cancels a task's loop and marks it stopped.
func (r *Runner) Stop(taskID string) error {
	r.mu.Lock()
	cancel := r.active[taskID]
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	r.gate.Clear(taskID)
	task, ok := r.store.Get(taskID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	if task.Status.Terminal() {
		return nil
	}
	return r.store.Transition(taskID, StatusStopped, nil)
}

// Approve resolves the pending gate verdict for a task. Every sub-agent runs
// its own task loop against its own private *Gate (see Config.SubAgents), so
// a delegated sub-task's pending approval never lives on the top-level
// runner's gate. We first try our own gate (the common case — the
// orchestrator's own task), then fall back to each configured sub-agent's
// gate (handoff depth is capped at 1, so this set is small and bounded — an
// explicit, known list of owners, not a guess). Task state itself
// (PendingCommand/PendingRisk) is already visible regardless of which gate
// holds it, since runners share one Store; only verdict delivery was
// previously unreachable for sub-agent tasks.
func (r *Runner) Approve(taskID, proposalID string, approved bool, reason string) error {
	if err := r.gate.Resolve(taskID, proposalID, approved, reason); err == nil {
		return nil
	}
	for _, sub := range r.cfg.SubAgents {
		if err := sub.Gate().Resolve(taskID, proposalID, approved, reason); err == nil {
			return nil
		}
	}
	return apperr.New(apperr.ApprovalNotPending, "no pending approval for task %s proposal %s", taskID, proposalID)
}

// ApprovalMode returns the mode new task states are built with.
func (r *Runner) ApprovalMode() ApprovalMode {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg.ApprovalMode
}

// SetApprovalMode changes the mode applied to tasks started from this point
// on; tasks already mid-loop keep the mode they were built with (cfg is
// copied by value into GraphState in buildState). Also propagates to every
// configured sub-agent Runner (handoff depth is capped at 1, so recursion
// terminates immediately — a sub-agent's own SubAgents map is always empty).
// Without this, sub-agents were built with an independent Config that always
// defaulted to ask_permission and had no way to be switched at all: the
// operator-facing mode toggle silently didn't apply to delegated work, and
// GET /api/v1/agent/mode (which only reads the top-level runner) could
// misreport the true state of sub-agent gating.
func (r *Runner) SetApprovalMode(mode ApprovalMode) error {
	if mode != ModeAskPermission && mode != ModeAuto {
		return apperr.New(apperr.ApprovalModeInvalid, "invalid approval mode: %q", mode)
	}
	r.mu.Lock()
	r.cfg.ApprovalMode = mode
	subAgents := r.cfg.SubAgents
	r.mu.Unlock()
	var failures []error
	for _, sub := range subAgents {
		failures = append(failures, sub.SetApprovalMode(mode))
	}
	return errors.Join(failures...) // nil when every specialist follows
}

// SetTaskAutoApprove flips one task's AutoApproveNonCritical override. A
// single store.Update call is enough regardless of whether taskID names a
// top-level task or a sub-agent's — every Runner in this hierarchy (top-level
// and every sub-agent) shares the SAME *Store instance (wired identically in
// cmd/orchestrator/main.go), unlike gate.Resolve, which is per-Runner and so
// Approve above must fan out to every sub-agent's own gate to find the right
// one.
func (r *Runner) SetTaskAutoApprove(taskID string, enable bool) error {
	return r.store.Update(taskID, func(t *Task) { t.AutoApproveNonCritical = enable })
}

// ResumeRecovered starts top-level tasks that Store startup converted to a
// safe step checkpoint. Interrupted sub-agent tasks are not started
// independently; their parent reconciles the handoff to avoid duplicates.
func (r *Runner) ResumeRecovered() (int, error) {
	if r == nil {
		return 0, nil
	}
	started := 0
	for _, task := range r.store.Recoverable() {
		if err := r.Start(task.ID, "The orchestrator restarted. Continue from the durable checkpoint; verify state and do not repeat side effects unless necessary."); err != nil {
			return started, err
		}
		started++
	}
	return started, nil
}

// ── Internal ─────────────────────────────────────────────────────────────────

// buildState constructs GraphState for a task, restoring from checkpoint if one exists.
func (r *Runner) buildState(taskID string) *GraphState {
	task, _ := r.store.Get(taskID)
	r.mu.Lock()
	cfg := r.cfg
	r.mu.Unlock()
	s := &GraphState{
		taskID:                 taskID,
		store:                  r.store,
		llm:                    r.llm,
		validator:              r.validator,
		exec:                   r.exec,
		gate:                   r.gate,
		cfg:                    cfg,
		parentTaskID:           task.ParentTaskID,
		autoFinishTerminalPlan: true,
		memCtx:                 MemoryContext{TokenBudget: cfg.TokenBudget},
	}
	// Restore from checkpoint on crash-recovery resume.
	if task.Checkpoint.CurrentNode != "" {
		s.retryCtx = task.Checkpoint.RetryCtx
		s.memCtx.TokensUsed = task.Checkpoint.TokensUsed
		s.memCtx.Summary = task.Checkpoint.Summary
		s.memCtx.Observations = append([]string(nil), task.Checkpoint.MemoryObservations...)
		s.lastObs = task.Checkpoint.LastObservation
		s.recentCmds = append([]string(nil), task.Checkpoint.RecentCommands...)
		s.executedCmds = append([]string(nil), task.Checkpoint.ExecutedCommands...)
		s.consecutiveFailures = task.Checkpoint.ConsecutiveFailures
	}
	return s
}

// loop is the goroutine entry point for async task execution via Start().
// operatorMessage, if non-empty, is injected as the next observation before
// the loop resumes — see the "ask" special-case below for why.
func (r *Runner) loop(ctx context.Context, taskID string, operatorMessage string) {
	s := r.buildState(taskID)

	// Resume from checkpoint if available; otherwise start at the step node.
	// "ask" is a terminal node (no outgoing edges in graphEdges) — resuming
	// INTO it would just re-run askNode, which immediately re-pauses with
	// nothing new to show the operator. A task can only ever be resumed FROM
	// a paused ask_operator state via this path, so always fall back to the
	// normal step node instead, carrying forward whatever operator guidance
	// was given.
	startNode := nodeStep
	task, _ := r.store.Get(taskID)
	if task.Checkpoint.CurrentNode != "" && task.Checkpoint.CurrentNode != nodeAsk {
		startNode = task.Checkpoint.CurrentNode
	}
	if msg := strings.TrimSpace(operatorMessage); msg != "" {
		answer := Wrap("OPERATOR_ANSWER", msg)
		if s.lastObs != "" {
			s.lastObs += "\n\n" + answer
		} else {
			s.lastObs = answer
		}
	}

	if err := Execute(ctx, s, startNode); err != nil {
		if ctx.Err() != nil {
			return // stopped by operator; Stop() handles the status transition
		}
		r.store.Fail(taskID, err)
	}
}
