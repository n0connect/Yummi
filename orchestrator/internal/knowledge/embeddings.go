package knowledge

import (
	"context"
	"database/sql"
	"encoding/binary"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// SetEmbedder configures the store to embed knowledge records synchronously on
// write. Used by tests and synchronous callers.
func (s *Store) SetEmbedder(e Embedder, model string) {
	s.mu.Lock()
	s.embedder = e
	s.embedModel = model
	s.asyncEmbed = false
	s.mu.Unlock()
}

// SetAsyncEmbedder configures the store to embed knowledge records in bounded
// background goroutines so live Ollama HTTP round-trips never block SQLite
// write paths or agent tool turns.
func (s *Store) SetAsyncEmbedder(e Embedder, model string) {
	s.mu.Lock()
	s.embedder = e
	s.embedModel = model
	s.asyncEmbed = true
	s.mu.Unlock()
}

// embedAndSave is a best-effort write-path hook: a failure to embed or save
// is logged and swallowed, never returned to the caller.
func (s *Store) embedAndSave(ctx context.Context, sourceTable, sourceID, text string) {
	s.mu.RLock()
	embedder, model, async := s.embedder, s.embedModel, s.asyncEmbed
	s.mu.RUnlock()
	if embedder == nil {
		return
	}
	run := func(runCtx context.Context) {
		vec, err := embedder.Embed(runCtx, text)
		if err != nil {
			slog.Warn("knowledge: embed-on-write failed (best-effort)", "error", err)
			return
		}
		if err := s.SaveEmbedding(runCtx, sourceTable, sourceID, model, vec); err != nil {
			slog.Warn("knowledge: save embedding failed (best-effort)", "error", err)
		}
	}
	if !async {
		run(ctx)
		return
	}
	select {
	case s.embedSem <- struct{}{}:
		go func() {
			defer func() { <-s.embedSem }()
			bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			run(bgCtx)
		}()
	default:
		// Background embedding queue saturated; skip best-effort embed rather than blocking writes.
	}
}

// defaultSearchLimit applies when a caller of a vector search gives no limit.
const defaultSearchLimit = 5

// minSimilarity is the relevance floor of notes and findings: better to return
// fewer than to fill a quota with unrelated ones.
const minSimilarity = 0.35

// vectorSearch says what differs between the searches over stored vectors.
type vectorSearch[T any] struct {
	operation string // names the search in an error
	table     string // the records' table, and the source_table of their vectors
	columns   string // of a record, under the alias p
	where     string // narrows the records; empty for all
	whereArgs []any
	read      RowReader[T]
	weight    func(T) float64 // scales the similarity; nil leaves it as it is
	recency   func(T) int64   // higher goes first among equal scores; nil keeps the order read
	floor     float64         // a lower score is left out
}

type scoredRecord[T any] struct {
	record T
	score  float64
}

func (v vectorSearch[T]) scored(record T, queryVec, vector []float32) scoredRecord[T] {
	score := cosineSimilarity(queryVec, vector)
	if v.weight != nil {
		score *= v.weight(record)
	}
	return scoredRecord[T]{record, score}
}

// nearest returns up to limit records that have a vector of model, the most
// similar to queryVec first. The result is empty, not an error, when there is
// nothing to rank.
func nearest[T any](ctx context.Context, s *Store, model string, queryVec []float32, limit int, search vectorSearch[T]) ([]T, error) {
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	candidates, err := search.fromDatabase(ctx, s.db, model, queryVec)
	if err != nil {
		return nil, err
	}
	return search.best(candidates, limit), nil
}

func (v vectorSearch[T]) fromDatabase(ctx context.Context, db *sql.DB, model string, queryVec []float32) ([]scoredRecord[T], error) {
	query := "SELECT " + v.columns + ",e.vector FROM embeddings e JOIN " + v.table + " p ON p.id=e.source_id" +
		" WHERE e.source_table=? AND e.model=?"
	if v.where != "" {
		query += " AND " + v.where
	}
	args := append([]any{v.table, model}, v.whereArgs...)
	rows, err := db.QueryContext(ctx, query+" ORDER BY e.created_at DESC LIMIT ?", append(args, procedureCandidateCap)...)
	if err != nil {
		return nil, apperr.Wrap(apperr.StoreRead, err, "%s", v.operation)
	}
	return ReadRows(rows, v.operation, func(rows *sql.Rows, _ ...any) (scoredRecord[T], error) {
		var blob []byte
		record, err := v.read(rows, &blob)
		if err != nil {
			return scoredRecord[T]{}, err
		}
		return v.scored(record, queryVec, decodeVector(blob)), nil
	})
}

func (v vectorSearch[T]) best(candidates []scoredRecord[T], limit int) []T {
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score || v.recency == nil {
			return candidates[i].score > candidates[j].score
		}
		return v.recency(candidates[i].record) > v.recency(candidates[j].record)
	})
	out := make([]T, 0, min(limit, len(candidates)))
	for _, candidate := range candidates {
		if candidate.score < v.floor {
			continue
		}
		out = append(out, candidate.record)
		if len(out) == limit {
			break
		}
	}
	return out
}

// NearestContexts returns a session's persistent contexts, the most similar
// first and the newer first among equals. Those below minSimilarity are omitted.
func (s *Store) NearestContexts(ctx context.Context, model string, queryVec []float32, sessionID string, limit int) ([]PersistentContext, error) {
	return nearest(ctx, s, model, queryVec, limit, vectorSearch[PersistentContext]{
		operation: "nearest contexts", table: "persistent_context", columns: contextColumns,
		where: "p.session_id=?", whereArgs: []any{sessionID},
		read:    scanContext,
		recency: func(pc PersistentContext) int64 { return pc.UpdatedAt },
		floor:   minSimilarity,
	})
}

// SaveEmbedding stores (or replaces, on a repeat save for the same
// source_table/source_id/model) a vector for a knowledge-store row. Errors are
// returned to the caller, who treats a failed save as best-effort (a
// SemanticRetrieval strategy degrades to StructuredRetrieval on any embedding
// gap, never fails the agent loop).
func (s *Store) SaveEmbedding(ctx context.Context, sourceTable, sourceID, model string, vec []float32) error {
	blob := encodeVector(vec)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO embeddings(id,source_table,source_id,model,dim,vector,created_at)
		 VALUES(?,?,?,?,?,?,strftime('%s','now'))
		 ON CONFLICT(source_table,source_id,model) DO UPDATE SET
		   dim=excluded.dim, vector=excluded.vector, created_at=excluded.created_at`,
		uuid.NewString(), sourceTable, sourceID, model, len(vec), blob)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "save embedding")
	}
	return nil
}

// minTacticSimilarity is the floor a candidate's outcome-weighted cosine score
// must clear to be returned at all. Found necessary via live testing: with
// tool="" (semantic retrieval's cross-tool generalization) and a short query
// text (often just a bare tool name, which embeds with little semantic
// signal), NearestTactics used to always pad its result up to `limit` with
// whatever was left over, however unrelated — a query about "dig" could
// surface a stored "cat /etc/passwd" tactic from a completely different task
// just because nothing better was available. Without a floor, "closest
// available" silently substitutes for "actually relevant," polluting the
// model's MEMORY prompt block with cross-session noise. 0.5 is deliberately
// conservative: better to return fewer, genuinely-related results (or none)
// than force-fill with noise.
const minTacticSimilarity = 0.5

// NearestTactics returns up to limit tactics for tool, ranked by cosine
// similarity of their stored embedding to queryVec, weighted by outcomeWeight
// (descending) — the same "a proven approach beats a dead end" preference
// tacticScore applies to the structured-retrieval path, so switching to
// semantic ranking for its cross-tool generalization doesn't silently let a
// merely-similar failed tactic outrank a less-similar worked one. Candidates
// scoring below minTacticSimilarity are dropped rather than used to pad the
// result up to limit — see its doc comment. Tactics with no saved embedding
// for model are excluded. An empty/missing embedding index returns an empty
// slice, not an error — callers (SemanticRetrieval) treat "nothing to rank" as
// a normal, non-fatal case.
func (s *Store) NearestTactics(ctx context.Context, model string, queryVec []float32, tool string, limit int) ([]Tactic, error) {
	search := vectorSearch[Tactic]{
		operation: "nearest tactics", table: "procedural_memory", columns: tacticColumns,
		read:   scanTactic,
		weight: func(t Tactic) float64 { return outcomeWeight(t.Outcome) },
		floor:  minTacticSimilarity,
	}
	// An empty tool is no filter: the gain over StructuredRetrieval is that an
	// nmap tactic can surface for a masscan query.
	if tool != "" {
		search.where, search.whereArgs = "p.tool=?", []any{tool}
	}
	return nearest(ctx, s, model, queryVec, limit, search)
}

// NearestFindings returns a session's findings, the most similar first. Those
// below minSimilarity are omitted.
func (s *Store) NearestFindings(ctx context.Context, model string, queryVec []float32, sessionID string, limit int) ([]Finding, error) {
	return nearest(ctx, s, model, queryVec, limit, vectorSearch[Finding]{
		operation: "nearest findings", table: "findings", columns: findingColumns,
		where: "p.session_id=?", whereArgs: []any{sessionID},
		read:  scanFinding,
		floor: minSimilarity,
	})
}

// cosineSimilarity returns the cosine similarity of a and b in [-1, 1].
// Mismatched dimensions or a zero vector return 0 (treated as "unranked",
// not an error — the caller is a best-effort ranking, not a correctness gate).
func cosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, magA, magB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		magA += float64(a[i]) * float64(a[i])
		magB += float64(b[i]) * float64(b[i])
	}
	if magA == 0 || magB == 0 {
		return 0
	}
	return dot / (math.Sqrt(magA) * math.Sqrt(magB))
}

// encodeVector serializes a float32 slice to a little-endian BLOB.
func encodeVector(vec []float32) []byte {
	buf := make([]byte, 4*len(vec))
	for i, f := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
}

// decodeVector deserializes a little-endian BLOB back to a float32 slice.
func decodeVector(blob []byte) []float32 {
	out := make([]float32, len(blob)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return out
}
