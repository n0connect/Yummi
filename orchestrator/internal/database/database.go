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
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3" // the driver
	"github.com/pressly/goose/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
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

const (
	backupMark = ".schema-"
	backupEnd  = ".bak"
)

// backUp writes a complete copy next to the database, for its owner alone. Without
// one nothing is migrated. Only the newest copy is kept: it holds what the stores
// scrub and prune from the database itself.
func backUp(ctx context.Context, db *sql.DB, path string, version int64) error {
	fail := func(err error) error {
		return apperr.Wrap(apperr.StoreBackup, err, "back up the database before its migration")
	}
	earlier, err := backups(path)
	if err != nil {
		return fail(err)
	}
	copied := fmt.Sprintf("%s%s%d.%s%s", path, backupMark, version, time.Now().UTC().Format("20060102T150405.000000000"), backupEnd)
	// SQLite writes into an empty file that exists, and leaves its mode alone.
	file, err := os.OpenFile(copied, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fail(err)
	}
	if err := file.Close(); err != nil {
		return fail(err)
	}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", copied); err != nil {
		_ = os.Remove(copied) // an incomplete copy is none
		return fail(err)
	}
	slog.Info("database backed up before its migration", "backup", copied, "schema", version)
	removeBackups(earlier)
	return nil
}

func backups(path string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	var found []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(path)+backupMark) && strings.HasSuffix(e.Name(), backupEnd) {
			found = append(found, filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
	return found, nil
}

func removeBackups(files []string) (removed int64) {
	for _, file := range files {
		if err := os.Remove(file); err != nil {
			logging.Failure("old database backup not removed", err, "backup", file)
			continue
		}
		removed++
	}
	return removed
}

// PruneBackups removes the copies of db that were made before cutoff, so that data
// past its retention does not live on in them.
func PruneBackups(ctx context.Context, db *sql.DB, cutoff time.Time) (int64, error) {
	var path string
	if err := db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&path); err != nil {
		return 0, apperr.Wrap(apperr.StoreRead, err, "find the database file")
	}
	if path == "" {
		return 0, nil // in memory
	}
	found, err := backups(path)
	if err != nil {
		return 0, apperr.Wrap(apperr.StoreRead, err, "list database backups")
	}
	var old []string
	for _, file := range found {
		if info, err := os.Stat(file); err == nil && info.ModTime().Before(cutoff) {
			old = append(old, file)
		}
	}
	return removeBackups(old), nil
}
