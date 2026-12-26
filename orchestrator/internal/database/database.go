// Package database opens the SQLite database that every store shares and brings its
// schema up to date.
package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	_ "github.com/mattn/go-sqlite3" // the driver
	"github.com/pressly/goose/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

//go:embed migrations/*.sql
var migrations embed.FS

// InMemory is the path of a database that lives as long as its connection.
const InMemory = ":memory:"

// Open opens the database at path, creating it when needed, and applies the
// migrations it does not have yet. A database that holds data is copied first.
func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, apperr.Wrap(apperr.StoreOpen, err, "open database")
	}
	// SQLite has one writer, and an in-memory database exists once per connection.
	db.SetMaxOpenConns(1)
	if err := migrate(context.Background(), db, path); err != nil {
		_ = db.Close() // the migration error is the one to report
		return nil, err
	}
	return db, nil
}

func migrate(ctx context.Context, db *sql.DB, path string) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return apperr.Wrap(apperr.StoreSchema, err, "read migrations")
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, files,
		goose.WithGoMigrations(addMissingColumns), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return apperr.Wrap(apperr.StoreSchema, err, "prepare migrations")
	}
	// Asked before goose creates its own table, or every database would look used.
	used, err := hasTables(ctx, db)
	if err != nil {
		return apperr.Wrap(apperr.StoreOpen, err, "read database")
	}
	current, target, err := provider.GetVersions(ctx)
	if err != nil {
		return apperr.Wrap(apperr.StoreSchema, err, "read schema version")
	}
	switch {
	case current > target:
		return apperr.New(apperr.StoreTooNew, "the database has schema %d, this release knows %d", current, target)
	case current == target:
		return nil
	}
	if used && path != InMemory {
		if err := backUp(ctx, db, path, current); err != nil {
			return err
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		return apperr.Wrap(apperr.StoreSchema, err, "migrate from schema %d to %d", current, target)
	}
	return nil
}

func hasTables(ctx context.Context, db *sql.DB) (bool, error) {
	var tables int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables)
	return tables > 0, err
}

// backUp writes a complete copy next to the database. Without one nothing is migrated.
func backUp(ctx context.Context, db *sql.DB, path string, version int64) error {
	copied := fmt.Sprintf("%s.schema-%d.%s.bak", path, version, time.Now().UTC().Format("20060102T150405.000000000"))
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", copied); err != nil {
		return apperr.Wrap(apperr.StoreBackup, err, "back up the database before its migration")
	}
	slog.Info("database backed up before its migration", "backup", copied, "schema", version)
	return nil
}
