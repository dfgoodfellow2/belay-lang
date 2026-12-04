package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

const replayPinProgram = `module orders exposing (boot, place, paid)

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

const replayPinEvents = `{"variant":"Placed","fields":{"p":2}}
{"variant":"Paid","fields":{"id":7}}
`

func writeRaw(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// TestRunReplayDivergenceNamesFirstEvent pins the run door's compare: the
// source is edited after the record is generated, so event 0's state digest no
// longer matches. The diagnostic names index 0 and the arm, and `run` leaves
// the committed bytes untouched.
func TestRunReplayDivergenceNamesFirstEvent(t *testing.T) {
	dir := t.TempDir()
	source := writeRaw(t, dir, "orders.belay", replayPinProgram)
	events := writeRaw(t, dir, "events.jsonl", replayPinEvents)
	record := filepath.Join(dir, "orders.pin")

	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source); code != 0 {
		t.Fatalf("pin --update exit = %d, want 0 (stderr %q)", code, stderr)
	}
	before, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read record: %v", err)
	}

	// A clean replay matches the record, including the no-events fallback that
	// replays the committed record itself.
	if code, _, stderr := runCLI(t, "", "run", "--events", events, source); code != 0 {
		t.Fatalf("clean run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "run", source); code != 0 {
		t.Fatalf("record-fallback run exit = %d, want 0 (stderr %q)", code, stderr)
	}

	// Edit the handler after the record is committed: the replay's event-0
	// state moves by +10, so the first divergence is index 0.
	edited := strings.Replace(replayPinProgram, "desk.open + p", "desk.open + p + 10", 1)
	if err := os.WriteFile(source, []byte(edited), 0o644); err != nil {
		t.Fatalf("rewrite source: %v", err)
	}
	code, _, stderr := runCLI(t, "", "run", "--events", events, source)
	if code != 2 {
		t.Fatalf("diverging run exit = %d, want 2 (stderr %q)", code, stderr)
	}
	for _, want := range []string{"E_REPLAY_DIVERGENCE", "event 0", "Placed", "state digest"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("divergence diagnostic missing %q:\n%s", want, stderr)
		}
	}
	after, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read record after run: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("belay run rewrote the pin record")
	}

	// The record fallback path diverges too; this is the no---events contract.
	code, _, stderr = runCLI(t, "", "run", source)
	if code != 2 || !strings.Contains(stderr, "E_REPLAY_DIVERGENCE") {
		t.Fatalf("record-fallback divergence = (%d, %q), want exit 2 with E_REPLAY_DIVERGENCE", code, stderr)
	}
}

const replayEnsuresProgram = `module orders exposing (boot, place, paid)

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
  Result.ok(OrderDesk(open: -1))
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

law open_nonnegative:
  for d: OrderDesk
  0 <= d.open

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

// TestRunPinEnsuresFailsAndRegenerationFails pins row 4: the replay can match
// the record exactly while the final state violates the ensures. Regeneration
// must fail with the same diagnostic, before any write, so `pin --update` is
// not mechanically always green.
func TestRunPinEnsuresFailsAndRegenerationFails(t *testing.T) {
	dir := t.TempDir()
	source := writeRaw(t, dir, "orders.belay", replayEnsuresProgram)
	events := writeRaw(t, dir, "events.jsonl", replayPinEvents)
	record := filepath.Join(dir, "orders.pin")

	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source); code != 0 {
		t.Fatalf("pin --update exit = %d, want 0 (stderr %q)", code, stderr)
	}
	before, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read record: %v", err)
	}

	// Add the ensures only after the violating record is committed: the replay
	// matches, then the law decides the final state.
	withEnsures := strings.Replace(replayEnsuresProgram, "  pin \"orders.pin\"\n",
		"  ensures open_nonnegative\n  pin \"orders.pin\"\n", 1)
	if err := os.WriteFile(source, []byte(withEnsures), 0o644); err != nil {
		t.Fatalf("rewrite source: %v", err)
	}

	code, _, stderr := runCLI(t, "", "run", "--events", events, source)
	if code != 4 {
		t.Fatalf("ensures run exit = %d, want 4 (stderr %q)", code, stderr)
	}
	for _, want := range []string{"E_PIN_ENSURES", "open_nonnegative", "open: -1"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("ensures diagnostic missing %q:\n%s", want, stderr)
		}
	}

	// Regeneration from the record itself evaluates the ensures and refuses
	// before writing.
	code, _, stderr = runCLI(t, "", "pin", "--update", source)
	if code != 2 {
		t.Fatalf("ensures pin --update exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PIN_ENSURES") {
		t.Errorf("pin --update did not report E_PIN_ENSURES:\n%s", stderr)
	}
	after, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read record after pin --update: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("belay pin --update wrote the record despite a failing ensures")
	}
}

// TestServeNeverLoadsPin pins the trace-bloat closure: a corrupt sidecar does
// not block serve, because serve never reads it. The door still reaches its
// normal refusal for a live loop with no --loop-events stream.
func TestServeNeverLoadsPin(t *testing.T) {
	path := writeRepoProgram(t, "orders.belay", runloopGateGreenProgram, "--listen")
	record := filepath.Join(filepath.Dir(path), "test.pin")
	if err := os.WriteFile(record, []byte("corrupt record\n"), 0o644); err != nil {
		t.Fatalf("corrupt sidecar: %v", err)
	}
	code, _, stderr := runCLI(t, "", "serve", "--listen", "127.0.0.1:0", path)
	if code != 2 {
		t.Fatalf("serve exit = %d, want 2 (stderr %q)", code, stderr)
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &e); err != nil {
		t.Fatalf("serve stderr is not a diagnostic: %v\n%s", err, stderr)
	}
	if e.Code != belayerr.ERunloopRuntime {
		t.Fatalf("serve code = %s, want %s (serve must never load the pin)", e.Code, belayerr.ERunloopRuntime)
	}
	if strings.Contains(stderr, "E_PIN_MALFORMED") {
		t.Errorf("serve loaded the corrupt sidecar:\n%s", stderr)
	}
}
