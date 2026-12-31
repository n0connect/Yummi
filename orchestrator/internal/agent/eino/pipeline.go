package eino

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/shared/ansi"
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
	knowledge       *knowledge.Store
	origin          string // "agent" or "subagent"
	// hold makes an approval end the conversation until it is answered, instead of
	// waiting inside the call. Nil for a specialist: the call of its parent waits.
	hold *hold
}

// toolCall is what the model wants to run. A call of a cataloged tool carries the
// tool and its arguments, and command is how that call reads to a person.
type toolCall struct {
	Command   string
	Rationale string
	RiskLevel string
	MCPTool   string
	MCPArgs   map[string]any
}

// run returns what the model reads as the tool's answer. A Go error ends the task:
// it was stopped, the operator did not answer, or the sandbox itself failed.
func (p *pipeline) run(ctx context.Context, call toolCall) (answer string, err error) {
	defer func() {
		if err == nil {
			answer += p.notices()
		}
	}()

	if a, verdict, ok := answered(ctx); ok {
		return p.goOn(ctx, a, verdict)
	}
	proposal, refusal := p.validate(call)
	if refusal != "" {
		return p.unproven(call.Command, "COMMAND_BLOCKED: "+refusal), nil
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
		a := approval{
			Kind: agent.ApprovalCommand, Label: proposal.Command,
			Unanswered: agent.UnansweredApproval(proposal.Command), Proposal: proposal, Call: call,
		}
		verdict, err := p.ask(ctx, a)
		if err != nil {
			return "", err
		}
		return p.goOn(ctx, a, verdict)
	}
	if proposal.ForceApprovalReason != "" {
		slog.Warn("destructive command runs without an approval", "task", p.taskID,
			"reason", proposal.ForceApprovalReason, "command", proposal.Command)
	}
	return p.perform(ctx, call, proposal)
}

// goOn continues a call with the operator's answer.
func (p *pipeline) goOn(ctx context.Context, a approval, verdict agent.Verdict) (string, error) {
	switch {
	case a.Kind == agent.ApprovalThreat:
		return p.release(a, verdict), nil
	case !verdict.Approved:
		return p.unproven(a.Proposal.Command, fmt.Sprintf(
			"APPROVAL_DENIED: %s — reason: %s. Propose an alternative or call finish.",
			a.Proposal.Command, orElse(verdict.Reason, "no reason given"))), nil
	default:
		return p.perform(ctx, a.Call, a.Proposal)
	}
}

// perform runs a call that nothing holds back any more.
func (p *pipeline) perform(ctx context.Context, call toolCall, proposal conductor.Proposal) (string, error) {
	result, err := p.execute(ctx, call, proposal.Command)
	if apperr.CodeOf(err) == apperr.ExecutionWaitTimeout {
		// The model chose something that takes too long, such as a UDP sweep of a
		// thousand ports. That costs it one step and not the whole task.
		return p.failed(proposal.Command, fmt.Sprintf(
			"TOOL_TIMEOUT: %s\n%s ran too long and was not allowed to keep going. Narrow the scope (fewer ports/hosts, a "+
				"faster scan type) or move on to a different approach.", proposal.Command, err)), nil
	}
	if err != nil {
		return "", apperr.Wrap(apperr.SandboxToolFailed, err, "run %s", orElse(call.MCPTool, "command"))
	}
	return p.observe(ctx, call, proposal, result)
}

// validate runs the proposal through the conductor's validator. refusal is empty
// when the proposal may go on.
func (p *pipeline) validate(call toolCall) (proposal conductor.Proposal, refusal string) {
	proposal = conductor.Proposal{
		ID: uuid.NewString(), Command: call.Command, Rationale: call.Rationale, RiskLevel: call.RiskLevel,
	}
	if p.validator == nil {
		return proposal, ""
	}
	if call.MCPTool != "" {
		return p.validator.ValidateToolCall(proposal, sandboxmcp.Strings(call.MCPArgs)), ""
	}
	checked := p.validator.ValidateChatResponse(conductor.ChatResponse{
		Intent: "suggest_command", Proposals: []conductor.Proposal{proposal},
	})
	if len(checked.Proposals) == 0 {
		return proposal, orElse(strings.Join(checked.Warnings, "; "), "command rejected by validator")
	}
	return checked.Proposals[0], ""
}

// needsApproval delegates to the shared approval rule in package agent.
func (p *pipeline) needsApproval(proposal conductor.Proposal) bool {
	task, _ := p.state()
	return agent.NeedsApproval(proposal, p.approvalMode(), task.AutoApproveNonCritical)
}

// execute runs the command that was validated, or the tool call it stands for.
func (p *pipeline) execute(ctx context.Context, call toolCall, command string) (agent.ToolResult, error) {
	ctx = execution.ContextWithRationale(ctx, call.Rationale)
	if call.MCPTool == "" {
		return p.exec.Run(ctx, p.sessionID, command)
	}
	return p.mcpExec.RunMCPTool(ctx, p.sessionID, call.MCPTool, call.MCPArgs, command)
}

// observe turns the result into the model's observation. Scan and verdict see the
// whole output, before anything is cut.
func (p *pipeline) observe(ctx context.Context, call toolCall, proposal conductor.Proposal, result agent.ToolResult) (string, error) {
	result.Content = ansi.Strip(result.Content)
	if threatscan.Banner(result.Content) == "" || p.approvalMode().Unattended() {
		return p.answer(proposal.Command, result, result.Content), nil
	}
	// Output that looks like an injected instruction stays away from the model until
	// the operator has decided. Where nobody is asked, answer marks it as untrusted.
	command := proposal.Command
	proposal.ID = uuid.NewString()
	a := approval{
		Kind: agent.ApprovalThreat, Label: "[THREAT_HOLD] " + command,
		Unanswered: "Threat scan approval timed out for command: " + command,
		Proposal:   proposal, Call: call, Result: result,
	}
	verdict, err := p.ask(ctx, a)
	if err != nil {
		return "", err
	}
	return p.release(a, verdict), nil
}

// release answers with held output, or with the operator's refusal to show it.
func (p *pipeline) release(a approval, verdict agent.Verdict) string {
	if !verdict.Approved {
		return p.unproven(a.Proposal.Command, fmt.Sprintf("TOOL_FAILED: %s\noutput blocked: %s", a.Proposal.Command,
			orElse(verdict.Reason, "Operator discarded command output due to detected threat.")))
	}
	// An approval with a text replaces the output by the operator's redaction.
	return p.answer(a.Proposal.Command, a.Result, orElse(verdict.Reason, a.Result.Content))
}

// answer classifies the result and shows content to the model.
func (p *pipeline) answer(command string, result agent.ToolResult, content string) string {
	if p.loop != nil {
		p.loop.recordResult(command, content)
	}
	ended, reason := verify(result)
	output := compressObservation(content)
	truncated := len(content) > len(output)
	if banner := threatscan.Banner(content); banner != "" {
		output = banner + "\n\n" + output // shown, and still marked as untrusted
	}
	switch ended {
	case outcomeBlocked:
		return p.unproven(command, "COMMAND_BLOCKED: "+reason)
	case outcomeFailure:
		idx := p.trace.recordRaw(command, output, content, evidenceFailed)
		msg := fmt.Sprintf("TOOL_FAILED: %s\nreason: %s\n%s", command, reason, output)
		if truncated && idx > 0 {
			msg += fmt.Sprintf("\n[output #%d truncated — %d bytes total saved; call read_output(index=%d, query=..., offset=..., limit=...) to inspect any part]", idx, len(content), idx)
		}
		return msg
	default:
		p.emit(agent.ActCommandDone, "Command result processed", output)
		idx := p.trace.recordRaw(command, output, content, evidenceProven)
		if p.knowledge != nil {
			p.knowledge.IngestToolOutput(context.Background(), p.sessionID, command, content, p.origin)
		}
		if truncated && idx > 0 {
			output += fmt.Sprintf("\n[output #%d truncated — %d bytes total saved; call read_output(index=%d, query=..., offset=..., limit=...) to inspect any part]", idx, len(content), idx)
		}
		return output
	}
}

// approval is one question to the operator, with all that the call needs to go on
// after the answer.
type approval struct {
	Kind       string
	Label      string
	Unanswered string // the task's question when nobody answers in time
	Proposal   conductor.Proposal
	Call       toolCall
	Result     agent.ToolResult // of the finished call whose output is held
}

// ask puts a to the operator. An error ends the conversation: it is held until the
// answer, the task was stopped, or nobody answered and the task is paused.
func (p *pipeline) ask(ctx context.Context, a approval) (agent.Verdict, error) {
	if p.hold != nil {
		return agent.Verdict{}, p.hold.interrupt(ctx, a)
	}
	return p.await(ctx, a)
}

// await shows the question on the task and blocks until the operator decides.
func (p *pipeline) await(ctx context.Context, a approval) (agent.Verdict, error) {
	answer := p.gate.Request(p.taskID, a.Proposal.ID, a.Label, a.Proposal.RiskLevel)
	p.move(agent.StatusAwaitingApproval, func(t *agent.Task) {
		t.ShowApproval(a.Kind, a.Label, a.Proposal, a.Call.MCPTool, a.Call.MCPArgs)
		if a.Kind == agent.ApprovalThreat {
			t.SetPendingOutputPreview(a.Result.Content)
		}
	})
	verdict, err := p.gate.Wait(ctx, p.taskID, answer, p.approvalTimeout)
	if errors.Is(err, agent.ErrApprovalTimeout) {
		p.move(agent.StatusPaused, func(t *agent.Task) {
			t.PauseKind = agent.PauseApproval
			t.Question = a.Unanswered
		})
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
