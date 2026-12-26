package knowledge

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// storedTactic is a row of procedural memory as it is on disk, not scrubbed.
type storedTactic struct {
	id, tool, pattern, outcome string
	hits, lastUsed             int64
	changed                    bool
}

// scrubStoredTactics rewrites rows of earlier releases that still hold a target
// or a credential. Rows that become the same tactic are merged, and a row that
// cannot be scrubbed is removed. A vector of a rewritten row was made from the
// old text, so it goes too; the next use of the tactic makes a new one.
func (s *Store) scrubStoredTactics(ctx context.Context) error {
	const operation = "scrub stored tactics"
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,tool,command_pattern,outcome,hit_count,last_used_at FROM procedural_memory ORDER BY created_at`)
	if err != nil {
		return apperr.Wrap(apperr.StoreRead, err, operation)
	}
	stored, err := readRows(rows, operation, func(rows *sql.Rows, _ ...any) (storedTactic, error) {
		var t storedTactic
		err := rows.Scan(&t.id, &t.tool, &t.pattern, &t.outcome, &t.hits, &t.lastUsed)
		return t, err
	})
	if err != nil {
		return err
	}

	var kept []*storedTactic
	var removed []string
	same := make(map[[3]string]*storedTactic, len(stored))
	for _, row := range stored {
		pattern, ok := scrubTarget(row.pattern)
		if !ok {
			removed = append(removed, row.id)
			continue
		}
		row.changed = pattern != row.pattern
		row.pattern = pattern
		if strings.Contains(row.tool, "=") {
			row.tool, row.changed = CommandTool(pattern), true
		}
		key := [3]string{row.tool, row.pattern, row.outcome}
		if first, ok := same[key]; ok {
			first.hits += row.hits
			first.lastUsed = max(first.lastUsed, row.lastUsed)
			first.changed = true
			removed = append(removed, row.id)
			continue
		}
		same[key] = &row
		kept = append(kept, &row)
	}
	return s.rewriteTactics(ctx, kept, removed)
}

func (s *Store) rewriteTactics(ctx context.Context, kept []*storedTactic, removed []string) error {
	const operation = "rewrite stored tactics"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, operation)
	}
	defer func() { _ = tx.Rollback() }() // does nothing after a commit

	var failed error
	run := func(query string, args ...any) {
		if failed == nil {
			_, failed = tx.ExecContext(ctx, query, args...)
		}
	}
	const dropVector = `DELETE FROM embeddings WHERE source_table='procedural_memory' AND source_id=?`
	changed := len(removed)
	for _, id := range removed {
		run(dropVector, id)
		run(`DELETE FROM procedural_memory WHERE id=?`, id)
	}
	for _, t := range kept {
		if !t.changed {
			continue
		}
		changed++
		run(dropVector, t.id)
		run(`UPDATE procedural_memory SET tool=?, command_pattern=?, hit_count=?, last_used_at=? WHERE id=?`,
			t.tool, t.pattern, t.hits, t.lastUsed, t.id)
	}
	if failed == nil {
		failed = tx.Commit()
	}
	if failed != nil {
		return apperr.Wrap(apperr.StoreWrite, failed, operation)
	}
	if changed > 0 {
		slog.Info("knowledge: stored tactics were scrubbed", "rows", changed)
	}
	return nil
}
