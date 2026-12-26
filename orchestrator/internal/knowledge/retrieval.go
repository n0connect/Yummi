package knowledge

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// Query asks for memory relevant to the current step.
type Query struct {
	SessionID string   // factual scope (current engagement)
	Goal      string   // current task goal; drives context/finding relevance
	Tools     []string // tools the current task works with (procedural lookup)
	Limit     int      // max items per category (default 5)
	// ExcludeCommands are commands already executed in the CURRENT task. Their
	// scrubbed patterns are filtered out of the procedural results so memory
	// never echoes back a command the model just ran — that re-injection
	// ("use it, don't rediscover") is what drives weak models into command
	// loops. Procedural memory is for cross-task transfer, not for re-surfacing
	// the current task's own working set (which is already in the context).
	ExcludeCommands []string
}

// MemoryItem is one retrieved, pre-formatted memory line.
// Kind is "context", "finding", or "tactic". Author and RecordedAt are empty
// for a tactic, which belongs to no engagement and no writer.
type MemoryItem struct {
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	Author     string `json:"author,omitempty"`      // "operator", "agent" or "subagent"
	RecordedAt int64  `json:"recorded_at,omitempty"` // unix seconds, last write
}

// RetrievalStrategy selects relevant memory for a step. StructuredRetrieval
// performs deterministic session/tool lookup; SemanticRetrieval ranks tactics
// with local embeddings and degrades to the structured strategy.
type RetrievalStrategy interface {
	Retrieve(ctx context.Context, q Query) ([]MemoryItem, error)
}

// StructuredRetrieval pulls factual findings for the session and procedural
// tactics for the named tools, deterministically and with no extra dependency.
type StructuredRetrieval struct {
	store *Store
}

// NewStructuredRetrieval wires the strategy to a store.
func NewStructuredRetrieval(s *Store) *StructuredRetrieval {
	return &StructuredRetrieval{store: s}
}

// Retrieve returns bounded factual + procedural memory for the query.
func (r *StructuredRetrieval) Retrieve(_ context.Context, q Query) ([]MemoryItem, error) {
	if r == nil || r.store == nil {
		return nil, nil
	}
	limit := q.limit()
	items := make([]MemoryItem, 0, limit*3)

	// Persistent context is the explicit "remember this" layer. Rank by goal
	// relevance, falling back to recency. This closes the write-only note gap:
	// RecordContext data is actually recalled on later turns and after a restart.
	items = append(items, contextItems(relevantContexts(r.store.ListContexts(q.SessionID), q.Goal, limit))...)
	// Factual: prior findings for this session.
	items = append(items, findingItems(r.store.ListFindings(q.SessionID), limit)...)

	// Procedural: tactics for each named tool, skipping current-task commands.
	excluded := q.excludedPatterns()
	for _, tool := range q.Tools {
		for _, tac := range recallable(r.store.ListTactics(tool, limit), excluded, limit) {
			items = append(items, MemoryItem{
				Kind: "tactic",
				Text: fmt.Sprintf("%s (%s, used %dx)", tac.CommandPattern, tac.Outcome, tac.HitCount),
			})
		}
	}
	return items, nil
}

// limit is how many items of each kind the query asks for.
func (q Query) limit() int {
	if q.Limit <= 0 {
		return defaultSearchLimit
	}
	return q.Limit
}

// excludedPatterns are the stored shapes of the current task's own commands.
func (q Query) excludedPatterns() map[string]struct{} {
	excluded := make(map[string]struct{}, len(q.ExcludeCommands))
	for _, cmd := range q.ExcludeCommands {
		if pattern, ok := scrubTarget(cmd); ok {
			excluded[pattern] = struct{}{}
		}
	}
	return excluded
}

// recallable keeps, in order, up to limit tactics that may be put into a prompt.
func recallable(tactics []Tactic, excluded map[string]struct{}, limit int) []Tactic {
	out := make([]Tactic, 0, min(limit, len(tactics)))
	for _, tac := range tactics {
		if _, skip := excluded[tac.CommandPattern]; skip || !retrievableTactic(tac) {
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, tac)
	}
	return out
}

// contextItems renders notes, each value bounded before it enters a prompt.
func contextItems(contexts []PersistentContext) []MemoryItem {
	items := make([]MemoryItem, 0, len(contexts))
	for _, pc := range contexts {
		items = append(items, MemoryItem{
			Kind: "context",
			Text: fmt.Sprintf("[%s] %s", pc.Key, boundedMemoryText(pc.Value, 1200)),

			Author: pc.Origin, RecordedAt: pc.UpdatedAt,
		})
	}
	return items
}

// findingItems renders the first limit findings.
func findingItems(findings []Finding, limit int) []MemoryItem {
	items := make([]MemoryItem, 0, min(limit, len(findings)))
	for _, f := range findings[:min(limit, len(findings))] {
		items = append(items, MemoryItem{
			Kind: "finding",
			Text: fmt.Sprintf("[%s] %s — %s", f.Severity, f.Title, f.Description),

			Author: findingAuthor(f.Source), RecordedAt: f.CreatedAt,
		})
	}
	return items
}

// findingAuthor names a finding's writer the way notes do: the source "manual"
// is what the operator entered.
func findingAuthor(source string) string {
	if source == "manual" {
		return "operator"
	}
	return source
}

// relevantContexts ranks session-scoped persistent contexts by lexical overlap
// with the goal. Recent contexts still remain recallable when the goal is too
// short or uses different terminology, which is important for explicit
// remembered notes such as code maps and engagement constraints.
func relevantContexts(contexts []PersistentContext, goal string, limit int) []PersistentContext {
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	goalTerms := memoryTerms(goal)
	type scored struct {
		pc    PersistentContext
		score int
	}
	ranked := make([]scored, 0, len(contexts))
	for _, pc := range contexts {
		hay := memoryTerms(pc.Key + " " + pc.Value)
		score := 0
		for term := range goalTerms {
			if _, ok := hay[term]; ok {
				score++
			}
		}
		ranked = append(ranked, scored{pc: pc, score: score})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].pc.UpdatedAt > ranked[j].pc.UpdatedAt
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]PersistentContext, len(ranked))
	for i := range ranked {
		out[i] = ranked[i].pc
	}
	return out
}

func memoryTerms(s string) map[string]struct{} {
	parts := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-'
	})
	out := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		if len([]rune(part)) >= 3 {
			out[part] = struct{}{}
		}
	}
	return out
}

func boundedMemoryText(s string, maxRunes int) string {
	return modeltext.Truncate(strings.TrimSpace(s), maxRunes, "…")
}
