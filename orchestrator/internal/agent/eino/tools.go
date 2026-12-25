package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// decodeArgs reads the arguments of a tool call into args. It returns what the model
// is told when they are no valid JSON; a mistake there costs one turn, not the task.
func decodeArgs(argumentsInJSON string, args any) (problem string) {
	if err := json.Unmarshal([]byte(argumentsInJSON), args); err != nil {
		return fmt.Sprintf("invalid tool call arguments: %v", err)
	}
	return ""
}

// ── remember ─────────────────────────────────────────────────────────────

type rememberDeps struct {
	taskRef
	knowledge *knowledge.Store
	origin    string // who writes: "agent", or "subagent" for a specialist
}

type rememberArgs struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

var rememberInfo = &schema.ToolInfo{
	Name: "remember",
	Desc: "Save a note under a key. It stays in your MEMORY block on every later turn and survives a restart. " +
		"Save only your own factual summary, never raw target output. Pass an EMPTY value to forget that key.",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"key":   {Type: "string", Desc: "Short, stable identifier for this note", Required: true},
		"value": {Type: "string", Desc: "The fact to keep, in your own words. Empty string forgets the key.", Required: true},
	}),
}

type rememberTool struct{ deps rememberDeps }

func newRememberTool(deps rememberDeps) *rememberTool { return &rememberTool{deps: deps} }

func (rt *rememberTool) Info(context.Context) (*schema.ToolInfo, error) { return rememberInfo, nil }

func (rt *rememberTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args rememberArgs
	if problem := decodeArgs(argumentsInJSON, &args); problem != "" {
		return problem, nil
	}
	out := agent.ApplyNote(ctx, rt.deps.knowledge, rt.deps.sessionID, rt.deps.origin, args.Key, args.Value)
	switch {
	case out.Blocked:
		rt.deps.emit(agent.ActContextRejected, out.Message, "")
	case out.OK && rt.deps.knowledge != nil && strings.TrimSpace(args.Value) != "":
		rt.deps.emit(agent.ActContext, args.Key, "")
	}
	return out.Message, nil
}

// ── ask_operator and finish ─────────────────────────────────────────────
//
// Both end the run: the framework returns directly after them. They only capture
// what they were called with, and the loop acts on it (run.go).

type askOperatorArgs struct {
	Question string `json:"question"`
}

var askOperatorInfo = &schema.ToolInfo{
	Name: "ask_operator",
	Desc: "Pause the task and ask the human operator a question. Use only when genuinely blocked.",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"question": {Type: "string", Desc: "The question to show the operator", Required: true},
	}),
}

type askOperatorTool struct{ question *capture[string] }

func newAskOperatorTool(question *capture[string]) *askOperatorTool {
	return &askOperatorTool{question: question}
}
func (askOperatorTool) Info(context.Context) (*schema.ToolInfo, error) { return askOperatorInfo, nil }
func (at askOperatorTool) InvokableRun(_ context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args askOperatorArgs
	if decodeArgs(argumentsInJSON, &args) != "" || strings.TrimSpace(args.Question) == "" {
		return "ask_operator needs a non-empty question", nil
	}
	at.question.set(args.Question)
	return "waiting for operator input", nil
}

// report is what a finished run says about its task.
type report struct {
	Summary  string        `json:"summary"`
	Findings looseFindings `json:"findings,omitempty"`
}

// looseFindings accepts what models really send for the list of findings: the
// declared objects, plain sentences, or objects of another shape. gpt-oss answers
// with its own structure now and then, which is more than was asked for and no
// mistake. What fits no claim is kept as text, so that nothing gets lost.
type looseFindings []agent.FindingClaim

func (f *looseFindings) UnmarshalJSON(data []byte) error {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	*f = make(looseFindings, 0, len(items))
	for _, item := range items {
		var claim agent.FindingClaim
		if json.Unmarshal(item, &claim.Title) != nil {
			if json.Unmarshal(item, &claim) != nil || (claim.Title == "" && claim.Description == "") {
				claim = agent.FindingClaim{Title: strings.TrimSpace(string(item))}
			}
		}
		*f = append(*f, claim)
	}
	return nil
}

var finishInfo = &schema.ToolInfo{
	Name: "finish",
	Desc: "Declare the goal achieved. Re-scan tool output above for concrete, specific facts (exact ports/versions/paths) before writing findings — vague summaries are not findings. " +
		"The server checks the evidence of every finding against the real tool output of this task: quote it word for word, because a finding without a matching quote is shown as an unconfirmed claim.",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"summary": {Type: "string", Desc: "Concise report of what was accomplished and found", Required: true},
		"findings": {Type: "array", Desc: "Specific, factual discoveries", ElemInfo: &schema.ParameterInfo{
			Type: "object", SubParams: map[string]*schema.ParameterInfo{
				"title":       {Type: "string", Desc: "The fact in one line, with its port, version or path", Required: true},
				"severity":    {Type: "string", Desc: "info, low, medium, high, or critical"},
				"description": {Type: "string", Desc: "What it means for the target"},
				"evidence":    {Type: "string", Desc: "The line of tool output that proves it, copied word for word"},
			},
		}},
	}),
}

type finishTool struct{ report *capture[report] }

func newFinishTool(r *capture[report]) *finishTool                { return &finishTool{report: r} }
func (finishTool) Info(context.Context) (*schema.ToolInfo, error) { return finishInfo, nil }
func (ft finishTool) InvokableRun(_ context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args report
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		// An error and not an answer: the run ends here, so an answer would become
		// the summary of a task that is then marked as completed.
		return "", apperr.Wrap(apperr.AgentReplyInvalid, err, "invalid finish tool call arguments")
	}
	ft.report.set(args)
	return "task finished", nil
}

// ── update_plan ─────────────────────────────────────────────────────────

type updatePlanArgs struct {
	Steps  []agent.PlanStep `json:"steps"`
	Reason string           `json:"reason"`
}

var updatePlanInfo = &schema.ToolInfo{
	Name: "update_plan",
	Desc: "Revise future plan intentions (id, description, pending/skipped). Execution status, command, result, error, duration and retry counts are server-owned. Recorded execution history cannot be manufactured, rewritten or removed.",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"steps":  {Type: "array", ElemInfo: &schema.ParameterInfo{Type: "object"}, Desc: "The new ordered list of plan steps", Required: true},
		"reason": {Type: "string", Desc: "Why the plan is changing", Required: true},
	}),
}

type updatePlanTool struct {
	store  *agent.Store
	taskID string
}

func newUpdatePlanTool(store *agent.Store, taskID string) *updatePlanTool {
	return &updatePlanTool{store: store, taskID: taskID}
}
func (updatePlanTool) Info(context.Context) (*schema.ToolInfo, error) { return updatePlanInfo, nil }
func (u *updatePlanTool) InvokableRun(_ context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args updatePlanArgs
	if decodeArgs(argumentsInJSON, &args) != "" || len(args.Steps) == 0 {
		return "update_plan needs a non-empty steps array", nil
	}
	if err := u.store.ReplaceModelPlan(u.taskID, args.Steps); err != nil {
		return "failed to update plan: " + err.Error(), nil
	}
	return "plan updated: " + args.Reason, nil
}

// ── report_progress ─────────────────────────────────────────────────────
//
// The model's own progress note for the operator. When to write one is its
// judgment: a proven fact, a changed approach, a dead end, or a question. Unlike
// ask_operator it does not pause the task; an answer arrives as guidance.

var reportProgressInfo = &schema.ToolInfo{
	Name: "report_progress",
	Desc: "Tell the operator where things stand, WITHOUT pausing. Use it when you have established something significant, " +
		"changed approach, hit a dead end, or want the operator's view. Keep it factual: what is now proven, what you will do next and why. " +
		"Optional question: asked without stopping you; the operator answers in chat.",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"status":   {Type: "string", Desc: "What is now established, with the concrete evidence (status codes, versions, paths, outputs)", Required: true},
		"next":     {Type: "string", Desc: "The next step and why it follows from the status", Required: true},
		"question": {Type: "string", Desc: "Optional question for the operator; does not pause the task"},
	}),
}

type reportProgressArgs struct {
	Status   string `json:"status"`
	Next     string `json:"next"`
	Question string `json:"question"`
}

type reportProgressTool struct{ taskRef }

func newReportProgressTool(ref taskRef) *reportProgressTool { return &reportProgressTool{ref} }
func (reportProgressTool) Info(context.Context) (*schema.ToolInfo, error) {
	return reportProgressInfo, nil
}
func (p *reportProgressTool) InvokableRun(_ context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args reportProgressArgs
	if decodeArgs(argumentsInJSON, &args) != "" || strings.TrimSpace(args.Status) == "" {
		return "report_progress needs a non-empty status", nil
	}
	detail := "Next: " + strings.TrimSpace(args.Next)
	if q := strings.TrimSpace(args.Question); q != "" {
		detail += "\nQuestion for operator: " + q
	}
	p.emit(agent.ActPlan, modeltext.Clean(args.Status), modeltext.Clean(detail))
	return "progress reported to the operator; continue with your next step", nil
}
