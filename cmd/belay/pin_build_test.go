package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TP-3 parity: the interpreter's run door and the compiled binary must agree on
// a pinned loop. The compiled tier bakes the committed record, so it cannot
// detect source-vs-record divergence (that is the run door's compare and a
// re-bake's job); it does keep the fail-closed invariant+ensures over the replay
// it was given.
const buildPinGreenProgram = `module orders exposing (boot, place, paid)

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

law open_nonnegative:
  for d: OrderDesk
  0 <= d.open

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  ensures open_nonnegative
  pin "orders.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

const buildPinEvents = `{"variant":"Placed","fields":{"p":2}}
{"variant":"Paid","fields":{"id":7}}
`

const buildPinViolatingProgram = `module orders exposing (boot, place, paid)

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

// TestPinnedBuildParity pins the default-bake: no --events is needed because
// the committed record is the bake input. The compiled binary's stdout is
// byte-identical to `run --events`, and both evaluate the ensures green.
func TestPinnedBuildParity(t *testing.T) {
	requireCCCLI(t)
	dir := t.TempDir()
	source := writeRaw(t, dir, "orders.belay", buildPinGreenProgram)
	events := writeRaw(t, dir, "events.jsonl", buildPinEvents)
	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source); code != 0 {
		t.Fatalf("pin --update exit = %d, want 0 (stderr %q)", code, stderr)
	}

	code, want, stderr := runCLI(t, "", "run", "--events", events, source)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}

	bin := filepath.Join(dir, "orders.bin")
	// No --events: the pinned loop default-bakes the committed record.
	if code, stdout, stderr := runCLI(t, "", "build", source, "-o", bin); code != 0 {
		t.Fatalf("build exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	got, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatalf("run compiled binary: %v", err)
	}
	if string(got) != want {
		t.Fatalf("pinned build parity diverged:\n--- run --events ---\n%q\n--- compiled ---\n%q", want, got)
	}
}

// TestPinnedBuildEnsuresFailClosed pins the compiled final-state row: the
// binary bakes the committed (violating) record, replays it, and stops with
// E_PIN_ENSURES. The interpreter run door reaches the same verdict (exit 4).
func TestPinnedBuildEnsuresFailClosed(t *testing.T) {
	requireCCCLI(t)
	dir := t.TempDir()
	source := writeRaw(t, dir, "orders.belay", buildPinViolatingProgram)
	events := writeRaw(t, dir, "events.jsonl", buildPinEvents)
	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source); code != 0 {
		t.Fatalf("pin --update exit = %d, want 0 (stderr %q)", code, stderr)
	}

	// Add the ensures after the violating record is committed, so the replay
	// matches the record and only the law decides the verdict.
	withEnsures := strings.Replace(buildPinViolatingProgram, "  pin \"orders.pin\"\n",
		"  ensures open_nonnegative\n  pin \"orders.pin\"\n", 1)
	if err := os.WriteFile(source, []byte(withEnsures), 0o644); err != nil {
		t.Fatalf("rewrite source: %v", err)
	}

	code, _, stderr := runCLI(t, "", "run", "--events", events, source)
	if code != 4 || !strings.Contains(stderr, "E_PIN_ENSURES") {
		t.Fatalf("interpreter verdict = (%d, %q), want exit 4 with E_PIN_ENSURES", code, stderr)
	}

	bin := filepath.Join(dir, "orders.bin")
	if code, stdout, stderr := runCLI(t, "", "build", source, "-o", bin); code != 0 {
		t.Fatalf("build exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	cmd := exec.Command(bin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("compiled violating pin exited 0, want a fail-closed stop:\n%s", out)
	}
	if !strings.Contains(string(out), "E_PIN_ENSURES") {
		t.Fatalf("compiled verdict does not name E_PIN_ENSURES:\n%s", out)
	}
}

// TestPinnedBuildRefusesUnsupportedEnsures pins the honest fragment boundary:
// a predicate-call law is outside the compiled evaluator, so build refuses it
// with E_BUILD naming the claim rather than emitting a binary that could never
// pass. The interpreter run door fails closed on the same shape.
func TestPinnedBuildRefusesUnsupportedEnsures(t *testing.T) {
	dir := t.TempDir()
	// Generate the record with the law declared but the ensures absent: the
	// interpreter's concrete evaluator (like pin --update) also refuses a
	// predicate call, so the record must predate the clause. The build refusal
	// is then about the compiled fragment, not the generator.
	noEnsures := strings.Replace(buildPinGreenProgram, "  ensures open_nonnegative\n", "", 1)
	noEnsures = strings.Replace(noEnsures, "  0 <= d.open", "  is_at_least(d.open, 0)", 1)
	source := writeRaw(t, dir, "orders.belay", noEnsures)
	events := writeRaw(t, dir, "events.jsonl", buildPinEvents)
	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source); code != 0 {
		t.Fatalf("pin --update exit = %d, want 0 (stderr %q)", code, stderr)
	}
	withEnsures := strings.Replace(noEnsures, "  pin \"orders.pin\"\n",
		"  ensures open_nonnegative\n  pin \"orders.pin\"\n", 1)
	if err := os.WriteFile(source, []byte(withEnsures), 0o644); err != nil {
		t.Fatalf("rewrite source: %v", err)
	}
	bin := filepath.Join(dir, "orders.bin")
	code, _, stderr := runCLI(t, "", "build", source, "-o", bin)
	if code != 2 || !strings.Contains(stderr, "E_BUILD") || !strings.Contains(stderr, "is_at_least") {
		t.Fatalf("unsupported ensures build = (%d, %q), want E_BUILD naming the claim", code, stderr)
	}
}

// TestPinnedBuildRefusesNestedEnsures pins P9-TP-x's smaller honest change:
// the compiled ensures fragment is intersected with the concrete evaluator.
// bindLawState binds only top-level fields, so a nested chain is refused at
// build instead of compiling a check the run door cannot make.
func TestPinnedBuildRefusesNestedEnsures(t *testing.T) {
	dir := t.TempDir()
	base := `module orders exposing (boot, bump)

enum OrderMsg {
  Bump(n: Int)
}

enum DeskError {
  Bad
}

type Inner {
  open: Int
}

type Desk {
  inner: Inner
}

fn boot() -> Desk
{
  Desk(inner: Inner(open: 0))
}

fn bump(d: Desk, n: Int) -> Result<Desk, DeskError>
{
  Result.ok(d)
}

law nested_nonneg:
  for d: Desk
  0 <= d.inner.open

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state Desk
  init boot()
  pin "orders.pin"
{
  when OrderMsg.Bump(n) -> bump(desk, n)
}
`
	source := writeRaw(t, dir, "orders.belay", base)
	events := writeRaw(t, dir, "events.jsonl", `{"variant":"Bump","fields":{"n":1}}`+"\n")
	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, source); code != 0 {
		t.Fatalf("pin --update exit = %d, want 0 (stderr %q)", code, stderr)
	}
	withEnsures := strings.Replace(base, "  pin \"orders.pin\"\n",
		"  ensures nested_nonneg\n  pin \"orders.pin\"\n", 1)
	if err := os.WriteFile(source, []byte(withEnsures), 0o644); err != nil {
		t.Fatalf("rewrite source: %v", err)
	}
	bin := filepath.Join(dir, "orders.bin")
	code, _, stderr := runCLI(t, "", "build", source, "-o", bin)
	if code != 2 || !strings.Contains(stderr, "E_BUILD") || !strings.Contains(stderr, "d.inner.open") {
		t.Fatalf("nested ensures build = (%d, %q), want E_BUILD naming the nested claim", code, stderr)
	}
}
