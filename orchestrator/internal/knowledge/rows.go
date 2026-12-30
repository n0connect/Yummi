package knowledge

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// RowReader reads one record. extra takes the columns a query selects after
// the record's own.
type RowReader[T any] func(rows *sql.Rows, extra ...any) (T, error)

// ReadRows reads all rows and closes them. A damaged row is logged and left
// out, so that it does not hide the others. An error means that reading
// stopped early and the result is incomplete.
func ReadRows[T any](rows *sql.Rows, operation string, read RowReader[T]) ([]T, error) {
	defer func() { _ = rows.Close() }()
	out := make([]T, 0)
	for rows.Next() {
		record, err := read(rows)
		if err != nil {
			slog.Warn("store: a damaged row was skipped", "error", apperr.Wrap(apperr.StoreRead, err, "%s", operation))
			continue
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return out, apperr.Wrap(apperr.StoreRead, err, "%s", operation)
	}
	return out, nil
}

// listRows completes a query for a caller that has no error to return: the
// failure is logged, and the caller gets what could be read. It is nil when the
// query itself failed.
func listRows[T any](rows *sql.Rows, err error, operation string, read RowReader[T]) []T {
	if err != nil {
		slog.Error("knowledge: list failed", "error", apperr.Wrap(apperr.StoreRead, err, "%s", operation))
		return nil
	}
	out, err := ReadRows(rows, operation, read)
	if err != nil {
		slog.Error("knowledge: list is incomplete", "error", err)
	}
	return out
}

// decodeColumn reads a JSON column that only annotates its record. The record
// stays usable without it, so a damaged value is logged and left empty.
func decodeColumn(text string, into any, operation string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := json.Unmarshal([]byte(text), into); err != nil {
		slog.Warn("knowledge: a damaged column was left empty", "error", apperr.Wrap(apperr.StoreRead, err, "%s", operation))
	}
}

// The columns of each record under the alias p, in the order its scanner reads them.
const (
	tacticColumns = `p.id,p.tool,p.command_pattern,p.outcome,COALESCE(p.context_tags,''),COALESCE(p.note,''),
		p.hit_count,p.last_used_at,p.created_at`
	findingColumns = `p.id,p.session_id,COALESCE(p.target_id,''),p.target,p.severity,p.title,COALESCE(p.description,''),
		COALESCE(p.evidence,''),COALESCE(p.source,'manual'),COALESCE(p.verdict,'candidate'),COALESCE(p.oracle_kind,''),
		COALESCE(p.task_id,''),p.created_at`
	contextColumns = `p.id,p.session_id,p.key,p.value,COALESCE(p.origin,'agent'),p.created_at,p.updated_at`
)

func scanTactic(rows *sql.Rows, extra ...any) (Tactic, error) {
	var t Tactic
	var tags string
	err := rows.Scan(append([]any{&t.ID, &t.Tool, &t.CommandPattern, &t.Outcome, &tags, &t.Note,
		&t.HitCount, &t.LastUsedAt, &t.CreatedAt}, extra...)...)
	if err != nil {
		return Tactic{}, err
	}
	// Opening the store rewrites what older versions left in a row. Scrubbing
	// again here keeps a row written since then from handing anything out.
	pattern, ok := scrubTarget(t.CommandPattern)
	if !ok {
		return Tactic{}, apperr.New(apperr.RowCorrupt, "tactic %s holds a target that cannot be removed", t.ID)
	}
	t.CommandPattern = pattern
	decodeColumn(tags, &t.ContextTags, "tags of tactic "+t.ID)
	return t, nil
}

func scanFinding(rows *sql.Rows, extra ...any) (Finding, error) {
	var f Finding
	err := rows.Scan(append([]any{&f.ID, &f.SessionID, &f.TargetID, &f.Target, &f.Severity, &f.Title, &f.Description,
		&f.Evidence, &f.Source, &f.Verdict, &f.OracleKind, &f.TaskID, &f.CreatedAt}, extra...)...)
	return f, err
}

func scanContext(rows *sql.Rows, extra ...any) (PersistentContext, error) {
	var pc PersistentContext
	err := rows.Scan(append([]any{&pc.ID, &pc.SessionID, &pc.Key, &pc.Value, &pc.Origin,
		&pc.CreatedAt, &pc.UpdatedAt}, extra...)...)
	return pc, err
}

func scanTarget(rows *sql.Rows, extra ...any) (Target, error) {
	var t Target
	var inScope int
	err := rows.Scan(append([]any{&t.ID, &t.SessionID, &t.Value, &inScope, &t.Notes, &t.CreatedAt}, extra...)...)
	t.InScope = inScope != 0
	return t, err
}
