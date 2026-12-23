package main

// Migrations (a): the deployment-lane worked example. Ordered SQL migrations +
// a manifest (schema_migrations) are applied by the deployment's tooling, never
// by the compiler. The evolved DB is then read through the SAME go.sqlite
// foreign and route — no kernel change, no foreign re-hash — with the typed
// mapping carrying the new field.

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// applyMigrations is the deployment applier the doc describes: ensure the
// manifest, skip names already recorded, apply the rest in name order, record
// each in the same transaction. It returns the names newly applied (empty on a
// re-run, which is the re-run-safety claim).
func applyMigrations(t *testing.T, dbPath, dir string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("ensure manifest: %v", err)
	}
	applied := make(map[string]bool)
	rows, err := db.Query("SELECT name FROM schema_migrations")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan manifest: %v", err)
		}
		applied[name] = true
	}
	rows.Close()

	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	sort.Strings(files)
	var newly []string
	for _, f := range files {
		name := filepath.Base(f)
		if applied[name] {
			continue
		}
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatalf("begin %s: %v", name, err)
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			t.Fatalf("apply %s: %v", name, err)
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)",
			name, time.Now().UnixMilli()); err != nil {
			tx.Rollback()
			t.Fatalf("record %s: %v", name, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit %s: %v", name, err)
		}
		newly = append(newly, name)
	}
	return newly
}

func TestMigrationsWorkedExample(t *testing.T) {
	dir := fixture(filepath.Join("redteam", "report_stage", "migrations"))
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	first := applyMigrations(t, dbPath, dir)
	if len(first) != 4 {
		t.Fatalf("first apply = %v, want the four ordered migrations", first)
	}
	// Re-run safety: the manifest skips everything already applied.
	if second := applyMigrations(t, dbPath, dir); len(second) != 0 {
		t.Fatalf("second apply = %v, want none (re-run safe)", second)
	}

	// The evolved row: the backfill set rating = 5 and the mirror wrote it into
	// the JSON the foreign exposes.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open evolved db: %v", err)
	}
	defer db.Close()
	var rating int
	var fields string
	if err := db.QueryRow("SELECT rating, fields FROM students WHERE id = 1").Scan(&rating, &fields); err != nil {
		t.Fatalf("read evolved row: %v", err)
	}
	if rating != 5 {
		t.Fatalf("rating = %d, want 5 (the backfill)", rating)
	}
	if !strings.Contains(fields, `"rating":{"i":5}`) {
		t.Fatalf("fields = %s, want the mirrored rating (004)", fields)
	}

	// The typed mapping gains `rating` and reads the evolved row through the
	// SAME foreign + route. No kernel change, no foreign re-hash.
	src, err := os.ReadFile(filepath.Join(dir, "student_rating.belay"))
	if err != nil {
		t.Fatalf("read mapping source: %v", err)
	}
	program, root := writeDBRepo(t, "student_rating.belay", string(src), "--as")
	bin := belayDBBinary(t)
	// Sealed-at-rest I6: the mapped child seals its fields blob by default,
	// so the harness unlocks the store headlessly (--secrets-key-file); the
	// seal key `db.key` auto-generates into the EMPTY store on this first
	// sealed use (§9.2.1, the postgres.dsn pattern).
	keyFile := dbSealStore(t, root)
	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		"--secrets-key-file", keyFile,
		"--route", "GET /student/:id", "--param", "id=1",
		program)
	if code != 0 {
		t.Fatalf("route exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, `StudentRow{name: "Ada", value: 10, rating: 5}`) {
		t.Fatalf("route stdout = %q, want the evolved typed mapping", stdout)
	}
}
