package main

// F4: flags come before the sources. A `--`-flag written after the first
// source argument is not a flag — Go's flag package stops parsing at the first
// non-flag argument, so the invocation would run (or drop the flag) without
// the meaning its own command line states. The source-taking subcommands
// refuse the mis-ordering honestly: exit 2, the offending flag named, the
// corrected form shown, and the program never runs.

import (
	"strings"
	"testing"
)

// TestMisplacedFlagOrderRule pins the dispatch-level detector: the boundary
// rule mirrors Go's flag parser, so a value-taking flag's value never starts
// the sources, and single-dash flags after a source (the accepted
// `build file -o out` convention) are not flagged.
func TestMisplacedFlagOrderRule(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantBad string
		wantOK  bool
	}{
		{"correct order with value", []string{"--events", "e.jsonl", "prog.belay"}, "", false},
		{"correct order attached value", []string{"--seed=3", "prog.belay"}, "", false},
		{"correct order with governed flag", []string{"--no-enforce", "--foreign", "f=bin", "prog.belay"}, "", false},
		{"stdin form", []string{"-w"}, "", false},
		{"two sources correct order", []string{"a.belay", "b.belay"}, "", false},
		{"dash-dash terminator", []string{"--", "prog.belay"}, "", false},
		{"flag after source", []string{"prog.belay", "--events", "e.jsonl"}, "--events", true},
		{"value-bearing flag after source", []string{"prog.belay", "--route", "GET /ping"}, "--route", true},
		{"bool flag after sources", []string{"a.belay", "b.belay", "--obligations"}, "--obligations", true},
		{"single-dash after source accepted", []string{"prog.belay", "-o", "out"}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, bad, ok := misplacedFlag(tc.args)
			if ok != tc.wantOK || bad != tc.wantBad {
				t.Fatalf("misplacedFlag(%q) = (%q, %v), want (%q, %v)",
					tc.args, bad, ok, tc.wantBad, tc.wantOK)
			}
		})
	}
}

// TestReorderFlagsFirstRendersCorrectedForm pins the hint's rendering: the
// trailing `--`-flags move to the front in order, a following non-flag token
// stays with its flag, and a token with spaces is quoted the way a shell
// would.
func TestReorderFlagsFirstRendersCorrectedForm(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"events after source", []string{"prog.belay", "--events", "e.jsonl"}, "--events e.jsonl prog.belay"},
		{"route pattern quoted", []string{"file.belay", "--route", "GET /ping"}, "--route 'GET /ping' file.belay"},
		{"bool flag at end", []string{"prog.belay", "--no-enforce"}, "--no-enforce prog.belay"},
		{"two flags keep order", []string{"prog.belay", "--events", "e.jsonl", "--seed", "3"}, "--events e.jsonl --seed 3 prog.belay"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundary, _, ok := misplacedFlag(tc.args)
			if !ok {
				t.Fatalf("misplacedFlag(%q) found no misplaced flag", tc.args)
			}
			if got := reorderFlagsFirst(tc.args, boundary); got != tc.want {
				t.Fatalf("reorderFlagsFirst = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestFlagsAfterSourceRefused end-to-end: the mis-ordered run is refused with
// exit 2, the honest message, and the corrected form; the correct order
// parses.
func TestFlagsAfterSourceRefused(t *testing.T) {
	code, _, stderr := runCLI(t, "", "run", "prog.belay", "--events", "e.jsonl")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "--events comes after the first source") {
		t.Fatalf("stderr does not name the offending flag:\n%s", stderr)
	}
	if !strings.Contains(stderr, "flags come before the sources") {
		t.Fatalf("stderr missing the honest refusal:\n%s", stderr)
	}
	if !strings.Contains(stderr, "corrected: belay run --events e.jsonl prog.belay") {
		t.Fatalf("stderr missing the corrected form:\n%s", stderr)
	}

	// The correct order parses: a governed-free check of a tiny green program.
	path := writeTemp(t, "tiny.belay", `module tiny exposing ()

fn main () -> Int
{
  0
}
`)
	t.Chdir(t.TempDir()) // keep any artifacts out of the repo
	code, _, stderr = runCLI(t, "", "check", path)
	if code != 0 {
		t.Fatalf("correct order: exit = %d, want 0 (stderr %q)", code, stderr)
	}

	// The same check mis-ordered is refused before the program is read.
	code, _, stderr = runCLI(t, "", "check", path, "--obligations")
	if code != 2 {
		t.Fatalf("mis-ordered check exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "flags come before the sources") {
		t.Fatalf("mis-ordered check missing the refusal:\n%s", stderr)
	}
}
