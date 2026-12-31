package eino

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
)

const (
	// maxNudges is how often a run is sent back because its finish came too early.
	// Every finish is audited, not only the first: some new activity does not mean
	// that the missing parts were covered.
	maxNudges = 3
	// maxToolCallRetries is how often a garbled tool call restarts the conversation.
	maxToolCallRetries = 1
)

// claim is a task that was set running, with what the run needs to know of its past.
type claim struct {
	task    agent.Task // as it was before
	answer  string
	resumed bool
	granted int // steps the operator added after a budget pause
	// handover is what the delegating agent told a specialist on top of its goal.
	handover string
}

// Start launches a planned or paused task. It is claimed before Start returns, so a
// second start is refused instead of disturbing the first.
func (r *Runner) Start(taskID, operatorMessage string) error {
	c, err := r.claim(taskID, operatorMessage)
	if err != nil || c == nil {
		return err
	}
	go func() { _ = r.drive(context.Background(), *c) }() // drive has reported the error
	return nil
}

// Run is Start for a caller that waits for the task to end or pause.
func (r *Runner) Run(ctx context.Context, taskID string) error {
	return r.runBriefed(ctx, taskID, "")
}

// runBriefed is Run with a handover that stands in every opening message.
func (r *Runner) runBriefed(ctx context.Context, taskID, handover string) error {
	c, err := r.claim(taskID, "")
	if err != nil || c == nil {
		return err
	}
	c.handover = handover
	return r.drive(ctx, *c)
}

// claim sets the task running. It returns nil when the operator's answer ended it.
func (r *Runner) claim(taskID, answer string) (*claim, error) {
	task, ok := r.store.Get(taskID)
	if !ok {
		return nil, fmt.Errorf("%w: %s", agent.ErrTaskNotFound, taskID)
	}
	c := &claim{task: task, answer: answer, resumed: task.Status == agent.StatusPaused}
	if !c.resumed && task.Status != agent.StatusPlanned {
		return nil, apperr.New(apperr.TaskStateConflict, "task %s is %s; can only start planned or paused tasks", taskID, task.Status)
	}
	if c.resumed && task.PauseKind == agent.PauseStepBudget {
		extra, stop := parseBudgetAnswer(answer)
		if stop {
			return nil, r.store.Transition(taskID, agent.StatusStopped, func(t *agent.Task) {
				t.Summary = "Stopped by operator at the step budget. " + task.Question
			})
		}
		c.granted = extra
	}
	return c, r.store.Transition(taskID, agent.StatusRunning, func(t *agent.Task) {
		t.Question = ""
		t.PauseKind = ""
		// It said how to start this run; a later pause waits for the operator.
		t.Checkpoint.ResumeAfterRestart = false
	})
}

// drive runs a claimed task. An error has failed the task when it returns.
func (r *Runner) drive(ctx context.Context, c claim) error {
	ctx, end := r.active.Begin(ctx, r.store, c.task.ID)
	defer end()
	run, opening, err := r.prepare(ctx, c)
	if err == nil {
		err = run.loop(ctx, opening)
	}
	if err != nil {
		r.store.Fail(c.task.ID, err)
	}
	return err
}

// run is one run of a task, from its start or resume until it ends or pauses.
type run struct {
	taskRef
	parentTaskID string
	cfg          *Config
	goal         string
	parts        []string // empty for a goal that asks for one thing
	budget       int
	brief        string // stands in front of every opening message
	// newAgent builds the agent for one attempt that may take steps steps.
	newAgent func(ctx context.Context, steps int) (*adk.Runner, error)

	trace    *runTrace
	pipe     *pipeline
	held     *heldCall // the approval that the first conversation still waits for
	finish   capture[report]
	question capture[string]

	nudges, retries, compactions int
}

func (r *Runner) prepare(ctx context.Context, c claim) (*run, string, error) {
	task := c.task
	x := &run{
		taskRef:      taskRef{store: r.store, sessionID: task.SessionID, taskID: task.ID},
		parentTaskID: task.ParentTaskID,
		cfg:          &r.cfg, goal: task.Goal, trace: &runTrace{},
		parts: goalParts(ctx, r.cfg.PlanLLM, task.Goal),
	}
	x.budget = task.StepBudget
	if !c.resumed || x.budget <= 0 {
		// Once: counting the parts again must not give a paused task new steps.
		x.budget = max(x.budget, scaledStepBudget(r.cfg.StepBudget, len(x.parts)))
	}
	if c.granted > 0 {
		x.budget = grantBudget(task.StepBudget, c.granted)
	}
	if x.budget != task.StepBudget {
		r.store.Amend(task.ID, func(t *agent.Task) { t.StepBudget = x.budget })
	}

	x.brief = r.taskBrief(ctx, x.taskRef, x.goal, x.parts)
	if c.handover != "" {
		x.brief += "\n" + c.handover
	}
	opening := x.goal
	if c.resumed {
		answer, calls := answerOrDefault(c.answer), priorCalls(r.store, task.ID)
		x.trace.seed(calls)
		x.brief += "\n" + resumeBrief(task.Question, answer, calls)
		opening = resumeMessage(x.goal, task.Question, answer)
		if note := standingAnswer(task, c.answer); note != "" && !task.Checkpoint.ResumeAfterRestart {
			keep := func(t *agent.Task) { t.Checkpoint.Guidance = append(t.Checkpoint.Guidance, note) }
			if x.remaining() <= 0 {
				// The run pauses for its budget first; the answer waits for the next one.
				keep = func(t *agent.Task) { t.PendingGuidance = append(t.PendingGuidance, note) }
			}
			if err := r.store.Update(task.ID, keep); err != nil {
				return nil, "", err
			}
		}
	}

	chatModel, err := NewOllamaChatModel(ctx, r.cfg.ModelBaseURL, r.cfg.ModelName, r.cfg.ModelAPIKey,
		r.cfg.ModelTimeout, r.cfg.ModelNumCtx, r.cfg.ModelMaxTokens, r.cfg.ModelThinking)
	if err != nil {
		return nil, "", err
	}
	tools, ends := r.tools(x), map[string]bool{finishInfo.Name: true}
	unattended := x.unattended() // reads the pipeline that r.tools has built
	if !unattended {
		// Only a tool that exists may end the conversation: a call of a missing one
		// would end it too, without a question and without a result.
		tools = append(tools, newAskOperatorTool(&x.question))
		ends[askOperatorInfo.Name] = true
	}
	if task.Checkpoint.ResumeAfterRestart {
		x.held = x.heldBefore(ctx)
	}
	config := adk.ChatModelAgentConfig{
		Name:        "yummi",
		Description: "an autonomous penetration-testing operator assistant",
		Instruction: r.instruction(x.goal, unattended),
		Model:       chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: tools,
				// The gate holds one approval per task, so its calls must not overlap.
				ExecuteSequentially: true,
				UnknownToolsHandler: unknownToolHandler,
				ToolCallMiddlewares: x.pipe.hold.middleware(),
			},
			ReturnDirectly: ends,
		},
	}
	compactor, err := newCompactor(ctx, x, chatModel)
	if err != nil {
		return nil, "", apperr.Wrap(apperr.ModelRequestInvalid, err, "eino: construct the summarizer")
	}
	if compactor != nil {
		config.Handlers = append(config.Handlers, compactor)
	}
	x.newAgent = func(ctx context.Context, steps int) (*adk.Runner, error) {
		limited := config
		limited.MaxIterations = steps
		loop, err := adk.NewChatModelAgent(ctx, &limited)
		if err != nil {
			return nil, apperr.Wrap(apperr.ModelRequestInvalid, err, "eino: construct agent")
		}
		return adk.NewRunner(ctx, adk.RunnerConfig{Agent: loop, CheckPointStore: r.store.HeldRuns()}), nil
	}
	return x, opening, nil
}

// remaining is how many steps the task has left, over all of its attempts and runs.
func (x *run) remaining() int {
	task, _ := x.state()
	return x.budget - task.StepsUsed
}

// unattended reports whether nobody answers a question of this run. A specialist may
// always stop with one: it goes to the agent that delegated the work.
func (x *run) unattended() bool {
	return x.parentTaskID == "" && x.pipe.approvalMode().Unattended()
}

// tools lists what the model can call in every run. prepare adds ask_operator.
func (r *Runner) tools(x *run) []tool.BaseTool {
	origin := "agent"
	if x.parentTaskID != "" {
		origin = "subagent"
	}
	x.pipe = &pipeline{
		taskRef: x.taskRef, exec: r.exec, mcpExec: r.cfg.MCPExec, gate: r.gate, validator: r.validator,
		approvalMode: r.ApprovalMode, approvalTimeout: r.cfg.ApprovalTimeout, trace: x.trace, loop: &loopGuard{},
		knowledge: r.cfg.Knowledge, origin: origin,
	}
	if x.durable() {
		x.pipe.hold = &hold{}
	}
	pipe := x.pipe
	groups := r.cfg.AllowedToolGroups
	var tools []tool.BaseTool
	if hasToolGroup(groups, "shell") {
		tools = append(tools, newRunCommandTool(pipe))
	}
	tools = append(tools,
		newReadOutputTool(x.trace),
		newRememberTool(rememberDeps{taskRef: x.taskRef, knowledge: r.cfg.Knowledge, origin: origin}),
		newSkillViewTool(skillViewDeps{taskRef: x.taskRef, skills: r.cfg.Skills}),
		newFinishTool(&x.finish),
		newUpdatePlanTool(r.store, x.taskID),
		newReportProgressTool(x.taskRef),
	)
	if r.cfg.Knowledge != nil {
		tools = append(tools,
			newMapRecordTool(x.taskRef, r.cfg.Knowledge, origin),
			newMapQueryTool(x.taskRef, r.cfg.Knowledge),
			newMemorySearchTool(x.taskRef, r.cfg.Knowledge),
		)
	}
	if r.cfg.MCPExec != nil {
		for _, name := range directToolsForGroups(groups) {
			tools = append(tools, newPentestTool(name, pipe))
		}
		if r.cfg.MCPList != nil && hasToolGroup(groups, "catalog") {
			tools = append(tools, newSearchPentestToolsTool(r.cfg.MCPList), newRunPentestTool(pipe))
		}
	}
	if len(r.cfg.SubAgents) > 0 {
		tools = append(tools, newHandoffTool(handoffDeps{
			taskRef: x.taskRef, subAgents: r.cfg.SubAgents, hints: r.cfg.SubAgentHints,
			delegations: r.cfg.Delegations, timeout: r.cfg.SubAgentTimeout, trace: x.trace,
		}))
	}
	return tools
}

// unknownToolHandler answers a call of a tool that does not exist. The framework would
// end the whole task over one invented name.
func unknownToolHandler(_ context.Context, name, _ string) (string, error) {
	return fmt.Sprintf(
		"UNKNOWN_TOOL: %q is not a directly-callable tool. If it's one of the cataloged "+
			"sandbox pentest tools, call run_pentest_tool with tool=%q and the matching args "+
			"instead — do not call %q as a function name. If you're not sure it exists or what "+
			"arguments it takes, call search_pentest_tools first.",
		name, name, name,
	), nil
}

// loop starts attempts until one of them ends or pauses the task.
func (x *run) loop(ctx context.Context, message string) error {
	for {
		last, err := x.attempt(ctx, message)
		switch {
		case ctx.Err() != nil:
			return x.store.Stop(x.taskID) // no-op after an operator's stop
		case errors.Is(err, agent.ErrApprovalTimeout):
			return nil // the wait has paused the task
		case isBudgetExhausted(err) && x.unattended():
			if !x.extend() {
				return x.store.Transition(x.taskID, agent.StatusStopped, func(t *agent.Task) {
					t.Summary = budgetLimitSummary(x.budget)
				})
			}
			message = moreStepsMessage(x.goal, x.trace)
			continue
		case isBudgetExhausted(err):
			return x.store.Transition(x.taskID, agent.StatusPaused, func(t *agent.Task) {
				t.PauseKind = agent.PauseStepBudget
				t.Question = budgetPauseQuestion(x.budget)
			})
		case err != nil:
			if message = x.recovery(ctx, err); message == "" {
				return coded(err)
			}
			continue
		}
		if question, asked := x.question.get(); asked {
			if !x.unattended() {
				return x.pause(question)
			}
			// The operator switched to auto mode after this run got the tool.
			message = ownDecisionMessage(x.goal, question, x.trace)
			continue
		}
		rep := x.result(last)
		if message = x.unfinished(ctx, rep.Summary); message == "" {
			return x.complete(ctx, rep)
		}
	}
}

// extend grants the task more steps in place of the operator. It reports false when the
// task has reached the ceiling.
func (x *run) extend() bool {
	budget := grantBudget(x.budget, budgetMaxGrant)
	if budget == x.budget {
		return false
	}
	x.emit(agent.ActPlan, fmt.Sprintf("step budget of %d used up — auto mode extends it to %d", x.budget, budget), "")
	x.budget = budget
	x.store.Amend(x.taskID, func(t *agent.Task) { t.StepBudget = budget })
	return true
}

// attempt is one conversation with the model, on the steps the task has left. It
// returns its last message.
func (x *run) attempt(ctx context.Context, message string) (last *schema.Message, err error) {
	x.finish.reset()
	x.question.reset()
	steps := x.remaining()
	if steps <= 0 {
		return nil, adk.ErrExceedMaxIterations
	}
	runner, err := x.newAgent(ctx, steps)
	if err != nil {
		return nil, err
	}
	events, err := x.start(ctx, runner, message)
	for err == nil {
		var held *heldCall
		if last, held, err = x.follow(events, last); err != nil || held == nil {
			break
		}
		events, err = x.resume(ctx, runner, held)
	}
	return last, err
}

// start opens the conversation, or continues the one that a restart interrupted.
func (x *run) start(ctx context.Context, runner *adk.Runner, message string) (*adk.AsyncIterator[*adk.AgentEvent], error) {
	if held := x.held; held != nil {
		x.held = nil
		events, err := x.resume(ctx, runner, held)
		if apperr.CodeOf(err) != apperr.StoreRead {
			return events, err
		}
		// An update may have changed what the saved conversation is made of.
		logging.Failure("held conversation not continued, starting a new one", err, "task", x.taskID)
	}
	return runner.Run(ctx, []*schema.Message{schema.UserMessage(x.opening(message))}, adk.WithCheckPointID(x.taskID)), nil
}

// follow reads a conversation until it ends or stops at a call that needs an approval.
func (x *run) follow(events *adk.AsyncIterator[*adk.AgentEvent], before *schema.Message) (last *schema.Message, held *heldCall, err error) {
	last = before
	for {
		event, ok := events.Next()
		if !ok {
			return last, held, err
		}
		if event.Err != nil {
			err = event.Err
		}
		if event.Action != nil && event.Action.Interrupted != nil && err == nil {
			held, err = stoppedAt(event.Action.Interrupted)
		}
		if event.Output == nil || event.Output.MessageOutput == nil || event.Output.MessageOutput.IsStreaming {
			continue
		}
		last = event.Output.MessageOutput.Message
		// One answer of the model is one step, whatever tool it calls. Answers of
		// tools arrive here too and do not count. Also accumulate provider token
		// usage into Task.TokensUsed when reported.
		if event.Output.MessageOutput.Role == schema.Assistant {
			tokens := 0
			if last != nil && last.ResponseMeta != nil && last.ResponseMeta.Usage != nil {
				u := last.ResponseMeta.Usage
				tokens = u.TotalTokens
				if tokens <= 0 {
					tokens = u.PromptTokens + u.CompletionTokens
				}
			}
			x.store.Amend(x.taskID, func(t *agent.Task) {
				t.StepsUsed++
				if tokens > 0 {
					t.TokensUsed += tokens
				}
			})
		}
	}
}

// opening is the first message of a conversation: the brief, what the operator has
// said since the task began, and message.
func (x *run) opening(message string) string {
	brief := x.brief
	if task, _ := x.state(); len(task.Checkpoint.Guidance) > 0 {
		brief += "\n[OPERATOR GUIDANCE — given earlier in this task and still in force]\n- " +
			strings.Join(task.Checkpoint.Guidance, "\n- ")
	}
	return prefixBrief(brief, message)
}

// recovery returns the message for another attempt after err, or "" when there is
// none left.
func (x *run) recovery(ctx context.Context, err error) string {
	switch {
	case isGarbledToolCall(err) && x.retries < maxToolCallRetries:
		x.retries++
		x.emit(agent.ActPlan, fmt.Sprintf("transient tool-call error, retrying (%d/%d)", x.retries, maxToolCallRetries), err.Error())
		return retryMessage(x.goal, x.trace)
	case llm.IsContextOverflow(err) && x.compactions < maxOverflowRecoveries:
		x.compactions++
		x.emit(agent.ActPlan, fmt.Sprintf("context window full — compacted prior work and continuing (%d/%d)", x.compactions, maxOverflowRecoveries), "")
		return overflowMessage(x.goal, compactWork(ctx, x.cfg.PlanLLM, x.trace))
	default:
		return ""
	}
}

// isGarbledToolCall recognises Ollama's refusal of a tool call whose arguments were
// cut off while the model wrote them. The next attempt usually succeeds.
func isGarbledToolCall(err error) bool {
	return strings.Contains(err.Error(), "error parsing tool call")
}

// coded gives an error of the framework or the model server its code. One that comes
// from a tool has its own.
func coded(err error) error {
	switch {
	case llm.IsContextOverflow(err):
		return apperr.Wrap(apperr.ContextExhausted, err, "context window exhausted")
	case apperr.CodeOf(err) == apperr.Unclassified:
		return apperr.Wrap(apperr.ModelRejected, err, "agent model call")
	default:
		return err
	}
}

// pause stops the run with a question to the operator.
func (x *run) pause(question string) error {
	question = orElse(modeltext.Clean(question), "The agent needs operator input to continue.")
	if notes := x.guidance(); len(notes) > 0 {
		question += "\n\n[Operator guidance sent before this question was never seen by the agent — folding it in may help your answer]\n" + strings.Join(notes, "\n")
	}
	if err := x.store.Transition(x.taskID, agent.StatusPaused, func(t *agent.Task) {
		t.PauseKind = agent.PauseQuestion
		t.Question = question
	}); err != nil {
		return err
	}
	x.emit(agent.ActAsk, question, "")
	return nil
}

// result is the model's report: from its finish call, or from its last message when it
// just stopped calling tools.
func (x *run) result(last *schema.Message) report {
	rep, called := x.finish.get()
	if !called && last != nil {
		var ok bool
		if rep, ok = embeddedReport(last.Content); !ok {
			rep = report{Summary: last.Content}
		}
	}
	rep.Summary = modeltext.Clean(rep.Summary)
	rep.Findings = agent.CleanClaims(rep.Findings)
	return rep
}

// unfinished returns the message for another attempt when the finish came too early,
// and "" when it stands.
func (x *run) unfinished(ctx context.Context, summary string) string {
	if missing := x.missingParts(ctx, summary); len(missing) > 0 {
		return incompleteGoalMessage(x.goal, missing, x.trace)
	}
	if notes := x.guidance(); len(notes) > 0 {
		x.emit(agent.ActPlan, "operator guidance arrived right before finish — continuing one more turn so the agent sees it", "")
		return unseenGuidanceMessage(x.goal, notes, x.trace)
	}
	return ""
}

func (x *run) missingParts(ctx context.Context, summary string) []string {
	if x.nudges >= maxNudges {
		return nil
	}
	// Never accept a finish with zero tool calls when an executor is wired —
	// even on a single-part goal — so the model cannot fabricate results without
	// executing at least one real check.
	hasExecutor := x.pipe != nil && (x.pipe.exec != nil || x.pipe.mcpExec != nil)
	if len(x.trace.all()) == 0 && (len(x.parts) >= 2 || hasExecutor) {
		parts := x.parts
		if len(parts) == 0 {
			parts = []string{x.goal}
		}
		x.nudges++
		x.emit(agent.ActPlan, fmt.Sprintf("finish reached with ZERO tool calls — continuing (%d/%d nudges)", x.nudges, maxNudges), "")
		return parts
	}
	if len(x.parts) < 2 {
		return nil
	}
	missing := auditFinishCoverage(ctx, x.cfg.PlanLLM, x.parts, summary, x.trace)
	if len(missing) > 0 {
		x.nudges++
		x.emit(agent.ActPlan, fmt.Sprintf("finish reached with %d/%d goal parts uncovered — continuing (%d/%d nudges)", len(missing), len(x.parts), x.nudges, maxNudges), "")
	}
	return missing
}

// complete judges the findings, stores the report and hands the run to the curator.
func (x *run) complete(ctx context.Context, rep report) error {
	if rep.Summary == "" {
		if log := workLog(x.trace.all()); log != "" {
			rep.Summary = "(auto-generated: the model completed the task but did not provide a summary)\n" + strings.TrimSpace(log)
		}
	}
	records := agent.JudgeFindings(rep.Findings, x.trace.evidence())
	if err := x.store.Transition(x.taskID, agent.StatusCompleted, func(t *agent.Task) {
		t.Summary = rep.Summary
		for _, rec := range records {
			t.Findings = append(t.Findings, rec.Title)
		}
		t.FindingRecords = append(t.FindingRecords, records...)
	}); err != nil {
		return err
	}
	origin := "agent"
	if x.parentTaskID != "" {
		origin = "subagent"
	}
	agent.RecordJudgedFindings(ctx, x.cfg.Knowledge, x.sessionID, x.taskID, origin, rep.Findings, records)
	for _, rec := range records {
		x.emit(agent.ActFinding, rec.Title, string(rec.Verdict))
	}
	x.emit(agent.ActFinish, rep.Summary, "")
	// Only top-level tasks propose auto-skills; specialist subtasks feed the
	// parent's trace so the curator evaluates the complete engagement trajectory.
	if x.parentTaskID == "" {
		x.curate(ctx, rep.Summary)
	}
	return nil
}

// curate offers the finished run as the source of a new skill.
func (x *run) curate(ctx context.Context, summary string) {
	if x.cfg.SkillCurator == nil {
		return
	}
	traj := skillcurator.Trajectory{TaskID: x.taskID, SessionID: x.sessionID, Goal: x.goal, Summary: summary}
	var proven []string
	for _, c := range x.trace.all() {
		traj.Observations = append(traj.Observations, c.Result)
		if c.worth == evidenceProven {
			proven = append(proven, c.Command)
		}
	}
	if x.cfg.Knowledge != nil {
		traj.Tactics = x.cfg.Knowledge.WorkedTactics(proven)
	}
	x.cfg.SkillCurator(context.WithoutCancel(ctx), traj)
}
