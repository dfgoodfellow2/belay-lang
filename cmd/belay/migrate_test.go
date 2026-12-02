package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const legacyMigrateSource = `fn f(n: Int) -> Int
{
  if n < 0 {
    -1
  } else {
    1
  }
}
`

func TestMigrateCLIDryRunPrintsDiff(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.belay")
	if err := os.WriteFile(path, []byte(withModuleHeader(path, legacyMigrateSource)), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"migrate", path}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "+  when is_less_than(n, 0) {") {
		t.Fatalf("diff missing the rewritten when:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "1 if/else rewritten") {
		t.Fatalf("report missing count: %s", stderr.String())
	}
	// Dry run must not modify the file.
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != withModuleHeader(path, legacyMigrateSource) {
		t.Fatal("dry run modified the file")
	}
}

func TestMigrateCLIWriteIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.belay")
	if err := os.WriteFile(path, []byte(withModuleHeader(path, legacyMigrateSource)), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"migrate", "-w", path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("first -w exit = %d: %s", code, stderr.String())
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), "when is_less_than(n, 0)") {
		t.Fatalf("migrated file missing when-form:\n%s", first)
	}
	// The migrated file checks clean.
	var checkOut, checkErr bytes.Buffer
	if code := run([]string{"check", path}, strings.NewReader(""), &checkOut, &checkErr); code != 0 {
		t.Fatalf("check on migrated file = %d: %s", code, checkErr.String())
	}
	// A second pass is a no-op.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"migrate", "-w", path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("second -w exit = %d: %s", code, stderr.String())
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != string(first) {
		t.Fatalf("second pass changed the file:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
	if !strings.Contains(stderr.String(), "0 if/else rewritten") {
		t.Fatalf("second pass report = %s, want 0 rewritten", stderr.String())
	}
}
