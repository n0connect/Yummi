// Package skillcurator drafts candidate skills from successful task
// trajectories, scans them with the same content-layer threat scan skill.LoadDir
// already applies to hand-authored skills, and quarantines them pending
// explicit operator approval. It never writes to the live, loaded skill
// registry itself — that happens only via the REST approval handler, after a
// human decision. Depends on skill (for the Skill type) and threatscan; is
// depended on by agent (via a plain function-value callback, not an import) and api — never the reverse, so there is no
// import cycle with agent.
package skillcurator

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/pubsub"
)

// PendingSkill is one curator-drafted skill awaiting (or past) operator review.
type PendingSkill struct {
	ID               string `json:"id"`
	Status           string `json:"status"` // pending | activating | approved | rejected
	Origin           string `json:"origin"` // provenance tag, matches knowledge.PersistentContext.Origin convention
	TaskID           string `json:"task_id"`
	SessionID        string `json:"session_id"`
	Name             string `json:"name"`
	DraftYAML        string `json:"draft_yaml"`
	Trajectory       string `json:"trajectory"` // JSON: the observations/tactics this draft was derived from
	ThreatScanResult string `json:"threat_scan_result,omitempty"`
	RejectReason     string `json:"reject_reason,omitempty"`
	CreatedAt        int64  `json:"created_at"`
	ResolvedAt       int64  `json:"resolved_at,omitempty"`
}

// Store owns the pending_skills table.
type Store struct {
	db *sql.DB

	subs pubsub.Broker[Event]
}

// Event is broadcast to subscribers whenever a pending skill draft is
// created or its status changes (curator-drafted, approved, rejected, or
// rolled back to pending after a failed activation). Mirrors
// agent.Store.Event's "namespace.status" Type convention exactly, so
// api.HandleEventsWS can forward it over /ws/events the same way it already
// forwards task.* and execution.* events. Fired on every Put/Reject/
// ClaimActivation/CompleteActivation write so the UI never has to poll for
// review-queue changes.
type Event struct {
	Type      string       `json:"type"` // "skill." + PendingSkill.Status, e.g. "skill.pending", "skill.rejected"
	Timestamp int64        `json:"timestamp"`
	Skill     PendingSkill `json:"skill"`
}

// Subscribe registers a new listener for pending-skill lifecycle events.
func (s *Store) Subscribe(buffer int) (int, <-chan Event, error) {
	if buffer <= 0 {
		buffer = 32
	}
	id, ch := s.subs.Subscribe(buffer)
	return id, ch, nil
}

// Unsubscribe removes a listener and closes its channel.
func (s *Store) Unsubscribe(id int) {
	s.subs.Unsubscribe(id)
}

func (s *Store) publish(ps PendingSkill) {
	evt := Event{Type: "skill." + ps.Status, Timestamp: time.Now().Unix(), Skill: ps}
	s.subs.Publish(evt)
}

const schema = `
CREATE TABLE IF NOT EXISTS pending_skills (
    id TEXT PRIMARY KEY,
    status TEXT NOT NULL DEFAULT 'pending',
    origin TEXT NOT NULL DEFAULT 'auto',
    task_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    name TEXT NOT NULL,
    draft_yaml TEXT NOT NULL,
    trajectory TEXT NOT NULL,
    threat_scan_result TEXT,
    reject_reason TEXT,
    created_at INTEGER NOT NULL,
    resolved_at INTEGER
);
CREATE INDEX IF NOT EXISTS idx_pending_skills_status ON pending_skills(status);
CREATE INDEX IF NOT EXISTS idx_pending_skills_task ON pending_skills(task_id);
`

// The columns of a draft, in the order scanPending reads them.
const columns = `id,status,origin,task_id,session_id,name,draft_yaml,trajectory,
	COALESCE(threat_scan_result,''),COALESCE(reject_reason,''),created_at,COALESCE(resolved_at,0)`

// NewStore creates the table and returns interrupted activations to review.
func NewStore(db *sql.DB) (*Store, error) {
	if _, err := db.Exec(schema); err != nil {
		return nil, apperr.Wrap(apperr.StoreSchema, err, "skillcurator schema")
	}
	// A process crash during activation never leaves a false approval.
	// Return the draft to pending so the operator may retry safely.
	if _, err := db.Exec(`UPDATE pending_skills SET status='pending',reject_reason=?,resolved_at=NULL WHERE status='activating'`,
		"activation interrupted by orchestrator restart"); err != nil {
		return nil, apperr.Wrap(apperr.StoreWrite, err, "return interrupted skill activations")
	}
	return &Store{db: db}, nil
}

// Put inserts a pending-skill row. ID and CreatedAt are filled when empty.
func (s *Store) Put(ctx context.Context, ps PendingSkill) error {
	if ps.ID == "" {
		ps.ID = uuid.NewString()
	}
	if ps.CreatedAt == 0 {
		ps.CreatedAt = time.Now().Unix()
	}
	if ps.Status == "" {
		ps.Status = "pending"
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO pending_skills(id,status,origin,task_id,session_id,name,draft_yaml,trajectory,threat_scan_result,reject_reason,created_at,resolved_at)
		 VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,NULLIF(?,0))`,
		ps.ID, ps.Status, ps.Origin, ps.TaskID, ps.SessionID, ps.Name, ps.DraftYAML, ps.Trajectory,
		ps.ThreatScanResult, ps.RejectReason, ps.CreatedAt, ps.ResolvedAt)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "put pending skill")
	}
	s.publish(ps)
	return nil
}

// Get returns a single pending-skill row.
func (s *Store) Get(ctx context.Context, id string) (PendingSkill, bool, error) {
	ps, err := scanPending(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM pending_skills WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return PendingSkill{}, false, nil
	}
	if err != nil {
		return PendingSkill{}, false, apperr.Wrap(apperr.StoreRead, err, "get pending skill")
	}
	return ps, true, nil
}

// List returns pending-skill rows matching status, newest first.
func (s *Store) List(ctx context.Context, status string) ([]PendingSkill, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+columns+` FROM pending_skills WHERE status=? ORDER BY created_at DESC`, status)
	if err != nil {
		return nil, apperr.Wrap(apperr.StoreRead, err, "list pending skills")
	}
	return knowledge.ReadRows(rows, "list pending skills",
		func(rows *sql.Rows, _ ...any) (PendingSkill, error) { return scanPending(rows) })
}

// Reject turns a pending draft down.
func (s *Store) Reject(ctx context.Context, id, reason string) (PendingSkill, error) {
	return s.publishing(s.move(ctx, id, "pending", "rejected", reason, time.Now().Unix()))
}

// ClaimActivation atomically reserves a pending draft for one approval
// request. It is not yet approved: file persistence and registry activation
// must both succeed before CompleteActivation commits the final state.
//
// Deliberately NOT published: "activating" is a transient internal reservation
// invisible to the pending-review list. CompleteActivation publishes the result.
func (s *Store) ClaimActivation(ctx context.Context, id string) (PendingSkill, error) {
	return s.move(ctx, id, "pending", "activating", "", 0)
}

// CompleteActivation commits activating->approved, or rolls it back to
// pending with an operator-visible error when persistence/activation failed.
func (s *Store) CompleteActivation(ctx context.Context, id string, activationErr error) (PendingSkill, error) {
	if activationErr != nil {
		return s.publishing(s.move(ctx, id, "activating", "pending", "activation failed: "+activationErr.Error(), 0))
	}
	return s.publishing(s.move(ctx, id, "activating", "approved", "", time.Now().Unix()))
}

// move changes the status of a draft that is still in status from. The check
// and the write are one statement, so of two racing requests only one wins.
func (s *Store) move(ctx context.Context, id, from, to, reason string, resolvedAt int64) (PendingSkill, error) {
	ps, err := scanPending(s.db.QueryRowContext(ctx,
		`UPDATE pending_skills SET status=?,reject_reason=NULLIF(?,''),resolved_at=NULLIF(?,0)
		 WHERE id=? AND status=? RETURNING `+columns, to, reason, resolvedAt, id, from))
	if errors.Is(err, sql.ErrNoRows) {
		return PendingSkill{}, s.refusal(ctx, id, from)
	}
	if err != nil {
		return PendingSkill{}, apperr.Wrap(apperr.StoreWrite, err, "move pending skill to %s", to)
	}
	return ps, nil
}

// refusal says why no draft with this id was in status from.
func (s *Store) refusal(ctx context.Context, id, from string) error {
	ps, ok, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.New(apperr.PendingSkillNotFound, "pending skill %s not found", id)
	}
	return apperr.New(apperr.PendingSkillConflict, "pending skill %s is not %s (status=%s)", id, from, ps.Status)
}

// publishing announces a change that succeeded and passes it on.
func (s *Store) publishing(ps PendingSkill, err error) (PendingSkill, error) {
	if err == nil {
		s.publish(ps)
	}
	return ps, err
}

func scanPending(row interface{ Scan(dest ...any) error }) (PendingSkill, error) {
	var ps PendingSkill
	err := row.Scan(&ps.ID, &ps.Status, &ps.Origin, &ps.TaskID, &ps.SessionID, &ps.Name,
		&ps.DraftYAML, &ps.Trajectory, &ps.ThreatScanResult, &ps.RejectReason, &ps.CreatedAt, &ps.ResolvedAt)
	return ps, err
}
