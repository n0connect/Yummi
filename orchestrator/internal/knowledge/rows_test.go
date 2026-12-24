package knowledge

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// A damaged record must neither hide the others nor vanish without a word.
func TestDamagedRowsAreSkippedAndLogged(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	logging.Setup(&log, slog.LevelInfo)

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"nmap -sV", "nmap -p-", "nmap -A"} {
		if err := store.RecordTactic(context.Background(), pattern, "success", []string{"scan"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, damage := range []string{
		`UPDATE procedural_memory SET hit_count='not a number' WHERE command_pattern='nmap -p-'`,
		`UPDATE procedural_memory SET context_tags='["scan"' WHERE command_pattern='nmap -A'`,
	} {
		if _, err := db.Exec(damage); err != nil {
			t.Fatal(err)
		}
	}

	tags := map[string]int{}
	for _, tactic := range store.ListTactics("nmap", 10) {
		tags[tactic.CommandPattern] = len(tactic.ContextTags)
	}
	if len(tags) != 2 || tags["nmap -sV"] != 1 || tags["nmap -A"] != 0 {
		t.Fatalf("tactics and their number of tags = %v", tags)
	}
	for _, line := range []string{"a damaged row was skipped", "a damaged column was left empty", apperr.StoreRead.ID()} {
		if !strings.Contains(log.String(), line) {
			t.Errorf("the log does not say %q:\n%s", line, &log)
		}
	}
}
