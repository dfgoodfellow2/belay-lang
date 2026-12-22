package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestRepoMapGenerated keeps docs/REPO-MAP.md from drifting: the checked-in
// file must be byte-identical to `belay map --stdout`. The test is the same
// never-drift contract as TestReferencesGenerated.
func TestRepoMapGenerated(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	want := runMapOutput(t, []string{"--stdout", "--root", root})

	path := filepath.Join(root, "docs", "REPO-MAP.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != want {
		t.Fatalf("%s is stale; regenerate it with:\n  go run ./cmd/belay map", path)
	}
}

// TestRepoMapDeterministic pins the map's central contract: the same tree
// renders the same bytes. Two full regenerations must agree exactly.
func TestRepoMapDeterministic(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	args := []string{"--stdout", "--root", root}
	first := runMapOutput(t, args)
	second := runMapOutput(t, args)
	if first != second {
		t.Fatal("belay map is not deterministic: two runs on the same tree produced different bytes")
	}
}

// TestRepoMapBudget keeps the map a routing surface, not a dump: the emitted
// document must stay under the line budget and its ~4K-token estimate.
func TestRepoMapBudget(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	out := runMapOutput(t, []string{"--stdout", "--root", root})
	lines := strings.Count(out, "\n")
	if lines > repoMapMaxLines {
		t.Fatalf("repo map is %d lines, over the %d-line budget", lines, repoMapMaxLines)
	}
	if tokens := (len(out) + 3) / 4; tokens > 4000 {
		t.Fatalf("repo map is ~%d tokens (%d bytes), over the 4000-token budget", tokens, len(out))
	}
}

// runMapOutput invokes the real command and returns stdout. Failures are
// fatal because every caller is asserting on successful output.
func runMapOutput(t *testing.T, args []string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := runMap(args, &stdout, &stderr); code != 0 {
		t.Fatalf("runMap(%v) exit %d; stderr: %s", args, code, stderr.String())
	}
	return stdout.String()
}
