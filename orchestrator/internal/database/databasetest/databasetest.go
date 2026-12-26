// Package databasetest gives tests a real database of their own.
package databasetest

import (
	"database/sql"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/database"
)

// New opens an empty in-memory database with the current schema. It ends with the test.
func New(t testing.TB) *sql.DB {
	t.Helper()
	db, err := database.Open(database.InMemory)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
