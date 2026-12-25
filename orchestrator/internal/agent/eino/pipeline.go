package eino

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
)

// pipeline is the only way from a tool call of the model to the sandbox. Every call
// is validated, checked for repetition, approved, run, scanned for injected
// instructions and classified, whatever tool it came from. A task has one pipeline.
type pipeline struct {
	taskRef
	exec         agent.Execer
	mcpExec      agent.MCPExecer
	gate         *agent.Gate
	validator    *conductor.Validator // nil: nothing is refused, for tests
	approvalMode func() agent.ApprovalMode
	// approvalTimeout is how long to wait for the operator (0: the default).
	approvalTimeout time.Duration
	trace           *runTrace  // nil: nothing is recorded
	loop            *loopGuard // nil: repetition is allowed
}

// toolCall is what the model wants to run. A call of a cataloged tool carries the
// tool and its arguments, and command is how that call reads to a person.
type toolCall struct {
	command   string
	rationale string
	riskLevel string
	mcpTool   string
	mcpArgs   map[string]any
}

// run returns what the model reads as the tool's answer. A Go error ends the task:
// it was stopped, the operator did not answer, or the sandbox itself failed.
func (p *pipeline) run(ctx context.Context, call toolCall) (answer string, err error) {
	defer func() {
		if err == nil {
			answer += p.notices()
		}
	}()

	proposal, refusal := p.validate(call)
	if refusal != "" {
		return p.unproven(call.command, "COMMAND_BLOCKED: "+refusal), nil
	}
	if p.loop != nil {
		if msg := p.loop.check(proposal.Command); msg != "" {
			return p.unproven(proposal.Command, "ABNORMAL_PATTERN: "+msg), nil
		}
	}

	// The headline of the operator's live view is why the agent does something;
	// what it runs is the detail.
	headline := strings.TrimSpace(proposal.Rationale)
	if headline == "" {
		headline = "Command dispatched"
	}
	p.emit(agent.ActCommand, headline, proposal.Command)

	if p.needsApproval(proposal) {
		verdict, err := p.ask(ctx, approval{
			kind: agent.ApprovalCommand, label: proposal.Command,
			unanswered: agent.UnansweredApproval(proposal.Command), proposal: proposal, call: call,
		})
		if err != nil {
			return "", err
		}
		if !verdict.Approved {
			return p.unproven(proposal.Command, fmt.Sprintf(
				"APPROVAL_DENIED: %s — reason: %s. Propose an alternative or call finish.",
				proposal.Command, orElse(verdict.Reason, "no reason given"))), nil
		}
	}

	result, err := p.execute(ctx, call, proposal.Command)
	if apperr.CodeOf(err) == apperr.ExecutionWaitTimeout {
		// The model chose something that takes too long, such as a UDP sweep of a
		// thousand ports. That costs it one step and not the whole task.
		return p.failed(proposal.Command, fmt.Sprintf(
			"TOOL_TIMEOUT: %s\n%s ran too long and was not allowed to keep going. Narrow the scope (fewer ports/hosts, a "+
				"faster scan type) or move on to a different approach.", proposal.Command, err)), nil
	}
	if err != nil {
		return "", apperr.Wrap(apperr.SandboxToolFailed, err, "run %s", orElse(call.mcpTool, "command"))
	}
	return p.observe(ctx, call, proposal, result)
}

// validate runs the proposal through the conductor's validator. refusal is empty
// when the proposal may go on.
func (p *pipeline) validate(call toolCall) (proposal conductor.Proposal, refusal string) {
	proposal = conductor.Proposal{
		ID: uuid.NewString(), Command: call.command, Rationale: call.rationale, RiskLevel: call.riskLevel,
	}
	if p.validator == nil {
		return proposal, ""
	}
	if call.mcpTool != "" {
		return p.validator.ValidateToolCall(proposal, sandboxmcp.Strings(call.mcpArgs)), ""
	}
	checked := p.validator.ValidateChatResponse(conductor.ChatResponse{
		Intent: "suggest_command", Proposals: []conductor.Proposal{proposal},
	})
	if len(checked.Proposals) == 0 {
		return proposal, orElse(strings.Join(checked.Warnings, "; "), "command rejected by validator")
	}
	return checked.Proposals[0], ""
}

// needsApproval decides whether the operator has to agree first. A destructive
// command always waits. Otherwise the mode decides, and in ask_permission mode the
// operator can exempt one task from everything below high risk.
func (p *pipeline) needsApproval(proposal conductor.Proposal) bool {
	if proposal.ForceApprovalReason != "" {
		return true
	}
	if p.approvalMode() != agent.ModeAskPermission {
		return false
	}
	task, _ := p.state()
	return !task.AutoApproveNonCritical || conductor.IsHighSeverity(proposal.RiskLevel)
}

// execute runs the command that was validated, or the tool call it stands for.
func (p *pipeline) execute(ctx context.Context, call toolCall, command string) (agent.ToolResult, error) {
	ctx = execution.ContextWithRationale(ctx, call.rationale)
	if call.mcpTool == "" {
		return p.exec.Run(ctx, p.sessionID, command)
	}
	return p.mcpExec.RunMCPTool(ctx, p.sessionID, call.mcpTool, call.mcpArgs, command)
}

// observe turns the result into the model's observation. Scan and verdict see the
// whole output, before anything is cut.
func (p *pipeline) observe(ctx context.Context, call toolCall, proposal conductor.Proposal, result agent.ToolResult) (string, error) {
	result.Content = threatscan.StripANSI(result.Content)
	ended, reason := verify(result)
	if threatscan.Banner(result.Content) != "" {
		verdict, err := p.holdThreat(ctx, call, proposal)
		if err != nil {
			return "", err
		}
		if !verdict.Approved {
			return p.unproven(proposal.Command, fmt.Sprintf("TOOL_FAILED: %s\noutput blocked: %s", proposal.Command,
				orElse(verdict.Reason, "Operator discarded command output due to detected threat."))), nil
		}
		// An approval with a text replaces the output by the operator's redaction.
		result.Content = orElse(verdict.Reason, result.Content)
	}

	output := compressObservation(result.Content)
	if banner := threatscan.Banner(result.Content); banner != "" {
		output = banner + "\n\n" + output // released, and still marked as untrusted
	}
	switch ended {
	case outcomeBlocked:
		return p.unproven(proposal.Command, "COMMAND_BLOCKED: "+reason), nil
	case outcomeFailure:
		return p.failed(proposal.Command, fmt.Sprintf("TOOL_FAILED: %s\nreason: %s\n%s", proposal.Command, reason, output)), nil
	default:
		p.emit(agent.ActCommandDone, "Command result processed", output)
		p.trace.record(proposal.Command, output, evidenceProven)
		return output, nil
	}
}

// holdThreat keeps output that looks like an injected instruction away from the
// model until the operator has decided, in auto mode too.
func (p *pipeline) holdThreat(ctx context.Context, call toolCall, proposal conductor.Proposal) (agent.Verdict, error) {
	proposal.ID = uuid.NewString()
	return p.ask(ctx, approval{
		kind: agent.ApprovalThreat, label: "[THREAT_HOLD] " + proposal.Command,
		unanswered: "Threat scan approval timed out for command: " + proposal.Command,
		proposal:   proposal, call: call,
	})
}

// approval is one question to the operator.
type approval struct {
	kind       string
	label      string
	unanswered string // the task's question when nobody answers in time
	proposal   conductor.Proposal
	call       toolCall
}

// ask shows the question on the task and blocks until the operator decides. An
// error ends the run: the task was stopped, or nobody answered and it is paused.
func (p *pipeline) ask(ctx context.Context, a approval) (agent.Verdict, error) {
	answer := p.gate.Request(p.taskID, a.proposal.ID, a.label, a.proposal.RiskLevel)
	p.move(agent.StatusAwaitingApproval, func(t *agent.Task) {
		t.ShowApproval(a.kind, a.label, a.proposal, a.call.mcpTool, a.call.mcpArgs)
	})
	verdict, err := p.gate.Wait(ctx, p.taskID, answer, p.approvalTimeout)
	if errors.Is(err, agent.ErrApprovalTimeout) {
		p.move(agent.StatusPaused, func(t *agent.Task) { t.Question = a.unanswered })
	}
	if err != nil {
		return agent.Verdict{}, err
	}
	p.move(agent.StatusRunning, nil)
	return verdict, nil
}

// unproven records an answer that no tool gave: it cannot back a finding.
func (p *pipeline) unproven(command, answer string) string {
	p.trace.record(command, answer, evidenceNone)
	return answer
}

// failed records the output of a command that did not succeed.
func (p *pipeline) failed(command, answer string) string {
	p.trace.record(command, answer, evidenceFailed)
	return answer
}

// notices is what the model has to hear with its next observation: a budget that
// runs out, and what the operator wrote in the meantime.
func (p *pipeline) notices() string {
	var b strings.Builder
	if task, ok := p.state(); ok {
		b.WriteString(budgetNotice(task.StepBudget-task.StepsUsed, task.StepBudget))
	}
	if notes := p.guidance(); len(notes) > 0 {
		b.WriteString("\n\n[OPERATOR GUIDANCE — the operator sent this WHILE you were working. " +
			"Read it and adjust your next action accordingly]\n" + strings.Join(notes, "\n"))
	}
	return b.String()
}

func orElse(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
