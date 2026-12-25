package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
)

// finish.go checks a finish before it is accepted.

// leadingIntRe extracts the first integer in an audit-reply line ("3", "3)",
// "- 3", "part 3", ...) — auditFinishCoverage's only parsing need.
var leadingIntRe = regexp.MustCompile(`\d{1,2}`)

// auditFinishCoverage asks a narrow, single-purpose LLM call whether a
// finish attempt actually addressed every part of a multi-part goal, and
// returns the text of any part it did not. This replaces a previous
// heuristic that compared total tool-call count against part count — which
// stopped firing the moment a task made more tool calls than it had parts,
// near-universal in any real multi-step task since real-world friction means
// a single part often needs several calls on its own. Live-observed: an
// 8-part goal reached FINISH at 58 real tool calls with one entire
// requested part (a hydra credential check) never attempted at all, and the
// old comparison (58 >= 8) never caught it because it measured volume, not
// coverage. Judging whether a summary/trace covers a goal is the same class
// of narrower, easier task AuditGoalParts already leans on being more
// reliable than the main loop at (see that function's own doc comment) —
// the same principle applied at the other end of the task instead of the
// start. Best-effort: any LLM error, empty reply, or an "ALL COVERED" answer
// returns nil so an audit-call failure never blocks a genuine finish.
func auditFinishCoverage(ctx context.Context, llm agent.LLM, parts []string, summary string, trace *runTrace) []string {
	if llm == nil || len(parts) < 2 {
		return nil
	}
	var goalParts strings.Builder
	for i, p := range parts {
		fmt.Fprintf(&goalParts, "%d) %s\n", i+1, strings.TrimSpace(p))
	}
	var work strings.Builder
	writeCalls(&work, trace.all())
	if work.Len() == 0 {
		work.WriteString("(no tool calls recorded)\n")
	}
	system := "You audit a penetration-testing agent's finished work against the original goal. You do not plan or execute anything."
	user := fmt.Sprintf(
		"GOAL PARTS:\n%s\nWORK ACTUALLY DONE (tool calls and their results):\n%s\nFINISH SUMMARY:\n%s\n\n"+
			"List the number of each goal part above that was NOT genuinely attempted by the work done, one number per line. "+
			"A part counts as attempted if a real command targeting it was run and produced a result, even a failure or an empty "+
			"result — only flag a part with NO corresponding attempt at all. If every part was attempted, reply with exactly: ALL COVERED",
		goalParts.String(), work.String(), strings.TrimSpace(summary))
	raw, err := llm.Chat(ctx, system, user)
	if err != nil {
		return nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(strings.ToUpper(raw), "ALL COVERED") {
		return nil
	}
	var uncovered []string
	seen := make(map[int]bool, len(parts))
	for line := range strings.SplitSeq(raw, "\n") {
		m := leadingIntRe.FindString(line)
		if m == "" {
			continue
		}
		n, convErr := strconv.Atoi(m)
		if convErr != nil || n < 1 || n > len(parts) || seen[n] {
			continue
		}
		seen[n] = true
		uncovered = append(uncovered, parts[n-1])
	}
	return uncovered
}

// embeddedReport finds a finish call that the model server left in the text of the
// answer instead of turning it into a tool call. ok is false when there is none.
func embeddedReport(content string) (rep report, ok bool) {
	start, end := strings.Index(content, "{"), strings.LastIndex(content, "}")
	if start < 0 || end < start || json.Unmarshal([]byte(content[start:end+1]), &rep) != nil {
		return report{}, false
	}
	return rep, strings.TrimSpace(rep.Summary) != ""
}
