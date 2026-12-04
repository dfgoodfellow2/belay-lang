package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pinVerbProgram = `module orders exposing (boot, place, paid)

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(OrderDesk(open: desk.open + p))
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "orders.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

const pinVerbTrace = `{"variant":"Placed","fields":{"p":2}}
{"variant":"Paid","fields":{"id":7}}
`

// TestPinVerbGeneratesDeterministically pins the generator's core claim: the
// record is a function of the replay, so two generations are byte-identical,
// and regenerating from the committed record (no --events) reproduces the same
// bytes. The source is never written.
func TestPinVerbGeneratesDeterministically(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "orders.belay")
	if err := os.WriteFile(source, []byte(pinVerbProgram), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	events := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(events, []byte(pinVerbTrace), 0o644); err != nil {
		t.Fatalf("write events: %v", err)
	}
	record := filepath.Join(dir, "orders.pin")

	code, out1, err1 := runCLI(t, "", "pin", "--update", "--events", events, source)
	if code != 0 {
		t.Fatalf("first pin exit = %d, want 0 (stdout %q stderr %q)", code, out1, err1)
	}
	for _, want := range []string{"pin: orders", "record: " + record, "events: 2", "final: "} {
		if !strings.Contains(out1, want) {
			t.Errorf("manifest missing %q:\n%s", want, out1)
		}
	}
	first, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read first record: %v", err)
	}

	code, _, err2 := runCLI(t, "", "pin", "--update", "--events", events, source)
	if code != 0 {
		t.Fatalf("second pin exit = %d, want 0 (stderr %q)", code, err2)
	}
	second, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read second record: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("record generation is non-deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}

	// Regeneration from the committed record's own events must reproduce it.
	code, _, err3 := runCLI(t, "", "pin", "--update", source)
	if code != 0 {
		t.Fatalf("regenerate from record exit = %d, want 0 (stderr %q)", code, err3)
	}
	third, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read third record: %v", err)
	}
	if !bytes.Equal(first, third) {
		t.Fatalf("regeneration from the record drifted:\n--- first ---\n%s\n--- third ---\n%s", first, third)
	}

	// The verb writes ONLY the record: the source bytes are untouched.
	now, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("read source: %v", err)
	}
	if string(now) != pinVerbProgram {
		t.Fatal("belay pin modified the source")
	}
}
