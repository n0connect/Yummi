package knowledge

import (
	"context"
	"path/filepath"
	"testing"
)

func TestWorkedTacticsReturnsOnlyWhatTheCommandsLearned(t *testing.T) {
	s, db := openStoreFile(t, filepath.Join(t.TempDir(), "tactics.db"))
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	for _, r := range []struct{ command, outcome string }{
		{"nmap -sV 10.0.0.5", OutcomeWorked},
		{"nmap -sV 10.0.0.6", OutcomeWorked},
		{"nmap -p- 10.0.0.5", OutcomeWorked}, // the task never ran this one
		{"curl -I http://10.0.0.5", "failed"},
	} {
		if err := s.RecordTactic(ctx, r.command, r.outcome, nil, ""); err != nil {
			t.Fatalf("RecordTactic: %v", err)
		}
	}

	got := s.WorkedTactics([]string{
		"nmap -sV 10.0.0.7", "nmap -sV 10.0.0.8", // one pattern, listed once
		"curl -I http://10.0.0.5", "whoami", "",
	})

	if len(got) != 1 || got[0].CommandPattern != "nmap -sV <TARGET>" || got[0].HitCount != 2 {
		t.Fatalf("tactics = %+v", got)
	}
}
