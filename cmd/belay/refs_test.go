package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestReferencesGenerated keeps docs/REFERENCES.md from drifting: the
// checked-in file must be byte-identical to `belay refs --stdout`. The test is
// the same never-drift contract as TestBuiltinsMarkdownIsGenerated.
func TestReferencesGenerated(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	want := runRefsOutput(t, []string{"--stdout", "--root", root})

	path := filepath.Join(root, "docs", "REFERENCES.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != want {
		t.Fatalf("%s is stale; regenerate it with:\n  go run ./cmd/belay refs", path)
	}
}

// runRefsOutput invokes the real command and returns stdout. Failures are
// fatal because every caller is asserting on successful output.
func runRefsOutput(t *testing.T, args []string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := runRefs(args, &stdout, &stderr); code != 0 {
		t.Fatalf("runRefs(%v) exit %d; stderr: %s", args, code, stderr.String())
	}
	return stdout.String()
}
