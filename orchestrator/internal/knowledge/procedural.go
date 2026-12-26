package knowledge

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
)

// procedureCandidateCap bounds how many rows are pulled per tool before
// ranking — procedural_memory dedups on (tool, command_pattern, outcome), so
// the distinct-pattern count per tool stays small in practice; this is a
// safety ceiling, not a tuning knob.
const procedureCandidateCap = 500

// maxTacticComplexity caps how many extra tokens (beyond the tool name) count
// toward a tactic's complexity weight, so one absurdly long one-off command
// can't dominate ranking forever.
const maxTacticComplexity = 6

// tacticScore ranks a tactic by how useful it is to recall, not by raw
// repetition. A trivial always-succeed command (id, whoami, pwd) run 50 times
// used to outrank a specific, technique-carrying command (nmap -sV -p-
// <TARGET>) run 3 times under plain hit_count DESC — the trivial command
// isn't actually saving the model any rediscovery work. Two adjustments:
//  1. hit_count is log-scaled, so repetition still matters but can't grow
//     without bound relative to complexity.
//  2. command_pattern complexity (token count beyond the tool name, capped)
//     multiplies the score, rewarding tactics that encode an actual approach
//     (flags, args) over bare tool invocations.
//
// A "worked" outcome gets a modest edge over "failed" at equal hit_count/
// complexity — recalling a successful approach is more valuable than
// recalling a dead end, though failed tactics remain visible (useful as
// "don't repeat this").
func tacticScore(t Tactic) float64 {
	complexity := min(strings.Count(strings.TrimSpace(t.CommandPattern), " "), maxTacticComplexity)
	weight := (1.0 + float64(complexity)) * outcomeWeight(t.Outcome)
	return math.Log2(float64(t.HitCount)+1) * weight
}

// OutcomeWorked is the only tactic outcome the executor records and the only one
// retrieval ever surfaces back into a prompt.
const OutcomeWorked = "worked"

// retrievableTactic reports whether a stored tactic may be injected as memory.
// Failed tactics are NOT recalled: a dead-end command recalled as "prior
// knowledge" was copied back into later runs (the self-poisoning loop fixed on
// 2026-10-08), and a failure is already visible in the task's own observations.
// Legacy failed rows stay in the table for the TRACE view but never reach a
// prompt. Both retrieval strategies share this one predicate.
func retrievableTactic(t Tactic) bool {
	return t.Outcome == OutcomeWorked
}

// outcomeWeight is the shared "a proven approach beats a dead end" bonus,
// applied both to tacticScore (structured retrieval) and to semantic
// retrieval's cosine-similarity ranking (embeddings.go's NearestTactics) — a
// single source of truth so the two retrieval strategies agree on how much a
// tactic's real-world outcome should matter, instead of drifting to two
// different magic numbers. Failed tactics remain visible (useful as "don't
// repeat this"), just not ranked above a worked one at equal relevance.
func outcomeWeight(outcome string) float64 {
	if outcome == "worked" {
		return 1.5
	}
	return 1.0
}

// rankTactics sorts candidates by tacticScore descending, tie-broken by
// recency, and truncates to limit.
func rankTactics(candidates []Tactic, limit int) []Tactic {
	sort.SliceStable(candidates, func(i, j int) bool {
		si, sj := tacticScore(candidates[i]), tacticScore(candidates[j])
		if si != sj {
			return si > sj
		}
		return candidates[i].LastUsedAt > candidates[j].LastUsedAt
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

// targetPlaceholder replaces the concrete target token in a stored command
// pattern so no target-specific data enters the portable procedural layer.
const targetPlaceholder = "<TARGET>"

// RecordTactic scrubs the command's targets, then upserts a procedural-memory
// row keyed by (tool, command_pattern, outcome): on repeat it bumps hit_count
// instead of inserting a duplicate. A command whose extracted target cannot be
// removed from the string is skipped (fail-closed for privacy).
func (s *Store) RecordTactic(ctx context.Context, command, outcome string, tags []string, note string) error {
	tool, pattern, ok := tacticKey(command)
	if !ok {
		return nil
	}
	// Self-poisoning guard: live-tested 2026-10-08, a model that fumbled a
	// recalled tactic's <TARGET> placeholder emitted a command containing
	// ANOTHER literal bracket placeholder of its own invention (<ATTACKER_IP>)
	// instead of a real value. That broken, never-going-to-work command then
	// got recorded here as a "tactic" (outcome=failed is still recalled —
	// outcomeWeight keeps failed tactics visible as "don't repeat this"), so
	// the NEXT task recalled the exact same broken placeholder soup as "prior
	// knowledge" and copied it again verbatim — a closed feedback loop with no
	// model-side fix, since the model can't tell a genuine recalled pattern
	// from one that was never real to begin with. scrubTarget only ever
	// introduces the canonical targetPlaceholder itself, so any OTHER
	// bracketed ALL-CAPS-ish token surviving into pattern proves the
	// underlying command was a half-filled template, not a real command —
	// refuse to let it become a "learned" tactic at all.
	if hasForeignPlaceholder(pattern) {
		slog.Warn("knowledge: tactic rejected, contains an unsubstituted placeholder", "tool", tool, "pattern", pattern)
		return nil
	}
	// Content-layer fail-closed: command_pattern/note are rendered verbatim
	// into a future task's MEMORY prompt block (retrieval.go), the same
	// cross-task prompt-injection persistence vector recordTaskFindings
	// already guards findings against. ScopeContext (detect, don't
	// hard-block on borderline patterns) since this is agent-authored
	// content, not user-mediated like a skill file.
	if msg := threatscan.FirstThreatMessage(pattern+"\n"+note+"\n"+strings.Join(tags, "\n"), threatscan.ScopeContext); msg != "" {
		slog.Warn("knowledge: tactic rejected by threat scan", "tool", tool, "reason", msg)
		return nil
	}
	now := time.Now().Unix()
	tagsJSON, _ := json.Marshal(tags)

	if s.db != nil {
		// Try to bump an existing identical tactic.
		res, err := s.db.ExecContext(ctx,
			`UPDATE procedural_memory SET hit_count=hit_count+1, last_used_at=?
			 WHERE tool=? AND command_pattern=? AND outcome=?`,
			now, tool, pattern, outcome)
		if err != nil {
			return apperr.Wrap(apperr.StoreWrite, err, "bump tactic")
		}
		id := uuid.NewString()
		if n, _ := res.RowsAffected(); n == 0 {
			_, err = s.db.ExecContext(ctx,
				`INSERT INTO procedural_memory(id,tool,command_pattern,outcome,context_tags,note,hit_count,last_used_at,created_at)
				 VALUES(?,?,?,?,?,?,?,?,?)`,
				id, tool, pattern, outcome, string(tagsJSON), note, 1, now, now)
			if err != nil {
				return apperr.Wrap(apperr.StoreWrite, err, "insert tactic")
			}
		} else {
			// Bumped an existing row: re-fetch its id for the embed-on-write hook
			// below (a bare UPDATE doesn't return the row's id).
			_ = s.db.QueryRowContext(ctx,
				`SELECT id FROM procedural_memory WHERE tool=? AND command_pattern=? AND outcome=?`,
				tool, pattern, outcome).Scan(&id)
		}
		s.embedAndSave(ctx, "procedural_memory", id, pattern)
		return nil
	}

	// In-memory path: dedup by composite key.
	s.mu.Lock()
	for id, tac := range s.tactics {
		if tac.Tool == tool && tac.CommandPattern == pattern && tac.Outcome == outcome {
			tac.HitCount++
			tac.LastUsedAt = now
			s.tactics[id] = tac
			s.mu.Unlock()
			s.embedAndSave(ctx, "procedural_memory", id, pattern)
			return nil
		}
	}
	id := uuid.NewString()
	s.tactics[id] = Tactic{
		ID: id, Tool: tool, CommandPattern: pattern, Outcome: outcome,
		ContextTags: tags, Note: note, HitCount: 1, LastUsedAt: now, CreatedAt: now,
	}
	s.mu.Unlock()
	s.embedAndSave(ctx, "procedural_memory", id, pattern)
	return nil
}

// tacticKey is the form a command takes in procedural memory. ok is false when
// nothing may be learned from it: it is empty, or a target or secret in it
// cannot be removed for certain.
func tacticKey(command string) (tool, pattern string, ok bool) {
	pattern, ok = scrubTarget(command)
	if !ok {
		return "", "", false
	}
	tool = CommandTool(pattern) // of the pattern: the name must hold no secret
	return tool, pattern, tool != ""
}

// WorkedTactics returns what procedural memory holds about commands that
// succeeded: one tactic, with its hit count, for each pattern among them.
func (s *Store) WorkedTactics(commands []string) []Tactic {
	var out []Tactic
	seen := map[string]bool{}
	for _, command := range commands {
		tool, pattern, ok := tacticKey(command)
		if !ok || seen[pattern] {
			continue
		}
		seen[pattern] = true
		for _, t := range s.ListTactics(tool, procedureCandidateCap) {
			if t.CommandPattern == pattern && retrievableTactic(t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// ListTactics returns tactics for a tool, ranked by tacticScore (usefulness
// to recall, not raw repetition — see tacticScore) descending.
func (s *Store) ListTactics(tool string, limit int) []Tactic {
	if limit <= 0 {
		limit = 10
	}
	if s.db != nil {
		// Pull a generous, unranked candidate pool (bounded by
		// procedureCandidateCap) and rank in Go — a SQL ORDER BY hit_count DESC
		// LIMIT would truncate BEFORE complexity/outcome are weighed in, so a
		// low-hit-count-but-high-value tactic could be cut before it's ever
		// scored.
		rows, err := s.db.Query(
			"SELECT "+tacticColumns+" FROM procedural_memory p WHERE tool=? LIMIT ?", tool, procedureCandidateCap)
		return rankTactics(listRows(rows, err, "list tactics", scanTactic), limit)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Tactic, 0)
	for _, tac := range s.tactics {
		if tac.Tool == tool {
			out = append(out, tac)
		}
	}
	return rankTactics(out, limit)
}

// placeholderToken matches a bracketed stand-in token of the shape a half-
// filled template leaves behind — <TARGET>, <ATTACKER_IP>, <IP>, <PORT>, and
// so on. Deliberately loose (any run of letters/underscores in angle
// brackets) because the whole point is catching tokens we did NOT introduce
// ourselves, so an exhaustive allowlist would defeat the purpose.
var placeholderToken = regexp.MustCompile(`<[A-Za-z][A-Za-z0-9_]{1,40}>`)

// hasForeignPlaceholder reports whether pattern contains a bracketed
// placeholder OTHER than those scrubTarget itself is allowed to have inserted.
// Called after scrubTarget, so those two are expected and fine; anything else
// means the original command was never a real, executable command.
func hasForeignPlaceholder(pattern string) bool {
	for _, m := range placeholderToken.FindAllString(pattern, -1) {
		if m != targetPlaceholder && m != secretPlaceholder {
			return true
		}
	}
	return false
}

// embeddedHost matches a host that is glued to something else, as in
// "root@web.example.com" or "//10.0.0.5/share". scope.ExtractTargets reads whole
// arguments and does not see it.
var embeddedHost = regexp.MustCompile(`(?:@|//)([0-9A-Za-z][0-9A-Za-z.\-]*[0-9A-Za-z])`)

// dottedAddress matches an IPv4 address anywhere in the text, with whatever name
// continues it ("10.0.0.5.nip.io", "10.0.0.5.txt").
var dottedAddress = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}(?:\.[0-9A-Za-z\-]+)*`)

// scrubTarget replaces every host, address and credential in a command with a
// placeholder.
// In doubt it removes too much: a bare "words.txt" has the shape of a host name.
// Returns ok=false (fail-closed) when a target was extracted but its literal text
// is not in the command, so that it cannot be replaced, or when a quote is left
// open, so that the words cannot be told apart.
//
// Scrubbing twice changes nothing, so stored patterns can be scrubbed again.
func scrubTarget(command string) (string, bool) {
	targets := scope.ExtractTargets(command)
	for _, m := range embeddedHost.FindAllStringSubmatch(command, -1) {
		targets = append(targets, scope.ExtractTargets("host "+m[1])...)
	}
	targets = append(targets, dottedAddress.FindAllString(command, -1)...)
	// Longest first: "a.example.com" must be gone before "example.com" is replaced.
	sort.SliceStable(targets, func(i, j int) bool { return len(targets[i]) > len(targets[j]) })
	for _, target := range targets {
		if !strings.Contains(command, target) {
			return "", false
		}
	}
	for _, target := range targets {
		command = strings.ReplaceAll(command, target, targetPlaceholder)
	}
	return scrubSecrets(command)
}

// CommandTool names the tool a command runs: its first word that is not a
// variable assignment. Tactics are stored and looked up under this name.
func CommandTool(command string) string {
	words, _ := commandWords(command)
	for _, w := range words {
		if !assignmentWord.MatchString(w.text) {
			return w.text
		}
	}
	return ""
}
