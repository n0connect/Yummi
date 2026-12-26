package agent

import (
	"context"
	"sync"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
)

// NeedsApproval reports whether an operator click is required before running
// proposal under mode. A destructive floor (ForceApprovalReason) always waits.
// ModeAuto runs ordinary proposals without prompting; any other mode
// (fail-closed) waits unless autoApproveNonCritical exempts below-high risk.
func NeedsApproval(proposal conductor.Proposal, mode ApprovalMode, autoApproveNonCritical bool) bool {
	if proposal.ForceApprovalReason != "" {
		return true
	}
	if mode == ModeAuto {
		return false
	}
	return !autoApproveNonCritical || conductor.IsHighSeverity(proposal.RiskLevel)
}

// Verdict is the operator's decision on a gated command.
type Verdict struct {
	Approved bool
	Reason   string
}

// PendingApproval describes the command a task is currently blocked on.
type PendingApproval struct {
	TaskID     string `json:"task_id"`
	ProposalID string `json:"proposal_id"`
	Command    string `json:"command"`
	RiskLevel  string `json:"risk_level"`
	Version    int    `json:"version"` // incremented per Request; stale Resolves are rejected
	CreatedAt  int64  `json:"created_at"`
}

type pendingEntry struct {
	info PendingApproval
	ch   chan Verdict
}

// What an approval is about (Task.PendingApprovalKind).
const (
	ApprovalCommand = "command"
	ApprovalThreat  = "threat"
)

// UnansweredApproval is the question a task pauses with when nobody answered.
func UnansweredApproval(command string) string { return "Approval timed out for: " + command }

var (
	// ErrApprovalTimeout ends a wait that nobody answered in time.
	ErrApprovalTimeout = apperr.New(apperr.ApprovalUnanswered, "approval timed out")
	// ErrApprovalWithdrawn ends a wait whose request was dropped or replaced.
	ErrApprovalWithdrawn = apperr.New(apperr.ApprovalNotPending, "approval withdrawn")
)

// Gate blocks the task loop on commands that need approval until the operator
// resolves them. One pending approval per task (the loop is sequential).
//
// A request leaves pending only together with its verdict or with its channel
// closed, both under mu. So whoever waits for it always wakes up.
type Gate struct {
	mu      sync.Mutex
	pending map[string]pendingEntry // keyed by taskID
	version map[string]int          // monotonic version counter per taskID
}

// NewGate creates an empty approval gate.
func NewGate() *Gate {
	return &Gate{
		pending: make(map[string]pendingEntry),
		version: make(map[string]int),
	}
}

// Request registers a pending approval and returns the channel that Wait reads.
// A second Request for the same task withdraws the first (stale loop safety).
// Version is incremented on each Request so stale Resolve calls are rejected.
func (g *Gate) Request(taskID, proposalID, command, riskLevel string) <-chan Verdict {
	ch := make(chan Verdict, 1)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.withdraw(taskID)
	g.version[taskID]++
	ver := g.version[taskID]
	g.pending[taskID] = pendingEntry{
		info: PendingApproval{
			TaskID:     taskID,
			ProposalID: proposalID,
			Command:    command,
			RiskLevel:  riskLevel,
			Version:    ver,
			CreatedAt:  time.Now().Unix(),
		},
		ch: ch,
	}
	return ch
}

// Resolve delivers the operator's verdict to the waiting loop.
// Returns an error if the proposalID is stale (already replaced by a new Request).
func (g *Gate) Resolve(taskID, proposalID string, approved bool, reason string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.pending[taskID]
	if !ok || entry.info.ProposalID != proposalID {
		return apperr.New(apperr.ApprovalNotPending, "no pending approval for task %s proposal %s", taskID, proposalID)
	}
	delete(g.pending, taskID)
	entry.ch <- Verdict{Approved: approved, Reason: reason} // buffered: never blocks
	return nil
}

// Wait blocks until the operator answers the request that verdict belongs to,
// ctx ends, or timeout (0: DefaultApprovalTimeout) passes. A request that nobody
// waits for any more is withdrawn: a late answer is refused, not lost.
func (g *Gate) Wait(ctx context.Context, taskID string, verdict <-chan Verdict, timeout time.Duration) (Verdict, error) {
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout
	}
	expired := time.NewTimer(timeout)
	defer expired.Stop()

	select {
	case <-ctx.Done():
		g.abandon(taskID, verdict)
		return Verdict{}, ctx.Err()
	case <-expired.C:
		if g.abandon(taskID, verdict) {
			return Verdict{}, ErrApprovalTimeout
		}
		v, answered := <-verdict // answered or withdrawn in the last moment
		return decided(ctx, v, answered)
	case v, answered := <-verdict:
		return decided(ctx, v, answered)
	}
}

// decided lets a stop win over an approval that arrived at the same time.
func decided(ctx context.Context, v Verdict, answered bool) (Verdict, error) {
	if err := ctx.Err(); err != nil {
		return Verdict{}, err
	}
	if !answered {
		return Verdict{}, ErrApprovalWithdrawn
	}
	return v, nil
}

// Pending returns the approval a task is currently blocked on, if any.
func (g *Gate) Pending(taskID string) (PendingApproval, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.pending[taskID]
	return entry.info, ok
}

// Clear drops a pending approval without a verdict (task stopped) and ends the
// wait for it.
func (g *Gate) Clear(taskID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.withdraw(taskID)
}

// abandon withdraws the request that verdict belongs to. It reports false when
// that request has already been answered, dropped or replaced.
func (g *Gate) abandon(taskID string, verdict <-chan Verdict) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.pending[taskID]
	if !ok || entry.ch != verdict {
		return false
	}
	g.withdraw(taskID)
	return true
}

// withdraw removes a request and closes its channel. The caller holds mu.
func (g *Gate) withdraw(taskID string) {
	entry, ok := g.pending[taskID]
	if !ok {
		return
	}
	delete(g.pending, taskID)
	close(entry.ch)
}
