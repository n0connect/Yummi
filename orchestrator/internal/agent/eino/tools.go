package eino

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/eino-contrib/jsonschema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// ── remember ─────────────────────────────────────────────────────────────

type rememberDeps struct {
	taskRef
	knowledge *knowledge.Store
	origin    string // who writes: "agent", or "subagent" for a specialist
}

type rememberArgs struct {
	Key   string `json:"key" jsonschema_description:"Short, stable identifier for this note"`
	Value string `json:"value" jsonschema_description:"The fact to keep, in your own words. Empty string forgets the key."`
}

var rememberInfo = toolInfo[rememberArgs]("remember",
	"Save a note under a key. It stays in your MEMORY block on every later turn and survives a restart. "+
		"Save only your own factual summary, never raw target output. Pass an EMPTY value to forget that key.")

func newRememberTool(deps rememberDeps) tool.InvokableTool {
	return newTool(rememberInfo, func(ctx context.Context, args rememberArgs) (string, error) {
		out := agent.ApplyNote(ctx, deps.knowledge, deps.sessionID, deps.origin, args.Key, args.Value)
		switch {
		case out.Blocked:
			deps.emit(agent.ActContextRejected, out.Message, "")
		case out.OK && deps.knowledge != nil && strings.TrimSpace(args.Value) != "":
			deps.emit(agent.ActContext, args.Key, "")
		}
		return out.Message, nil
	})
}

// ── ask_operator and finish ─────────────────────────────────────────────
//
// Both end the run: the framework returns directly after them. They only capture
// what they were called with, and the loop acts on it (run.go).

type askOperatorArgs struct {
	Question string `json:"question" jsonschema_description:"The question to show the operator"`
}

var askOperatorInfo = toolInfo[askOperatorArgs]("ask_operator",
	"Pause the task and ask the human operator a question. Use only when genuinely blocked.")

func newAskOperatorTool(question *capture[string]) tool.InvokableTool {
	return newTool(askOperatorInfo, func(_ context.Context, args askOperatorArgs) (string, error) {
		if strings.TrimSpace(args.Question) == "" {
			return "ask_operator needs a non-empty question", nil
		}
		question.set(args.Question)
		return "waiting for operator input", nil
	})
}

// report is what a finished run says about its task.
type report struct {
	Summary  string        `json:"summary" jsonschema_description:"Concise report of what was accomplished and found"`
	Findings looseFindings `json:"findings,omitempty" jsonschema_description:"Specific, factual discoveries"`
}

// looseFindings accepts what models really send for the list of findings: the
// declared objects, plain sentences, or objects of another shape. gpt-oss answers
// with its own structure now and then, which is more than was asked for and no
// mistake. What fits no claim is kept as text, so that nothing gets lost.
type looseFindings []agent.FindingClaim

// JSONSchema declares the list that is asked for, not everything that is accepted.
func (looseFindings) JSONSchema() *jsonschema.Schema { return schemaOf[[]agent.FindingClaim]() }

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

var finishInfo = toolInfo[report]("finish",
	"Declare the goal achieved. Re-scan tool output above for concrete, specific facts (exact ports/versions/paths) before writing findings — vague summaries are not findings. "+
		"The server checks the evidence of every finding against the real tool output of this task: quote it word for word, because a finding without a matching quote is shown as an unconfirmed claim.")

func newFinishTool(captured *capture[report]) tool.InvokableTool {
	return newStrictTool(finishInfo, func(_ context.Context, rep report, err error) (string, error) {
		if err != nil {
			// An error and not an answer: the run ends here, so an answer would become
			// the summary of a task that is then marked as completed.
			return "", apperr.Wrap(apperr.AgentReplyInvalid, err, "invalid finish tool call arguments")
		}
		captured.set(rep)
		return "task finished", nil
	})
}

// ── update_plan ─────────────────────────────────────────────────────────

type updatePlanArgs struct {
	Steps  planIntentions `json:"steps" jsonschema_description:"The new ordered list of plan steps"`
	Reason string         `json:"reason" jsonschema_description:"Why the plan is changing"`
}

// planIntentions takes whole plan steps, so that the store sees and refuses a history
// that the model made up. It asks only for the part that is the model's.
type planIntentions []agent.PlanStep

func (planIntentions) JSONSchema() *jsonschema.Schema {
	return schemaOf[[]struct {
		ID          string `json:"id,omitempty"`
		Description string `json:"description,omitempty"`
		Status      string `json:"status,omitempty" jsonschema_description:"pending or skipped"`
	}]()
}

var updatePlanInfo = toolInfo[updatePlanArgs]("update_plan",
	"Revise future plan intentions (id, description, pending/skipped). Execution status, command, result, error, duration and retry counts are server-owned. Recorded execution history cannot be manufactured, rewritten or removed.")

func newUpdatePlanTool(store *agent.Store, taskID string) tool.InvokableTool {
	return newTool(updatePlanInfo, func(_ context.Context, args updatePlanArgs) (string, error) {
		if len(args.Steps) == 0 {
			return "update_plan needs a non-empty steps array", nil
		}
		if err := store.ReplaceModelPlan(taskID, args.Steps); err != nil {
			return "failed to update plan: " + err.Error(), nil
		}
		return "plan updated: " + args.Reason, nil
	})
}

// ── report_progress ─────────────────────────────────────────────────────
//
// The model's own progress note for the operator. When to write one is its
// judgment: a proven fact, a changed approach, a dead end, or a question. Unlike
// ask_operator it does not pause the task; an answer arrives as guidance.

type reportProgressArgs struct {
	Status   string `json:"status" jsonschema_description:"What is now established, with the concrete evidence (status codes, versions, paths, outputs)"`
	Next     string `json:"next" jsonschema_description:"The next step and why it follows from the status"`
	Question string `json:"question,omitempty" jsonschema_description:"Optional question for the operator; does not pause the task"`
}

var reportProgressInfo = toolInfo[reportProgressArgs]("report_progress",
	"Tell the operator where things stand, WITHOUT pausing. Use it when you have established something significant, "+
		"changed approach, hit a dead end, or want the operator's view. Keep it factual: what is now proven, what you will do next and why. "+
		"Optional question: asked without stopping you; the operator answers in chat.")

func newReportProgressTool(ref taskRef) tool.InvokableTool {
	return newTool(reportProgressInfo, func(_ context.Context, args reportProgressArgs) (string, error) {
		if strings.TrimSpace(args.Status) == "" {
			return "report_progress needs a non-empty status", nil
		}
		detail := "Next: " + strings.TrimSpace(args.Next)
		if q := strings.TrimSpace(args.Question); q != "" {
			detail += "\nQuestion for operator: " + q
		}
		ref.emit(agent.ActPlan, modeltext.Clean(args.Status), modeltext.Clean(detail))
		return "progress reported to the operator; continue with your next step", nil
	})
}
