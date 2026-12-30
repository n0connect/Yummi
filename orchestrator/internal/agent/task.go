// Package agent holds what an agentic task is and what outlives one run of it:
// its state and store, the approval gate, the evidence rule for findings, notes,
// the activity log and the supervision of commands and specialists. The loop that
// drives a task is package eino. Task state lives here, in Go structs, and never
// only inside the model's history.
package agent

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
)

// maxPendingOutputPreview caps the sanitized threat-hold output excerpt sent
// to the UI alongside PendingApprovalKind == ApprovalThreat.
const maxPendingOutputPreview = 1200

// TaskStatus is the lifecycle state of an agentic task.
type TaskStatus string

const (
	// StatusPlanning is the state of a task that is being created.
	StatusPlanning TaskStatus = "planning"
	// StatusPlanned means a plan exists and the task awaits operator start.
	StatusPlanned TaskStatus = "planned"
	// StatusRunning means the loop is active.
	StatusRunning TaskStatus = "running"
	// StatusAwaitingApproval means the loop waits for the operator's approval.
	StatusAwaitingApproval TaskStatus = "awaiting_approval"
	// StatusPaused means the loop stopped and waits for the operator: a question,
	// a used-up step budget, an approval nobody answered, or a restart.
	StatusPaused TaskStatus = "paused"
	// StatusCompleted means the model finished the task.
	StatusCompleted TaskStatus = "completed"
	// StatusFailed means an unrecoverable error ended the task.
	StatusFailed TaskStatus = "failed"
	// StatusStopped means the operator stopped the task.
	StatusStopped TaskStatus = "stopped"
	// StatusInterrupted is how an older release ended a task it found active after
	// a restart. Nothing writes it any more; stored tasks still carry it.
	StatusInterrupted TaskStatus = "interrupted"
)

// Terminal reports whether the status is final.
func (s TaskStatus) Terminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusStopped, StatusInterrupted:
		return true
	default:
		return false
	}
}

// validNext maps each status to its allowed successors.
var validNext = map[TaskStatus][]TaskStatus{
	StatusPlanning:         {StatusPlanned, StatusFailed, StatusStopped},
	StatusPlanned:          {StatusRunning, StatusStopped},
	StatusRunning:          {StatusAwaitingApproval, StatusPaused, StatusCompleted, StatusFailed, StatusStopped},
	StatusAwaitingApproval: {StatusRunning, StatusPaused, StatusStopped},
	StatusPaused:           {StatusRunning, StatusStopped},
}

// ValidTransition reports whether from → to is a legal lifecycle move.
func ValidTransition(from, to TaskStatus) bool {
	return slices.Contains(validNext[from], to)
}

// StepStatus is the lifecycle state of a single plan step.
type StepStatus string

const (
	StepPending StepStatus = "pending"
	StepRunning StepStatus = "running"
	StepDone    StepStatus = "done"
	StepFailed  StepStatus = "failed"
	StepSkipped StepStatus = "skipped"
)

// PlanStep is one step of the task plan, produced and updated by the model.
type PlanStep struct {
	ID          string        `json:"id"`
	Description string        `json:"description"`
	Status      StepStatus    `json:"status"`
	Result      string        `json:"result,omitempty"`
	Duration    time.Duration `json:"duration,omitempty"`
	RetryCount  int           `json:"retry_count,omitempty"`
	Error       string        `json:"error,omitempty"`
	// Command is what was run for this step. Tasks of older releases carry it.
	Command string `json:"command,omitempty"`
}

// PauseKind classifies why a task is in StatusPaused so callers never infer
// step-budget pauses by matching English prose prefixes.
const (
	PauseQuestion   = "question"
	PauseStepBudget = "step_budget"
	PauseApproval   = "approval" // nobody answered an approval in time
)

// Checkpoint is what a task needs to go on after a restart. Older releases stored
// more in it; those fields are ignored.
type Checkpoint struct {
	ResumeAfterRestart bool   `json:"resume_after_restart,omitempty"`
	PauseKind          string `json:"pause_kind,omitempty"`
	PauseID            string `json:"pause_id,omitempty"`
	// ResumableAs is the role of a specialist that paused and was closed with its
	// work unfinished. Only the task that delegated it can go on with it.
	ResumableAs string `json:"resumable_as,omitempty"`
	// Guidance is what the operator has told the running task so far. It stands in
	// front of every new conversation of the task: a limit the operator set must not
	// end with the conversation it was said in.
	Guidance []string `json:"guidance,omitempty"`
}

// Task is the persistent state of one agentic task.
type Task struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	// ParentTaskID is set when this task is a specialist's run, delegated by
	// another task. Empty for a top-level task. Lets the UI surface a sub-task's own
	// pending approval under the parent it was spawned from, instead of it
	// being invisible to the operator (it has its own task ID the chat/web UI
	// never otherwise learns about).
	ParentTaskID string     `json:"parent_task_id,omitempty"`
	Goal         string     `json:"goal"`
	Status       TaskStatus `json:"status"`
	Plan         []PlanStep `json:"plan,omitempty"`
	StepsUsed    int        `json:"steps_used"`
	StepBudget   int        `json:"step_budget"`
	Summary      string     `json:"summary,omitempty"`
	Findings     []string   `json:"findings,omitempty"`
	// FindingRecords holds the server's verdict on each finding (see findings.go).
	// Tasks of older releases may have fewer records than findings.
	FindingRecords []FindingRecord `json:"finding_records,omitempty"`
	Question       string          `json:"question,omitempty"` // set when paused via ask_operator or budget pause
	PauseKind      string          `json:"pause_kind,omitempty"`
	PauseID        string          `json:"pause_id,omitempty"`
	LastError      string          `json:"last_error,omitempty"`
	TokensUsed     int             `json:"tokens_used,omitempty"`

	Checkpoint Checkpoint `json:"checkpoint,omitempty"`

	// Pending* describe the command the task is blocked on while
	// awaiting_approval. They are ephemeral (not persisted) and exist so the
	// task.status ws event is self-sufficient for the UI's approve action.
	PendingProposalID       string   `json:"pending_proposal_id,omitempty"`
	PendingCommand          string   `json:"pending_command,omitempty"`
	PendingRisk             string   `json:"pending_risk,omitempty"`
	PendingApprovalKind     string   `json:"pending_approval_kind,omitempty"`
	PendingOutputPreview    string   `json:"pending_output_preview,omitempty"`
	PendingThreatRule       string   `json:"pending_threat_rule,omitempty"`
	PendingThreatRules      []string `json:"pending_threat_rules,omitempty"`
	PendingPreviewTruncated bool     `json:"pending_preview_truncated,omitempty"`
	PendingMCPTool          string   `json:"pending_mcp_tool,omitempty"`
	PendingMCPArgs          string   `json:"pending_mcp_args,omitempty"`

	// AutoApproveNonCritical is the operator's per-task override of
	// ask_permission mode: every command below high risk runs without asking.
	// High and critical commands, destructive ones and output that trips the
	// threat scan still wait, in both modes. It exists for the operator who has
	// seen enough of a long recon task to trust the pattern, and wants neither to
	// go on clicking nor to open the mode for every future task. Not persisted: it
	// ends with the process.
	AutoApproveNonCritical bool `json:"auto_approve_non_critical,omitempty"`

	// PendingGuidance holds what the operator wrote in the chat while the task was
	// running. The loop hands it to the model with the next tool result. The chat
	// handler appends here before it classifies the message at all, because the
	// classifier used to start a second task against the same target instead of
	// steering the running one. Not persisted.
	PendingGuidance []string `json:"-"`

	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}

// ShowApproval publishes the decision the task waits for. Transition takes it
// back when the task leaves awaiting_approval.
func (t *Task) ShowApproval(kind, label string, p conductor.Proposal, tool string, args map[string]any) {
	t.PendingProposalID, t.PendingCommand, t.PendingRisk = p.ID, label, p.RiskLevel
	t.PendingApprovalKind = kind
	t.SetPendingMCP(tool, args)
}

func (t *Task) clearApproval() {
	t.PendingProposalID, t.PendingCommand, t.PendingRisk = "", "", ""
	t.PendingApprovalKind = ""
	t.PendingOutputPreview = ""
	t.PendingThreatRule = ""
	t.PendingThreatRules = nil
	t.PendingPreviewTruncated = false
	t.SetPendingMCP("", nil)
}

// SetPendingOutputPreview stores a bounded, ANSI-stripped, visible preview of
// held output centered on the first matched threat rule, along with every
// matched rule ID and whether the output was truncated for display.
func (t *Task) SetPendingOutputPreview(raw string) {
	if raw == "" {
		t.PendingOutputPreview = ""
		t.PendingThreatRule = ""
		t.PendingThreatRules = nil
		t.PendingPreviewTruncated = false
		return
	}
	excerpt, rules, truncated := threatscan.PreviewAroundMatch(raw, threatscan.ScopeContext, maxPendingOutputPreview)
	t.PendingOutputPreview = modeltext.Visible(excerpt)
	t.PendingThreatRules = rules
	if len(rules) > 0 {
		t.PendingThreatRule = rules[0]
	} else {
		t.PendingThreatRule = ""
	}
	t.PendingPreviewTruncated = truncated
}

// SetPendingMCP publishes immutable structured arguments alongside the display
// label. Automated operator clients must validate these, never infer authority
// from a human-readable command. Serialization failure leaves no typed grant.
func (t *Task) SetPendingMCP(tool string, args map[string]any) {
	t.PendingMCPTool, t.PendingMCPArgs = "", ""
	if tool == "" {
		return
	}
	data, err := json.Marshal(args)
	if err != nil {
		return
	}
	t.PendingMCPTool, t.PendingMCPArgs = tool, string(data)
}
