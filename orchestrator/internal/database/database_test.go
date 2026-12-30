package database_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/database"
	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
)

type column struct {
	name, kind string
	required   bool
	key        int
}

func tablesOf(t *testing.T, db *sql.DB) []string {
	t.Helper()
	return texts(t, db, `SELECT name FROM sqlite_master WHERE type='table'
		AND name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version' ORDER BY name`)
}

func texts(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func columnsOf(t *testing.T, db *sql.DB, table string) []column {
	t.Helper()
	rows, err := db.Query(`SELECT name, type, "notnull", pk FROM pragma_table_info(?) ORDER BY name`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.name, &c.kind, &c.required, &c.key); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// rowOf is the row that fill wrote, limited to the given columns.
func rowOf(t *testing.T, db *sql.DB, table string, columns []column) string {
	t.Helper()
	var parts []string
	for _, c := range columns {
		parts = append(parts, fmt.Sprintf("quote(%q)", c.name))
	}
	return strings.Join(texts(t, db, fmt.Sprintf("SELECT %s FROM %s", strings.Join(parts, "||','||"), table)), ";")
}

// fill writes one row with a value of its own in every column.
func fill(t *testing.T, db *sql.DB, table string, columns []column) {
	t.Helper()
	var names, marks []string
	var values []any
	for i, c := range columns {
		names, marks = append(names, c.name), append(marks, "?")
		switch c.kind {
		case "INTEGER":
			values = append(values, 1000+i)
		case "BLOB":
			values = append(values, []byte{0, 255, byte(i)})
		default:
			values = append(values, fmt.Sprintf("%s.%s ş'\"\n", table, c.name))
		}
	}
	if _, err := db.Exec(fmt.Sprintf("INSERT INTO %s(%s) VALUES(%s)",
		table, strings.Join(names, ","), strings.Join(marks, ",")), values...); err != nil {
		t.Fatalf("fill %s: %v", table, err)
	}
}

func backupsOf(t *testing.T, path string) []string {
	t.Helper()
	found, err := filepath.Glob(path + ".schema-*.bak")
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// writeOld creates a database file as an earlier release left it, with data in every table.
func writeOld(t *testing.T, schemaFile string) (path string, rows map[string]string, columns map[string][]column) {
	t.Helper()
	statements, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "yummi.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(string(statements)); err != nil {
		t.Fatal(err)
	}
	rows, columns = map[string]string{}, map[string][]column{}
	for _, table := range tablesOf(t, db) {
		columns[table] = columnsOf(t, db, table)
		fill(t, db, table, columns[table])
		rows[table] = rowOf(t, db, table, columns[table])
	}
	return path, rows, columns
}

// A database of any earlier release opens with every value it held, in the same shape
// as a new one, and leaves a copy of what it was.
func TestDatabasesOfEarlierReleasesKeepTheirData(t *testing.T) {
	schemas, err := filepath.Glob("testdata/*.sql")
	if err != nil || len(schemas) == 0 {
		t.Fatalf("no earlier schemas: %v", err)
	}
	fresh := databasetest.New(t)
	for _, schemaFile := range schemas {
		t.Run(filepath.Base(schemaFile), func(t *testing.T) {
			path, rows, columns := writeOld(t, schemaFile)

			db, err := database.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()

			if got, want := tablesOf(t, db), tablesOf(t, fresh); !slices.Equal(got, want) {
				t.Errorf("tables = %v, want %v", got, want)
			}
			for _, table := range tablesOf(t, fresh) {
				if got, want := columnsOf(t, db, table), columnsOf(t, fresh, table); !slices.Equal(got, want) {
					t.Errorf("%s has columns %v, a new database has %v", table, got, want)
				}
			}
			backups := backupsOf(t, path)
			if len(backups) != 1 {
				t.Fatalf("backups = %v, want one", backups)
			}
			if info, err := os.Stat(backups[0]); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("backup mode = %v (%v), want one for the owner alone", info.Mode(), err)
			}
			copied, err := sql.Open("sqlite3", backups[0])
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = copied.Close() }()
			for table, want := range rows {
				if got := rowOf(t, db, table, columns[table]); got != want {
					t.Errorf("%s changed:\n got %s\nwant %s", table, got, want)
				}
				if got := rowOf(t, copied, table, columns[table]); got != want {
					t.Errorf("%s differs in the backup:\n got %s\nwant %s", table, got, want)
				}
			}
		})
	}
}

// The operator's findings of an earlier release stay the operator's: none of them turns
// into an unproven claim of the agent.
func TestOperatorFindingsKeepTheirStanding(t *testing.T) {
	statements, err := os.ReadFile("testdata/v1.1.0.sql")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "yummi.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	if _, err := old.Exec(string(statements)); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"manual", "agent"} {
		if _, err := old.Exec(`INSERT INTO findings(id,session_id,severity,title,source,created_at) VALUES(?,'s','high','t',?,1)`, source, source); err != nil {
			t.Fatal(err)
		}
	}

	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	got := texts(t, db, "SELECT id || '=' || verdict FROM findings ORDER BY id")
	if want := []string{"agent=candidate", "manual=manual"}; !slices.Equal(got, want) {
		t.Errorf("verdicts = %v, want %v", got, want)
	}
}

func TestAnUpToDateDatabaseIsNotCopiedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yummi.db")
	for range 3 {
		db, err := database.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
	}
	if backups := backupsOf(t, path); len(backups) != 0 {
		t.Fatalf("a new database was backed up: %v", backups)
	}
}

func TestADatabaseOfANewerReleaseIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yummi.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO goose_db_version(version_id, is_applied) VALUES(9999, 1)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := database.Open(path); apperr.CodeOf(err) != apperr.StoreTooNew {
		t.Fatalf("err = %v, want StoreTooNew", err)
	}
}

// Without a copy the old database stays as it is.
func TestNothingIsMigratedWithoutABackup(t *testing.T) {
	path, rows, columns := writeOld(t, "testdata/first-commit.sql")
	folder := filepath.Dir(path)
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	if db, err := database.Open(path); err == nil {
		_ = db.Close()
		t.Fatal("the database was migrated without a backup")
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for table, want := range rows {
		if got := columnsOf(t, db, table); !slices.Equal(got, columns[table]) {
			t.Errorf("%s was changed to %v", table, got)
		}
		if got := rowOf(t, db, table, columns[table]); got != want {
			t.Errorf("%s = %s, want %s", table, got, want)
		}
	}
}

// A copy holds what is scrubbed and pruned from the database, so it does not stay.
func TestOnlyTheNewestBackupStaysAndRetentionEndsIt(t *testing.T) {
	path, _, _ := writeOld(t, "testdata/first-commit.sql")
	earlier := path + ".schema-0.20260101T000000.000000000.bak"
	unrelated := path + ".mine.bak"
	for _, file := range []string{earlier, unrelated} {
		if err := os.WriteFile(file, []byte("earlier"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	left := backupsOf(t, path)
	if len(left) != 1 || left[0] == earlier {
		t.Fatalf("backups = %v, want only the new one", left)
	}
	for _, step := range []struct {
		cutoff time.Time
		want   int64
	}{{time.Now().Add(-time.Hour), 0}, {time.Now().Add(time.Hour), 1}} {
		if got, err := database.PruneBackups(t.Context(), db, step.cutoff); err != nil || got != step.want {
			t.Fatalf("pruned %d (%v), want %d", got, err, step.want)
		}
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("a file of the operator was removed: %v", err)
	}
}
