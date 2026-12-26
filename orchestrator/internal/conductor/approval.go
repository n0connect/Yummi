package conductor

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jellydator/ttlcache/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// PendingProposal represents a proposal waiting for user approval.
type PendingProposal struct {
	SessionID string    `json:"session_id"`
	Proposal  Proposal  `json:"proposal"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ApprovalStore keeps approval-required proposals in memory with fixed TTL.
type ApprovalStore struct {
	ttl   time.Duration
	cache *ttlcache.Cache[string, PendingProposal]
}

// DefaultApprovalTTL is how long a proposal waits for the operator.
const DefaultApprovalTTL = 20 * time.Minute

// NewApprovalStore creates a new in-memory proposal approval store. A ttl of 0
// means DefaultApprovalTTL.
func NewApprovalStore(ttl time.Duration) *ApprovalStore {
	if ttl <= 0 {
		ttl = DefaultApprovalTTL
	}
	cache := ttlcache.New[string, PendingProposal](
		ttlcache.WithTTL[string, PendingProposal](ttl),
		ttlcache.WithDisableTouchOnHit[string, PendingProposal](),
	)
	return &ApprovalStore{
		ttl:   ttl,
		cache: cache,
	}
}

// Put saves a proposal under a session.
func (s *ApprovalStore) Put(sessionID string, proposal Proposal) {
	if s == nil || proposal.ID == "" {
		return
	}
	now := time.Now().UTC()
	pending := PendingProposal{
		SessionID: sessionID,
		Proposal:  proposal,
		CreatedAt: now,
		ExpiresAt: now.Add(s.ttl),
	}
	s.cache.Set(s.key(sessionID, proposal.ID), pending, s.ttl)
}

// Approve marks a proposal approved and removes it from the pending store.
func (s *ApprovalStore) Approve(sessionID, proposalID string) (PendingProposal, error) {
	return s.take(sessionID, proposalID)
}

// Reject removes a pending proposal so it cannot be approved later.
func (s *ApprovalStore) Reject(sessionID, proposalID string) (PendingProposal, error) {
	return s.take(sessionID, proposalID)
}

func (s *ApprovalStore) take(sessionID, proposalID string) (PendingProposal, error) {
	if s == nil {
		return PendingProposal{}, apperr.New(apperr.ProposalsUnavailable, "approval store not configured")
	}
	item, ok := s.cache.GetAndDelete(s.key(sessionID, proposalID))
	if !ok || item == nil || item.IsExpired() {
		return PendingProposal{}, apperr.New(apperr.ProposalNotFound, "proposal not found")
	}
	return item.Value(), nil
}

// OwnerSession reports which session currently owns an unexpired proposalID, if any.
// Used to distinguish a cross-session request from a missing/expired proposal
// without exposing the proposal's command or rationale.
func (s *ApprovalStore) OwnerSession(proposalID string) (string, bool) {
	if s == nil || proposalID == "" {
		return "", false
	}
	for _, item := range s.cache.Items() {
		if item.IsExpired() {
			continue
		}
		v := item.Value()
		if v.Proposal.ID == proposalID {
			return v.SessionID, true
		}
	}
	return "", false
}

// PurgeExpired removes expired proposals from memory and returns how many were removed.
func (s *ApprovalStore) PurgeExpired() int {
	if s == nil {
		return 0
	}
	var removed atomic.Int64
	unsub := s.cache.OnEviction(func(_ context.Context, reason ttlcache.EvictionReason, _ *ttlcache.Item[string, PendingProposal]) {
		if reason == ttlcache.EvictionReasonExpired {
			removed.Add(1)
		}
	})
	s.cache.DeleteExpired()
	unsub()
	return int(removed.Load())
}

// Purge is an alias for PurgeExpired; kept for API symmetry with List.
func (s *ApprovalStore) Purge() int {
	return s.PurgeExpired()
}

// List returns all unexpired pending proposals for the given session.
// Returns an empty slice when the store is nil or no match is found.
func (s *ApprovalStore) List(sessionID string) []PendingProposal {
	if s == nil {
		return nil
	}
	out := make([]PendingProposal, 0)
	for _, item := range s.cache.Items() {
		if item.IsExpired() {
			continue
		}
		v := item.Value()
		if v.SessionID == sessionID {
			out = append(out, v)
		}
	}
	return out
}

func (s *ApprovalStore) key(sessionID, proposalID string) string {
	return sessionID + ":" + proposalID
}

// StartPurger runs a background goroutine that calls PurgeExpired on the given
// interval. It stops when ctx is cancelled. Call this once from main.
func (s *ApprovalStore) StartPurger(ctx context.Context, interval time.Duration) {
	if s == nil || interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if n := s.PurgeExpired(); n > 0 {
					slog.Info("approval store: purged expired proposals", "count", n)
				}
			}
		}
	}()
}
