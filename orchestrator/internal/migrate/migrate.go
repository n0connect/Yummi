// Package migrate brings databases of earlier releases up to the current schema.
package migrate

import (
	"database/sql"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// AddColumn adds a column to a table that may already have it. SQLite has no ADD
// COLUMN IF NOT EXISTS, so "duplicate column name" is the normal outcome on a
// current database; anything else means the schema is not what the program needs.
func AddColumn(db *sql.DB, table, definition string) error {
	_, err := db.Exec("ALTER TABLE " + table + " ADD COLUMN " + definition)
	if err == nil || strings.Contains(err.Error(), "duplicate column name") {
		return nil
	}
	return apperr.Wrap(apperr.StoreSchema, err, "add column %s.%s", table, definition)
}
