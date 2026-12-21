package main

// The {TMP} corpus-runner placeholder: a sidecar arg carrying it is expanded
// to the OS temp dir when the runner prepares the invocation, so a fixture
// that needs a scratch file pins a path that is absolute ON THE HOST — on
// Windows a literal `/tmp/x.sqlite` is rooted but NOT absolute
// (filepath.IsAbs false), which is exactly how the windows smoke's
// pg_dsn_missing_refusal ended up E_WORLD before the DSN gate could fire
// E_SECRET_MISSING.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExpandTmpArgs pins the substitution itself: the placeholder becomes the
// OS temp dir, every other arg passes through byte for byte, and — on any
// platform where os.TempDir is absolute (Windows and POSIX alike) — the
// expanded path IS absolute, which is the property the db-path gate needs.
func TestExpandTmpArgs(t *testing.T) {
	got := expandTmpArgs([]string{"--db-path", "{TMP}/scratch.sqlite", "--foreign", "go.postgres=./belay-db-pg"})
	want := []string{"--db-path", filepath.Join(os.TempDir(), "scratch.sqlite"), "--foreign", "go.postgres=./belay-db-pg"}
	if len(got) != len(want) {
		t.Fatalf("expandTmpArgs = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expandTmpArgs[%d] = %q, want %q (full %q)", i, got[i], want[i], got)
		}
	}
	if filepath.IsAbs(os.TempDir()) && !filepath.IsAbs(got[1]) {
		t.Fatalf("expanded --db-path %q is not absolute; the gate would refuse it before its own check", got[1])
	}
	unchanged := expandTmpArgs([]string{"--route", "/items"})
	if unchanged[0] != "--route" || unchanged[1] != "/items" || len(unchanged) != 2 {
		t.Fatalf("args without the placeholder must pass through: %q", unchanged)
	}
}

// TestCorpusTmpPlaceholderDBPathFixture pins the windows finding through the
// runner: the pg_dsn_missing_refusal project fixture — whose sidecar now pins
// `--db-path {TMP}/pg_dsn_missing_refusal.sqlite` — resolves the DSN gate far
// enough to refuse E_SECRET_MISSING at run, not E_WORLD.
func TestCorpusTmpPlaceholderDBPathFixture(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "redteam", "pg_dsn_missing_refusal")
	sources, err := projectFixtureSources(root)
	if err != nil {
		t.Fatalf("project sources: %v", err)
	}
	rec := runCorpusExpectation(filepath.Join(root, "run.expect"), "pg_dsn_missing_refusal/run.expect", sources, 1)
	if rec.Verdict != testPass {
		t.Fatalf("record = %+v, want pass (the {TMP} db-path must reach the DSN gate)", rec)
	}
	if !strings.Contains(rec.Reason, "E_SECRET_MISSING") {
		t.Fatalf("reason = %q, want the pinned E_SECRET_MISSING refusal", rec.Reason)
	}
}
