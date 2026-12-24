package migrate

import (
	"database/sql"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

func TestAddColumn(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE t (id TEXT); INSERT INTO t VALUES ('old')`); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second run is a restart on an up-to-date database
		if err := AddColumn(db, "t", "origin TEXT NOT NULL DEFAULT 'agent'"); err != nil {
			t.Fatal(err)
		}
	}
	var id, origin string
	if err := db.QueryRow(`SELECT id, origin FROM t`).Scan(&id, &origin); err != nil || id != "old" || origin != "agent" {
		t.Fatalf("row after migration = %q %q (%v)", id, origin, err)
	}
	if err := AddColumn(db, "missing", "x TEXT"); apperr.CodeOf(err) != apperr.StoreSchema {
		t.Fatalf("a missing table has to fail the migration, got %v", err)
	}
}
