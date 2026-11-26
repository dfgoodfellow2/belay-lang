package main

import (
	"encoding/json"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// decodeErr decodes the single structured diagnostic that a runtime failure
// writes (check failures write a JSON array; runtime failures write one object).
func decodeErr(t *testing.T, stream string) *belayerr.Err {
	t.Helper()
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stream), &e); err != nil {
		t.Fatalf("decode diagnostic %q: %v", stream, err)
	}
	return &e
}

// TestRunDemoHappyPath runs the worked demo fixture through the real driver.
func TestRunDemoHappyPath(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "run", "--seed", "42", fixture("run_demo.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, "Row{id: 1, name: ") {
		t.Fatalf("stdout = %q, want a rendered row", stdout)
	}
	if !strings.Contains(stdout, "/scratch/row.txt") {
		t.Fatalf("stdout = %q, want the fs effect", stdout)
	}
	if !strings.HasSuffix(stdout, "\n10\n") {
		t.Fatalf("stdout = %q, want the rendered final value 10", stdout)
	}
	if got := strings.Count(strings.TrimSuffix(stdout, "\n"), "\n"); got != 7 {
		t.Fatalf("effect lines = %d, want 7\nstdout = %q", got, stdout)
	}
}

// TestRunReproducible proves the same seed produces byte-identical output on
// two separate runs (fresh process state, fresh gym).
func TestRunReproducible(t *testing.T) {
	firstCode, firstOut, firstErr := runCLI(t, "", "run", "--seed", "42", fixture("run_demo.belay"))
	secondCode, secondOut, secondErr := runCLI(t, "", "run", "--seed", "42", fixture("run_demo.belay"))
	if firstCode != 0 || secondCode != 0 {
		t.Fatalf("exits = %d, %d (stderr %q / %q)", firstCode, secondCode, firstErr, secondErr)
	}
	if firstOut != secondOut {
		t.Fatalf("same seed diverged:\nfirst:\n%s\nsecond:\n%s", firstOut, secondOut)
	}
}

// TestRunSeedChangesOutput shows the seed actually drives ScratchDb rows and
// the random stream.
func TestRunSeedChangesOutput(t *testing.T) {
	_, one, errOne := runCLI(t, "", "run", "--seed", "1", fixture("run_demo.belay"))
	_, two, errTwo := runCLI(t, "", "run", "--seed", "2", fixture("run_demo.belay"))
	if errOne != "" || errTwo != "" {
		t.Fatalf("stderr = %q / %q", errOne, errTwo)
	}
	if one == two {
		t.Fatalf("different seeds produced identical output:\n%s", one)
	}
}

// TestRunFuelExitsFour drives an unbounded recursion past a small fuel budget.
func TestRunFuelExitsFour(t *testing.T) {
	path := writeTemp(t, "spin.belay", `fn spin(n: Int) -> Int
{
  spin(n)
}

fn main(db: DbCapability<Int>) -> Int
{
  spin(1)
}
`)
	code, stdout, stderr := runCLI(t, "", "run", "--fuel", "20", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FUEL" {
		t.Fatalf("diagnostic = %s, want E_FUEL", stderr)
	}
}

// TestRunNoMainExitsFour rejects an ambiguous entry point as a runtime error.
func TestRunNoMainExitsFour(t *testing.T) {
	path := writeTemp(t, "no_main.belay", `fn alpha() -> Int
{
  1
}

fn beta() -> Int
{
  2
}
`)
	code, stdout, stderr := runCLI(t, "", "run", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_NO_MAIN" {
		t.Fatalf("diagnostic = %s, want E_NO_MAIN", stderr)
	}
}

// TestRunHolesExitTwo keeps incompleteness on the check side of the exit-code
// split: a hole is a program error (2), not a runtime stop (4).
func TestRunHolesExitTwo(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "run", fixture("holes.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	errs := decodeErrList(t, stderr)
	found := false
	for _, e := range errs {
		if e.Code == "E_HOLE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %s, want E_HOLE", stderr)
	}
}

// TestRunStdin reads a program from standard input like the other commands.
func TestRunStdin(t *testing.T) {
	src := `fn main() -> Int
{
  5
}
`
	code, stdout, stderr := runCLI(t, src, "run")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "5\n" {
		t.Fatalf("stdout = %q, want \"5\\n\"", stdout)
	}
}
