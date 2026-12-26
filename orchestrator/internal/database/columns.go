package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

// Columns that a database of an earlier release may lack. SQLite has no ADD COLUMN IF
// NOT EXISTS, so this migration looks first. A new column gets a numbered SQL file.
var laterColumns = []struct{ table, name, definition string }{
	{"executions", "pinned_ips", "TEXT"},
	{"executions", "mcp_tool", "TEXT"},
	{"executions", "mcp_args", "TEXT"},
	{"findings", "source", "TEXT NOT NULL DEFAULT 'manual'"},
	{"findings", "task_id", "TEXT"},
	{"persistent_context", "origin", "TEXT NOT NULL DEFAULT 'agent'"},
	{"agent_tasks", "checkpoint", "TEXT"},
	{"agent_tasks", "tokens_used", "INTEGER NOT NULL DEFAULT 0"},
	{"agent_tasks", "parent_task_id", "TEXT"},
	{"agent_tasks", "finding_records", "TEXT"},
}

var addMissingColumns = goose.NewGoMigration(2, &goose.GoFunc{
	RunTx: func(ctx context.Context, tx *sql.Tx) error {
		for _, c := range laterColumns {
			var present bool
			if err := tx.QueryRowContext(ctx,
				`SELECT COUNT(*) > 0 FROM pragma_table_info(?) WHERE name = ?`, c.table, c.name).Scan(&present); err != nil {
				return fmt.Errorf("look for %s.%s: %w", c.table, c.name, err)
			}
			if present {
				continue
			}
			if _, err := tx.ExecContext(ctx,
				fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", c.table, c.name, c.definition)); err != nil {
				return fmt.Errorf("add %s.%s: %w", c.table, c.name, err)
			}
		}
		return nil
	},
}, nil)
