package interp

import (
	"io"
	"strings"
	"testing"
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

// TestRunLoopStubIsHonest pins the typed seam end-to-end: the stub accepts the
// shapes, rejects nil loop info, and otherwise names the runloop in an honest
// not-implemented error rather than pretending to have run the events.
func TestRunLoopStubIsHonest(t *testing.T) {
	prog := &Program{Runloops: []*RunloopInfo{{Name: "orders"}}}
	in := New(prog, NewGym(1, io.Discard), Options{})

	if _, err := in.RunLoop(prog, nil, nil); err == nil || !strings.Contains(err.Error(), "nil loop info") {
		t.Fatalf("RunLoop(nil) error = %v, want nil loop info refusal", err)
	}

	out, err := in.RunLoop(prog, prog.Runloops[0], []RawLoopEvent{{Variant: "Placed"}})
	if err == nil {
		t.Fatal("RunLoop succeeded over a not-implemented runtime")
	}
	if !strings.Contains(err.Error(), "orders") || !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("error = %q, want the loop name and not-implemented marker", err)
	}
	if len(out.Events) != 0 {
		t.Errorf("stub outcome carried %d events, want none", len(out.Events))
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
