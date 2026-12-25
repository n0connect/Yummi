package eino

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

// goal.go finds the distinct parts of a goal. A goal that asks for several things
// is the case where a model answers the first one and calls the task done, so the
// parts are found up front: they size the step budget, stand as a checklist in the
// task brief, and are what a finish is audited against.

// goalParts returns the parts of a goal, or nil when it asks for one thing. The
// operator's own numbering decides; without one, a goal that reads like several
// requests is put to the model as a question of its own.
func goalParts(ctx context.Context, llm agent.LLM, goal string) []string {
	if parts := splitEnumeratedParts(goal); len(parts) >= 2 {
		return parts
	}
	if !likelyMultiPart(goal) {
		return nil
	}
	return auditGoalParts(ctx, llm, goal)
}

var enumMarkerRe = regexp.MustCompile(`(?:^|[\s(])(\d{1,2})[).]`)

// leadingNumberMarkerRe strips a leading "1. " or "1) " that the model added to a
// line although auditGoalParts asks for none.
var leadingNumberMarkerRe = regexp.MustCompile(`^\d{1,2}[).]\s*`)

// countEnumeratedParts returns how many parts a goal numbers explicitly ("1) ...
// 2) ..." or "1. ... 2. ..."), and 0 for a goal without numbering. The numbers must
// run from 1 without a gap, so "python 3.14" or "top 3 files" never count.
func countEnumeratedParts(goal string) int {
	seen := map[int]bool{}
	for _, m := range enumMarkerRe.FindAllStringSubmatch(goal, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			seen[n] = true
		}
	}
	count := 0
	for i := 1; seen[i]; i++ {
		count = i
	}
	if count >= 2 {
		return count
	}
	return 0
}

// splitEnumeratedParts returns the operator's own text of each numbered part, or
// nil when the goal is no such list. It is done in code because asking the model
// was not enough: it folded a goal of three parts into one step even when told to
// produce one step per part.
func splitEnumeratedParts(goal string) []string {
	want := countEnumeratedParts(goal)
	if want < 2 {
		return nil
	}
	contentStart := map[int]int{} // index just AFTER the "N)" / "N." marker
	markerStart := map[int]int{}  // index of the "N" digit itself
	for _, loc := range enumMarkerRe.FindAllStringSubmatchIndex(goal, -1) {
		n, err := strconv.Atoi(goal[loc[2]:loc[3]])
		if err != nil {
			continue
		}
		if _, seen := contentStart[n]; !seen {
			contentStart[n] = loc[1]
			markerStart[n] = loc[2]
		}
	}
	var parts []string
	for i := 1; i <= want; i++ {
		start := contentStart[i]
		end := len(goal)
		if ms, ok := markerStart[i+1]; ok {
			end = ms
		}
		if part := strings.Trim(strings.TrimSpace(goal[start:end]), " ,;.\t\n"); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) < 2 {
		return nil
	}
	return parts
}

// likelyMultiPart decides whether a goal is worth the model call of
// auditGoalParts. It looks for the words and marks that join requests, in English
// and Turkish. Without it, the audit would run for "scan 10.0.0.1 for open ports"
// too: a round trip for nothing, and a chance to split what is one request.
func likelyMultiPart(goal string) bool {
	lower := strings.ToLower(goal)
	for _, cue := range []string{" and ", " ve ", " ayrıca ", " also ", " then ", " sonra ", ", ", "; "} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

// auditGoalParts asks the model, in a call of its own, which distinct requests a
// goal contains. Operators seldom number them ("scan X and also tell me Y"). Naming
// what a goal asks for is an easier question than planning it, so a model that gets
// the plan wrong can still get this right. Any error, a single line, or more lines
// than a real goal has, returns nil: the goal then counts as one request.
func auditGoalParts(ctx context.Context, llm agent.LLM, goal string) []string {
	if llm == nil || strings.TrimSpace(goal) == "" {
		return nil
	}
	system := "You audit operator goals for a penetration-testing agent. You do not plan or execute anything."
	user := "GOAL: " + goal + "\n\n" +
		"List each distinct, separately-actionable request in this goal, one per line, in terse language " +
		"close to the goal's own wording. A single recon action against one or more targets is ONE request " +
		"even if it covers multiple hosts — only split when the goal asks for genuinely different kinds of " +
		"work. If the goal is a single request, output exactly one line and nothing else. No numbering, no " +
		"bullets, no commentary."
	raw, err := llm.Chat(ctx, system, user)
	if err != nil {
		return nil
	}
	const maxAuditedParts = 8
	var parts []string
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "-*• \t")
		line = leadingNumberMarkerRe.ReplaceAllString(line, "")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts = append(parts, line)
		if len(parts) > maxAuditedParts {
			return nil
		}
	}
	if len(parts) < 2 {
		return nil
	}
	return parts
}

// scaledStepBudget returns the step budget a goal needs, never less than
// configured. Only a goal of several parts gets more: runs against a real target
// used up a flat budget of 15 on the first part, because one tool that hits a
// missing wordlist can burn it alone. A goal with one intent ends in a handful of
// steps and would gain nothing but a weaker brake on a runaway loop.
func scaledStepBudget(configured, numParts int) int {
	if numParts < 2 {
		return configured
	}
	// baseOverhead is the opening orientation and the final report. perPart is
	// generous on purpose, for the reason above. The cap is a brake, not a goal.
	const baseOverhead, perPart, maxScaledBudget = 6, 12, 80
	return max(configured, min(baseOverhead+perPart*numParts, maxScaledBudget))
}
