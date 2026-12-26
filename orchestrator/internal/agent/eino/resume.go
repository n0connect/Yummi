package eino

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

// resume.go carries a paused task over into its next run. The framework keeps a
// conversation only as long as one run, so the next one is rebuilt from what the
// store holds: the question, the operator's answer and the commands that ran.

// priorCalls reads a task's commands and their results from its activity log.
func priorCalls(store *agent.Store, taskID string) []traceCall {
	var calls []traceCall
	open := false
	for _, e := range store.ListTaskCommandEvidence(taskID, 0) {
		switch {
		case e.Kind == agent.ActCommand:
			calls = append(calls, traceCall{Command: e.Detail, Result: "(no result recorded before the pause)"})
			open = true
		case open:
			// Only a command that succeeded leaves a result there.
			last := &calls[len(calls)-1]
			last.Result, last.worth = e.Detail, evidenceProven
			open = false
		}
	}
	return calls
}

// resumeBrief is what the brief of a resumed run says on top. It stands in the brief
// and not in the first message only, so that it survives nudges and retries.
func resumeBrief(question, answer string, calls []traceCall) string {
	note := "RESUMED: this run continues an earlier one that paused. Operator's guidance: " + answer
	if question != "" {
		note = fmt.Sprintf("RESUMED: this run continues an earlier one that paused and asked the operator: %q. Operator's answer: %s", question, answer)
	}
	if log := workLog(calls); log != "" {
		note += "\nEVIDENCE DIGEST (server-recorded — commands already run before this pause; do NOT repeat these, build on them):\n" + log
	}
	return note
}

// resumeMessage is the opening message of a resumed run.
func resumeMessage(goal, question, answer string) string {
	message := "Resuming task toward the original goal: " + goal + "\n\n"
	if question == "" {
		return message + "Recovery guidance: " + answer
	}
	return message + fmt.Sprintf("You previously paused and asked the operator: %q\nOperator's answer: %s", question, answer)
}

// standingAnswer is what stays in force of the operator's answer to a pause, for later
// runs and for specialists, or "" when it settled the pause and nothing else. Only
// the answer is the operator's: the question is a model's text and is marked as such.
func standingAnswer(task agent.Task, answer string) string {
	answer = strings.TrimSpace(answer)
	switch task.PauseKind {
	case agent.PauseStepBudget:
		if _, err := strconv.Atoi(answer); err == nil {
			return ""
		}
		return answer
	case agent.PauseApproval:
		// Without the command it was about: "yes" must not read as a permission for it.
		return answer
	}
	if answer == "" || task.Question == "" {
		return answer
	}
	return fmt.Sprintf("%s\n  (said in reply to a question of the agent, which is no guidance itself: %q)", answer, relayedText(task.Question))
}

func answerOrDefault(answer string) string {
	return orElse(strings.TrimSpace(answer), "(no additional guidance given; use your own judgment and continue)")
}
