package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// P9-TP-y: the verb validates the pin spelling before generation. The escape is
// refused with a diagnostic naming the declared string, and nothing is written
// outside the source directory.
func TestPinVerbRefusesEscapingPath(t *testing.T) {
	dir := t.TempDir()
	src := `module orders exposing (boot, bump)

enum Msg {
  Bump(n: Int)
}

enum Err {
  Bad
}

type Desk {
  open: Int
}

fn boot() -> Desk
{
  Desk(open: 0)
}

fn bump(d: Desk, n: Int) -> Result<Desk, Err>
{
  Result.ok(d)
}

runloop loop
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state Desk
  init boot()
  pin "../escape.pin"
{
  when Msg.Bump(n) -> bump(desk, n)
}
`
	source := filepath.Join(dir, "orders.belay")
	if err := os.WriteFile(source, []byte(src), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	events := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(events, []byte(`{"variant":"Bump","fields":{"n":1}}`+"\n"), 0o644); err != nil {
		t.Fatalf("write events: %v", err)
	}
	code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source)
	if code != 2 {
		t.Fatalf("pin --update exit = %d, want 2 (stderr %q)", code, stderr)
	}
	for _, want := range []string{"E_PIN_MALFORMED", "../escape.pin", "escapes the source directory"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("refusal missing %q:\n%s", want, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.pin")); !os.IsNotExist(err) {
		t.Fatalf("escape.pin was written outside the source directory: %v", err)
	}
}
