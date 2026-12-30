package knowledge

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// MaxSessionContexts caps the persistent notes one engagement may hold. The cap
// is what keeps the MEMORY block bounded over a long task, so it is enforced
// here, not left to the prompt.
const MaxSessionContexts = 200

// ErrMemoryFull is returned by RecordContext when a session is at
// MaxSessionContexts. Callers relay it to the model with the way out: forget a
// stale key, then retry.
var ErrMemoryFull = apperr.New(apperr.MemoryFull, "session memory is full")

// Store owns the world-model tables.
type Store struct {
	mu         sync.RWMutex // guards the embedder and its model
	embedder   Embedder     // optional; set via SetEmbedder / SetAsyncEmbedder
	embedModel string
	asyncEmbed bool
	embedSem   chan struct{} // bounds background embedding goroutines
	db         *sql.DB
}

// NewStore creates a knowledge store on a database that database.Open has prepared.
func NewStore(db *sql.DB) (*Store, error) {
	s := &Store{db: db, embedSem: make(chan struct{}, 4)}
	if err := s.scrubStoredTactics(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}

// sourceOperator marks what the operator entered, and the verdict on it.
const sourceOperator = "manual"

// RecordFinding stores a finding.
//
// What the operator enters is a record of its own, and nothing that the agent says
// changes it. The agent reports one finding several times (a specialist, its parent, a
// resumed run), so its claims with the same title about the same target share a record.
func (s *Store) RecordFinding(ctx context.Context, f Finding) error {
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	if f.CreatedAt == 0 {
		f.CreatedAt = time.Now().Unix()
	}
	if f.Source == "" {
		f.Source = sourceOperator
	}
	if f.Verdict == "" {
		f.Verdict = "candidate"
		if f.Source == sourceOperator {
			f.Verdict = sourceOperator
		}
	}
	stored, changed, err := s.writeFinding(ctx, f)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "record finding")
	}
	if !changed {
		return nil
	}
	s.embedAndSave(ctx, "findings", stored.ID, strings.TrimSpace(stored.Title+" "+stored.Description+" "+stored.Evidence))
	return nil
}

// writeFinding stores f, or puts it in the place of the claim it repeats, and returns
// the record as it then stands. changed is false when the earlier claim is the better one.
func (s *Store) writeFinding(ctx context.Context, f Finding) (stored Finding, changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Finding{}, false, err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after the commit

	known, repeated, err := repeatedClaim(ctx, tx, f)
	switch {
	case err != nil:
		return Finding{}, false, err
	case repeated && !supersedes(f, known):
		return known, false, nil
	case repeated:
		// The claim is taken over whole: the severity of one never stands with the
		// proof of another.
		f.ID, f.CreatedAt = known.ID, known.CreatedAt
		if f.Description == "" {
			f.Description = known.Description
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE findings SET severity=?, description=?, evidence=?, source=?, verdict=?, oracle_kind=?, task_id=? WHERE id=?`,
			f.Severity, f.Description, f.Evidence, f.Source, f.Verdict, f.OracleKind, nullStr(f.TaskID), f.ID)
	default:
		_, err = tx.ExecContext(ctx,
			`INSERT INTO findings(id,session_id,target_id,target,severity,title,description,evidence,source,verdict,oracle_kind,task_id,created_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.ID, f.SessionID, nullStr(f.TargetID), f.Target, f.Severity, f.Title, f.Description, f.Evidence, f.Source, f.Verdict, f.OracleKind, nullStr(f.TaskID), f.CreatedAt)
	}
	if err != nil {
		return Finding{}, false, err
	}
	return f, true, tx.Commit()
}

// repeatedClaim returns the agent's earlier claim that f repeats.
func repeatedClaim(ctx context.Context, tx *sql.Tx, f Finding) (Finding, bool, error) {
	if f.Source == sourceOperator {
		return Finding{}, false, nil
	}
	rows, err := tx.QueryContext(ctx,
		"SELECT "+findingColumns+` FROM findings p
		 WHERE p.session_id=? AND LOWER(TRIM(p.title))=LOWER(TRIM(?)) AND p.target=? AND p.source<>?
		 ORDER BY p.created_at DESC LIMIT 1`, f.SessionID, f.Title, f.Target, sourceOperator)
	if err != nil {
		return Finding{}, false, err
	}
	found, err := ReadRows(rows, "read repeated finding", scanFinding)
	if err != nil || len(found) == 0 {
		return Finding{}, false, err
	}
	return found[0], true, nil
}

// supersedes reports whether claim f may take the place of known: it is better proven,
// or as well proven and newer. A claim without evidence does not replace one with it.
func supersedes(f, known Finding) bool {
	if a, b := proof(f), proof(known); a != b {
		return a > b
	}
	return f.Evidence != "" || known.Evidence == ""
}

// proof ranks how well a claim of the agent is proven.
func proof(f Finding) int {
	switch f.Verdict {
	case "verified":
		return 2
	case "candidate":
		return 1
	default:
		return 0
	}
}

// ListFindings returns a session's findings, newest first.
func (s *Store) ListFindings(sessionID string) []Finding {
	rows, err := s.db.Query(
		"SELECT "+findingColumns+" FROM findings p WHERE session_id=? ORDER BY created_at DESC", sessionID)
	return listRows(rows, err, "list findings", scanFinding)
}

// CreateTarget stores an in-scope target.
func (s *Store) CreateTarget(ctx context.Context, t Target) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.CreatedAt == 0 {
		t.CreatedAt = time.Now().Unix()
	}
	inScope := 0
	if t.InScope {
		inScope = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO targets(id,session_id,value,in_scope,notes,created_at) VALUES(?,?,?,?,?,?)`,
		t.ID, t.SessionID, t.Value, inScope, t.Notes, t.CreatedAt)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "create target")
	}
	return nil
}

// ListTargets returns a session's targets, oldest first.
func (s *Store) ListTargets(sessionID string) []Target {
	rows, err := s.db.Query(
		`SELECT id,session_id,value,in_scope,COALESCE(notes,''),created_at
		 FROM targets WHERE session_id=? ORDER BY created_at`, sessionID)
	return listRows(rows, err, "list targets", scanTarget)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// RecordContext stores or updates a persistent memory element for the session.
func (s *Store) RecordContext(ctx context.Context, pc PersistentContext) error {
	pc.SessionID = strings.TrimSpace(pc.SessionID)
	pc.Key = strings.TrimSpace(pc.Key)
	pc.Value = strings.TrimSpace(pc.Value)
	if pc.SessionID == "" || pc.Key == "" || pc.Value == "" {
		return apperr.New(apperr.NoteInvalid, "record context: session_id, key, and value are required")
	}
	if len([]rune(pc.Key)) > 200 || len([]rune(pc.Value)) > 65536 {
		return apperr.New(apperr.NoteInvalid, "record context: key or value exceeds limit")
	}
	if pc.ID == "" {
		if existing, ok := s.FindContext(pc.SessionID, pc.Key); ok {
			pc.ID = existing.ID
			pc.CreatedAt = existing.CreatedAt
		} else if len(s.ListContexts(pc.SessionID)) >= MaxSessionContexts {
			return fmt.Errorf("record context: %w (%d notes)", ErrMemoryFull, MaxSessionContexts)
		}
	}
	if pc.ID == "" {
		pc.ID = uuid.NewString()
	}
	now := time.Now().Unix()
	if pc.CreatedAt == 0 {
		pc.CreatedAt = now
	}
	pc.UpdatedAt = now
	if pc.Origin == "" {
		pc.Origin = "agent"
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO persistent_context(id,session_id,key,value,origin,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET
		   value=excluded.value,
		   origin=excluded.origin,
		   updated_at=excluded.updated_at`,
		pc.ID, pc.SessionID, pc.Key, pc.Value, pc.Origin, pc.CreatedAt, pc.UpdatedAt)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "record context")
	}
	s.embedAndSave(ctx, "persistent_context", pc.ID, strings.TrimSpace(pc.Key+" "+pc.Value))
	return nil
}

// DeleteContext implements explicit forgetting for one session/key and removes
// its semantic index entry. Session scoping prevents one engagement from
// deleting another engagement's memory.
func (s *Store) DeleteContext(ctx context.Context, sessionID, key string) error {
	pc, ok := s.FindContext(sessionID, key)
	if !ok {
		return apperr.New(apperr.NoteNotFound, "context %q not found in session %s", key, sessionID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM embeddings WHERE source_table='persistent_context' AND source_id=?`, pc.ID); err != nil {
		_ = tx.Rollback()
		return apperr.Wrap(apperr.StoreWrite, err, "delete context embedding")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM persistent_context WHERE id=? AND session_id=?`, pc.ID, sessionID); err != nil {
		_ = tx.Rollback()
		return apperr.Wrap(apperr.StoreWrite, err, "delete context")
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

// ListContexts returns all persistent contexts for a session.
func (s *Store) ListContexts(sessionID string) []PersistentContext {
	rows, err := s.db.Query(
		"SELECT "+contextColumns+" FROM persistent_context p WHERE session_id=? ORDER BY updated_at DESC", sessionID)
	return listRows(rows, err, "list contexts", scanContext)
}

// FindContext returns the persistent context for (sessionID, key), if any —
// used to update a code map in place instead of duplicating it.
func (s *Store) FindContext(sessionID, key string) (PersistentContext, bool) {
	for _, c := range s.ListContexts(sessionID) {
		if c.Key == key {
			return c, true
		}
	}
	return PersistentContext{}, false
}

// ListAllTactics returns the most-used procedural tactics across all tools.
func (s *Store) ListAllTactics(limit int) []Tactic {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(
		"SELECT "+tacticColumns+" FROM procedural_memory p ORDER BY hit_count DESC, last_used_at DESC LIMIT ?", limit)
	return listRows(rows, err, "list all tactics", scanTactic)
}
