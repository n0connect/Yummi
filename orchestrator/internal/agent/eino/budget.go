package eino

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/adk"
)

// budget.go: what happens when a task exhausts its step budget.
//
// Previously the run failed outright with "exceeds max iterations" and the
// operator got a generic message while all the evidence gathered so far was
// lost. Now the run pauses with an evidence digest and asks the operator
// whether to grant more steps. In auto mode it grants them itself up to the
// ceiling and then ends the task, because nobody is asked.

const (
	// budgetPausePrefix marks a paused task's Question as a budget pause, so
	// Start() can tell a budget decision apart from an ordinary ask_operator.
	budgetPausePrefix = "Step budget exhausted"

	budgetDefaultGrant = 10  // used when the operator answers without a number
	budgetMaxGrant     = 30  // per decision
	budgetMaxTotal     = 120 // hard ceiling across all grants on one task
)

// isBudgetExhausted reports whether a run error is the step-budget limit.
func isBudgetExhausted(err error) bool { return errors.Is(err, adk.ErrExceedMaxIterations) }

// budgetNotice tells the model that its steps run out, and is empty while there are
// enough. A model that only sees a number keeps exploring instead of converging.
func budgetNotice(remaining, budget int) string {
	switch {
	case budget <= 0:
		return ""
	case remaining <= max(1, budget/10):
		return "\n\nBUDGET CRITICAL: essentially no steps left. Finish now with whatever evidence you have — do not start new exploration."
	case remaining <= max(2, budget/4):
		return "\n\nBUDGET LOW: few steps remain. Converge toward finishing — prefer the most direct remaining action over further exploration."
	default:
		return ""
	}
}

// budgetPauseQuestion is the operator-facing pause text. It stays short on
// purpose: the operator already sees every command and result in the activity
// feed, plus any report_progress notes the agent chose to write.
func budgetPauseQuestion(budget int) string {
	if budget >= budgetMaxTotal {
		return fmt.Sprintf("%s (%d steps), and a task gets no more than that. Reply \"stop\" to end it here; "+
			"what is left needs a new task.", budgetPausePrefix, budget)
	}
	return fmt.Sprintf("%s (%d steps). Reply with a number to grant that many more steps "+
		"(max %d per decision), or \"stop\" to end the task here.", budgetPausePrefix, budget, budgetMaxGrant)
}

var budgetStopWords = map[string]bool{
	"stop":   true,
	"dur":    true,
	"bitir":  true,
	"finish": true,
	"yeter":  true,
}

// parseBudgetAnswer interprets the operator's reply to a budget pause.
// It stops only when the entire answer consists of stop words (so phrases like
// "durum nedir, devam et", "finish the port scan first", or "don't stop, 20 more"
// never terminate the task). Otherwise a number grants that many steps, and any
// other reply grants the default.
func parseBudgetAnswer(answer string) (extra int, stop bool) {
	low := strings.ToLower(strings.TrimSpace(answer))
	fields := strings.Fields(low)
	if len(fields) > 0 {
		allStop := true
		for _, f := range fields {
			tok := strings.Trim(f, ".,;:!?\"'")
			if tok == "" || !budgetStopWords[tok] {
				allStop = false
				break
			}
		}
		if allStop {
			return 0, true
		}
	}
	for _, f := range fields {
		if n, err := strconv.Atoi(strings.Trim(f, ".,;:!")); err == nil {
			return clampGrant(n), false
		}
	}
	return budgetDefaultGrant, false
}

func clampGrant(n int) int {
	if n < 1 {
		return 1
	}
	if n > budgetMaxGrant {
		return budgetMaxGrant
	}
	return n
}

// budgetLimitSummary is the summary of a task that auto mode ended at the ceiling.
func budgetLimitSummary(budget int) string {
	return fmt.Sprintf("Stopped at the step limit: all %d steps are used, and a task gets no more than that. "+
		"What is left needs a new task.", budget)
}

// grantBudget returns the new step budget after an operator grant, capped at
// budgetMaxTotal. A budget that was configured higher stays as it is.
func grantBudget(current, extra int) int {
	return max(current, min(current+extra, budgetMaxTotal))
}
