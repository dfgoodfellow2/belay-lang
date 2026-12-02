package interp

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// runloopFixture is one complete declared runloop: a declared inbox enum, a
// state record, an init function, and one arm binding a payload. It is the
// same shape the construct fixture uses, so the interp wiring test pins the
// lowering, not the parser.
const runloopFixture = `module orders exposing (boot)

enum OrderMsg {
  Placed(p: Int)
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn open(p: Int) -> Int
{
  p
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open(p)
}
`

// TestProgramRunloopsWiring pins IT5-2b's data shape: LoadProgram lowers the
// construct's Runloops entry into a RunloopInfo carrying the declared type
// texts, the numeric bounds, the init function, and the bare-variant arm map.
func TestProgramRunloopsWiring(t *testing.T) {
	prog := loadSource(t, runloopFixture)
	if len(prog.Runloops) != 1 {
		t.Fatalf("Runloops = %d, want 1", len(prog.Runloops))
	}
	rl := prog.Runloops[0]
	if rl.Name != "orders" {
		t.Errorf("Name = %q, want orders", rl.Name)
	}
	if rl.Inbox != "OrderMsg" {
		t.Errorf("Inbox = %q, want OrderMsg", rl.Inbox)
	}
	if rl.State != "OrderDesk" {
		t.Errorf("State = %q, want OrderDesk", rl.State)
	}
	if rl.Capacity != 8 || rl.Drain != 16 {
		t.Errorf("bounds = capacity %d drain %d, want 8/16", rl.Capacity, rl.Drain)
	}
	if rl.InitFn != "boot" {
		t.Errorf("InitFn = %q, want boot", rl.InitFn)
	}
	if rl.Decl == nil {
		t.Fatal("RunloopInfo carries no declaration")
	}
	if got := rl.Arms["Placed"]; got != "open" {
		t.Errorf(`Arms["Placed"] = %q, want open`, got)
	}
	if _, dotted := rl.Arms["OrderMsg.Placed"]; dotted {
		t.Error("Arms key retained the dotted enum prefix")
	}
	if rl.Line != 21 || rl.Col != 1 {
		t.Errorf("provenance = %d:%d, want 21:1 (the runloop keyword)", rl.Line, rl.Col)
	}
}

// runloopGreenFixture is the runtime fixture: an inbox with two payload
// variants, a durable state record, an init, and handlers that fold state
// through Result.ok or reject with Result.err. `place` adds a non-negative p;
// a negative p is a terminal rejection. `paid` succeeds only against the
// initial state (open == 0), so it can observe whether a rejection moved it.
const runloopGreenFixture = `module orders exposing (boot)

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
  when is_negative(p) {
    Result.err(DeskError.Busy)
  } else {
    Result.ok(OrderDesk(open: desk.open + p))
  }
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  when is_zero(desk.open) {
    Result.ok(desk)
  } else {
    Result.err(DeskError.Busy)
  }
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopFuelFixture adds a recursive burn so one handler can exhaust the
// per-handler budget deterministically while the run's own budget is small.
const runloopFuelFixture = `module orders exposing (boot)

enum OrderMsg {
  Placed(p: Int)
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn burn(n: Int) -> Int
{
  when is_zero(n) { 0 } else { burn(n - 1) }
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  let n = burn(p)
  Result.ok(desk)
}

enum DeskError {
  Busy
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
}
`

// runloopPrincipalFixture is the per-event mint fixture (IT5-2b-ii-b): both
// handlers lead with `Principal<Student>`, so the runtime must prepend a fresh
// minted proof ahead of the folded state on every dispatch. If it did not, the
// exact-arity invoke would refuse the call (3 params, 2 args).
const runloopPrincipalFixture = `module orders exposing (boot)

role Student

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

fn place(who: Principal<Student>, desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  when is_negative(p) {
    Result.err(DeskError.Busy)
  } else {
    Result.ok(OrderDesk(open: desk.open + p))
  }
}

fn paid(who: Principal<Student>, desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// newRunloopInterp loads src and returns the program plus a fresh interpreter.
func newRunloopInterp(t *testing.T, src string) (*Program, *Interp) {
	t.Helper()
	prog := loadSource(t, src)
	if len(prog.Runloops) != 1 {
		t.Fatalf("Runloops = %d, want 1", len(prog.Runloops))
	}
	return prog, New(prog, NewGym(1, io.Discard), Options{})
}

// TestRunLoopPerEventPrincipalMint pins IT5-2b-ii-b: each handled event mints
// its Principal fresh and the LoopEvent receipt names the role. Two events
// produce two receipts carrying the role every time. Distinct allocation is
// not observable — PrincipalValue has no unique token by design — so the
// receipt is the honest witness, not a token comparison. A successful dispatch
// also proves the proof was prepended: invoke demands an exact arg count, so a
// missing Principal would fail with an arity error.
func TestRunLoopPerEventPrincipalMint(t *testing.T) {
	prog := loadSource(t, runloopPrincipalFixture)
	in := New(prog, NewGym(1, io.Discard), Options{})
	out, err := in.RunLoop(prog, prog.Runloops[0], []RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"p": 2}},
		{Variant: "Paid", Fields: map[string]any{"id": 7}},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(out.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(out.Events))
	}
	for i, e := range out.Events {
		if !e.OK {
			t.Fatalf("event %d (%s) was not ok: %+v", i, e.Variant, e)
		}
		if e.PrincipalRole != "Student" {
			t.Errorf("event %d (%s) PrincipalRole = %q, want Student", i, e.Variant, e.PrincipalRole)
		}
	}
}

// TestRunLoopNilInfo pins the one honest refusal: a nil loop view has no
// declared arguments to run.
func TestRunLoopNilInfo(t *testing.T) {
	prog := &Program{Runloops: []*RunloopInfo{{Name: "orders"}}}
	in := New(prog, NewGym(1, io.Discard), Options{})
	if _, err := in.RunLoop(prog, nil, nil); err == nil || !strings.Contains(err.Error(), "nil loop info") {
		t.Fatalf("RunLoop(nil) error = %v, want nil loop info refusal", err)
	}
}

// TestRunLoopReplayDeterministic pins IT-5 §4: the same event trace folds to a
// byte-identical outcome on every replay.
func TestRunLoopReplayDeterministic(t *testing.T) {
	prog, in := newRunloopInterp(t, runloopGreenFixture)
	events := []RawLoopEvent{
		{Variant: "Paid", Fields: map[string]any{"id": 9}},
		{Variant: "Placed", Fields: map[string]any{"p": 2}},
		{Variant: "Shutdown"},
	}
	first, err := in.RunLoop(prog, prog.Runloops[0], events)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	second, err := in.RunLoop(prog, prog.Runloops[0], events)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replay diverged:\nfirst  = %+v\nsecond = %+v", first, second)
	}
	if len(first.Events) != 2 || !first.Events[0].OK || !first.Events[1].OK {
		t.Fatalf("events = %+v, want two ok events", first.Events)
	}
	// No leading Principal on these handlers: nothing was minted, so the
	// receipt is empty. The loop itself has no Principal (IT-5 §11).
	for i, e := range first.Events {
		if e.PrincipalRole != "" {
			t.Errorf("event %d PrincipalRole = %q, want empty (no Principal param)", i, e.PrincipalRole)
		}
	}
}

// TestRunLoopBoundedDrain pins the drain phase: events after Shutdown are
// dispatched up to at_most(D), and the outcome records them.
func TestRunLoopBoundedDrain(t *testing.T) {
	prog, in := newRunloopInterp(t, runloopGreenFixture)
	events := []RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"p": 1}},
		{Variant: "Shutdown"},
		{Variant: "Placed", Fields: map[string]any{"p": 2}},
		{Variant: "Placed", Fields: map[string]any{"p": 3}},
	}
	out, err := in.RunLoop(prog, prog.Runloops[0], events)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(out.Events) != 3 {
		t.Fatalf("handled events = %d, want 3 (one before shutdown, two drained)", len(out.Events))
	}
	if out.Drained != 2 {
		t.Errorf("Drained = %d, want 2", out.Drained)
	}
	if out.Settled < 0 {
		t.Errorf("Settled = %d, want recorded (non-negative)", out.Settled)
	}
	for _, e := range out.Events {
		if !e.OK {
			t.Errorf("event %s was not ok", e.Variant)
		}
	}
}

// TestRunLoopHandlerErrKeepsState pins §6: a handler rejection is terminal for
// that event and leaves the folded state untouched, so the next handler still
// sees it.
func TestRunLoopHandlerErrKeepsState(t *testing.T) {
	prog, in := newRunloopInterp(t, runloopGreenFixture)
	events := []RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"p": -5}}, // rejected
		{Variant: "Paid", Fields: map[string]any{"id": 1}},   // ok only if state is still 0
	}
	out, err := in.RunLoop(prog, prog.Runloops[0], events)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(out.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(out.Events))
	}
	if out.Events[0].OK {
		t.Fatal("rejecting handler reported OK")
	}
	if !out.Events[1].OK {
		t.Fatal("state moved on rejection: the next handler saw a non-initial state")
	}
}

// TestRunLoopPerHandlerFuel pins option B: a handler that exhausts the fresh
// per-handler budget surfaces E_FUEL rather than borrowing the run's budget.
func TestRunLoopPerHandlerFuel(t *testing.T) {
	prog := loadSource(t, runloopFuelFixture)
	in := New(prog, NewGym(1, io.Discard), Options{Fuel: 20})
	out, err := in.RunLoop(prog, prog.Runloops[0], []RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"p": 100}},
	})
	if err == nil {
		t.Fatalf("run succeeded (outcome %+v), want a fuel exhaustion", out)
	}
	var be *belayerr.Err
	if !errors.As(err, &be) || be.Code != belayerr.EFuel {
		t.Fatalf("error = %v, want E_FUEL", err)
	}
}

// TestRunLoopDrainExceeded pins the fail-closed drain ceiling: a third arrival
// after Shutdown with at_most(1) is E_DRAIN_EXCEEDED, never a silent drop.
func TestRunLoopDrainExceeded(t *testing.T) {
	prog := loadSource(t, runloopGreenFixture)
	rl := *prog.Runloops[0]
	rl.Drain = 1
	in := New(prog, NewGym(1, io.Discard), Options{})
	out, err := in.RunLoop(prog, &rl, []RawLoopEvent{
		{Variant: "Shutdown"},
		{Variant: "Placed", Fields: map[string]any{"p": 1}},
		{Variant: "Placed", Fields: map[string]any{"p": 2}},
	})
	if err == nil {
		t.Fatalf("run succeeded (outcome %+v), want E_DRAIN_EXCEEDED", out)
	}
	var be *belayerr.Err
	if !errors.As(err, &be) || be.Code != belayerr.EDrainExceeded {
		t.Fatalf("error = %v, want E_DRAIN_EXCEEDED", err)
	}
}

// TestCaseInfoPayloadTypes pins the payload-type widening: a two-case enum with
// payloads carries the declared syntax types aligned with the payload names.
func TestCaseInfoPayloadTypes(t *testing.T) {
	src := `enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int, at: Time)
}

fn main() -> Int
{
  0
}
`
	prog := loadSource(t, src)
	ti := prog.Types["OrderMsg"]
	if ti == nil || !ti.Enum {
		t.Fatal("OrderMsg is not indexed as an enum")
	}
	if len(ti.Cases) != 2 {
		t.Fatalf("cases = %d, want 2", len(ti.Cases))
	}

	placed := ti.Cases[0]
	if len(placed.PayloadNames) != 1 || len(placed.PayloadTypes) != 1 {
		t.Fatalf("Placed payloads = %v / %v, want one name and one type", placed.PayloadNames, placed.PayloadTypes)
	}
	if placed.PayloadNames[0] != "p" || placed.PayloadTypes[0].String() != "Int" {
		t.Errorf("Placed payload = %q: %s, want p: Int", placed.PayloadNames[0], placed.PayloadTypes[0])
	}

	paid := ti.Cases[1]
	if len(paid.PayloadNames) != 2 || len(paid.PayloadTypes) != 2 {
		t.Fatalf("Paid payloads = %v / %v, want two names and two types", paid.PayloadNames, paid.PayloadTypes)
	}
	if paid.PayloadNames[0] != "id" || paid.PayloadTypes[0].String() != "Int" {
		t.Errorf("Paid[0] = %q: %s, want id: Int", paid.PayloadNames[0], paid.PayloadTypes[0])
	}
	if paid.PayloadNames[1] != "at" || paid.PayloadTypes[1].String() != "Time" {
		t.Errorf("Paid[1] = %q: %s, want at: Time", paid.PayloadNames[1], paid.PayloadTypes[1])
	}
}
