package eino

import (
	"context"
	"fmt"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// overflow.go goes on after the context window is full. The framework holds the whole
// history and nothing here can shorten it, so a new attempt starts from a summary.

const (
	// recoverySource bounds what the model is asked to summarize, in characters.
	recoverySource = 12000
	// maxOverflowRecoveries bounds the new attempts per run.
	maxOverflowRecoveries = 2
)

// compactWork summarizes the work so far. Without a model, or when it fails, the
// bounded work log does the job.
func compactWork(ctx context.Context, llm agent.LLM, trace *runTrace) string {
	calls := trace.all()
	if llm == nil || len(calls) == 0 {
		return workLog(calls)
	}
	var work strings.Builder
	writeCalls(&work, calls)
	summary, err := llm.Chat(ctx,
		"You are a penetration testing assistant. Summarize prior tool results concisely.",
		"Combine these prior tool results into one consolidated summary of at most 400 words. "+
			"Keep every concrete fact an operator would need to continue: target addresses, open ports, "+
			"service versions, credentials, paths and URLs, vulnerabilities, and what was already ruled out.\n\n"+
			modeltext.Truncate(work.String(), recoverySource, "…"))
	summary = modeltext.Clean(summary)
	if err != nil || summary == "" {
		return workLog(calls)
	}
	return summary
}

func overflowMessage(goal, compacted string) string {
	return fmt.Sprintf("Continuing toward the original goal: %s\n\n"+
		"The previous attempt reached the model's context window limit, so its conversation was compacted. "+
		"Prior work is summarized below: treat it as already done and do NOT repeat it.\n\n"+
		"COMPACTED PRIOR WORK:\n%s\n\n"+
		"Continue from here toward the goal, using fewer, more targeted tool calls.", goal, compacted)
}
