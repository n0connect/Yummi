package knowledge

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/database"
)

func fileStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "knowledge.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s, err := NewStore(db)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return s, db
}

// mixedVectors are what each record of a kind is searched by, against the query
// {1,0}: two equal best ones, a weaker one, one under every floor, one of another
// length and one of another model.
var mixedVectors = []struct {
	name, model string
	vector      []float32
}{
	{"equal-old", "m", []float32{1, 0}},
	{"equal-new", "m", []float32{1, 0}},
	{"weaker", "m", []float32{0.8, 0.6}},
	{"unrelated", "m", []float32{0.1, 0.995}},
	{"length", "m", []float32{1, 0, 0}},
	{"foreign", "other", []float32{1, 0}},
}

func saveVector(t *testing.T, s *Store, table, id, model string, vector []float32) {
	t.Helper()
	if err := s.SaveEmbedding(context.Background(), table, id, model, vector); err != nil {
		t.Fatalf("SaveEmbedding: %v", err)
	}
}

func TestVectorSearchesRankAMixedSet(t *testing.T) {
	s, db := fileStore(t)
	ctx := context.Background()
	query := []float32{1, 0}

	for i, m := range mixedVectors {
		if err := s.RecordContext(ctx, PersistentContext{ID: "c-" + m.name, SessionID: "s", Key: m.name, Value: "v"}); err != nil {
			t.Fatalf("RecordContext: %v", err)
		}
		if _, err := db.Exec(`UPDATE persistent_context SET updated_at=? WHERE id=?`, 100+i, "c-"+m.name); err != nil {
			t.Fatalf("set time: %v", err)
		}
		saveVector(t, s, "persistent_context", "c-"+m.name, m.model, m.vector)

		if err := s.RecordFinding(ctx, Finding{ID: "f-" + m.name, SessionID: "s", Severity: "low", Title: m.name}); err != nil {
			t.Fatalf("RecordFinding: %v", err)
		}
		saveVector(t, s, "findings", "f-"+m.name, m.model, m.vector)

		if err := s.RecordTactic(ctx, "probe --"+m.name, OutcomeWorked, nil, ""); err != nil {
			t.Fatalf("RecordTactic: %v", err)
		}
	}
	// A failed tactic that matches fully ranks under a weaker one that worked.
	if err := s.RecordTactic(ctx, "probe --failed", "failed", nil, ""); err != nil {
		t.Fatalf("RecordTactic: %v", err)
	}
	for _, tac := range s.ListTactics("probe", 20) {
		model, vector := "m", query
		for _, m := range mixedVectors {
			if tac.CommandPattern == "probe --"+m.name {
				model, vector = m.model, m.vector
			}
		}
		saveVector(t, s, "procedural_memory", tac.ID, model, vector)
	}

	contexts, err := s.NearestContexts(ctx, "m", query, "s", 10)
	if err != nil {
		t.Fatalf("NearestContexts: %v", err)
	}
	var got []string
	for _, pc := range contexts {
		got = append(got, pc.Key)
	}
	if want := []string{"equal-new", "equal-old", "weaker"}; !slices.Equal(got, want) {
		t.Fatalf("contexts = %v, want %v", got, want)
	}

	findings, err := s.NearestFindings(ctx, "m", query, "s", 10)
	if err != nil {
		t.Fatalf("NearestFindings: %v", err)
	}
	got = nil
	for _, f := range findings {
		got = append(got, f.Title)
	}
	assertEqualPairThen(t, got, "weaker")

	tactics, err := s.NearestTactics(ctx, "m", query, "probe", 10)
	if err != nil {
		t.Fatalf("NearestTactics: %v", err)
	}
	got = nil
	for _, tac := range tactics {
		got = append(got, tac.CommandPattern[len("probe --"):])
	}
	assertEqualPairThen(t, got, "weaker", "failed")

	if limited, err := s.NearestContexts(ctx, "m", query, "s", 1); err != nil || len(limited) != 1 || limited[0].Key != "equal-new" {
		t.Fatalf("limit 1 = %+v, %v", limited, err)
	}
}

// assertEqualPairThen expects the two equal best records in either order, which
// no search but that of notes defines, followed by rest.
func assertEqualPairThen(t *testing.T, got []string, rest ...string) {
	t.Helper()
	if len(got) != 2+len(rest) {
		t.Fatalf("got %v, want the equal pair then %v", got, rest)
	}
	pair := slices.Sorted(slices.Values(got[:2]))
	if !slices.Equal(pair, []string{"equal-new", "equal-old"}) || !slices.Equal(got[2:], rest) {
		t.Fatalf("got %v, want the equal pair then %v", got, rest)
	}
}
