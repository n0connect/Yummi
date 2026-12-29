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

// RecordFinding stores or deduplicates a finding per (session_id, normalized title).
// If an identical finding already exists in the session, its verdict, oracle kind,
// severity, description, and evidence are upgraded rather than creating duplicate rows.
func (s *Store) RecordFinding(ctx context.Context, f Finding) error {
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	if f.CreatedAt == 0 {
		f.CreatedAt = time.Now().Unix()
	}
	if f.Source == "" {
		f.Source = "manual"
	}
	if f.Verdict == "" {
		if f.Source == "manual" {
			f.Verdict = "manual"
		} else {
			f.Verdict = "candidate"
		}
	}

	// Deduplicate by (session_id, lower(trim(title))): upgrade existing row in place.
	var existingID, existingVerdict, existingEvidence, existingDesc, existingOracle string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, COALESCE(verdict,'candidate'), COALESCE(evidence,''), COALESCE(description,''), COALESCE(oracle_kind,'')
		 FROM findings
		 WHERE session_id=? AND LOWER(TRIM(title))=LOWER(TRIM(?))
		 LIMIT 1`, f.SessionID, f.Title).Scan(&existingID, &existingVerdict, &existingEvidence, &existingDesc, &existingOracle)
	if err == nil && existingID != "" {
		newVerdict := pickHigherVerdict(existingVerdict, f.Verdict)
		newEvidence := existingEvidence
		if len(f.Evidence) > len(newEvidence) || (f.Verdict == "verified" && existingVerdict != "verified" && f.Evidence != "") {
			newEvidence = f.Evidence
		}
		newDesc := existingDesc
		if len(f.Description) > len(newDesc) {
			newDesc = f.Description
		}
		newOracle := existingOracle
		if f.OracleKind != "" && (newOracle == "" || f.Verdict == "verified") {
			newOracle = f.OracleKind
		}
		_, err = s.db.ExecContext(ctx,
			`UPDATE findings
			 SET severity=?, description=?, evidence=?, verdict=?, oracle_kind=?, source=?
			 WHERE id=?`,
			f.Severity, newDesc, newEvidence, newVerdict, newOracle, f.Source, existingID)
		if err != nil {
			return apperr.Wrap(apperr.StoreWrite, err, "update finding")
		}
		s.embedAndSave(ctx, "findings", existingID, strings.TrimSpace(f.Title+" "+newDesc+" "+newEvidence))
		return nil
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO findings(id,session_id,target_id,severity,title,description,evidence,source,verdict,oracle_kind,task_id,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.ID, f.SessionID, nullStr(f.TargetID), f.Severity, f.Title, f.Description, f.Evidence, f.Source, f.Verdict, f.OracleKind, nullStr(f.TaskID), f.CreatedAt)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "record finding")
	}
	s.embedAndSave(ctx, "findings", f.ID, strings.TrimSpace(f.Title+" "+f.Description+" "+f.Evidence))
	return nil
}

func pickHigherVerdict(a, b string) string {
	rank := func(v string) int {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "verified":
			return 4
		case "manual":
			return 3
		case "candidate":
			return 2
		case "unsupported":
			return 1
		default:
			return 0
		}
	}
	if rank(b) >= rank(a) {
		return b
	}
	return a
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
