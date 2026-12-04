package backend

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
	"github.com/belay-lang/belay/tracepin"
)

// runloopOrderProgram is the order-processing loop, the shape
// testdata/redteam/it5_order_loop.belay pins at check time. It is a runloop
// program with no `fn main`: its entry is the loop. Until CS-2-ii the C tier
// demanded a `main` and refused this program with E_NO_MAIN, so this fixture is
// the compile-time proof that the emitter now builds the loop main instead.
const runloopOrderProgram = `module orders exposing (boot, place, paid)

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
  Result.ok(desk)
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
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopPrincipalProgram is the IT-5 principal shape: one handler leads with a
// per-event `Principal<Clerk>` and one does not. The lowering reads the role
// from the handler's OWN leading parameter and passes the runtime-minted proof
// (payloads[0]) as its first argument; the arm that takes no Principal skips it.
const runloopPrincipalProgram = `module ledger exposing (empty_book, book_consistent, on_placed, on_shipped)

role Clerk

enum OrderMsg {
  Placed(order: Int)
  Shipped(id: Int)
}

enum OrderError {
  Duplicate
}

type OrderBook {
  open: Int
}

fn empty_book() -> OrderBook
{
  OrderBook(open: 0)
}

fn book_consistent(b: OrderBook) -> Bool
{
  is_at_least(b.open, 0)
}

fn on_placed(p: Principal<Clerk>, b: OrderBook, order: Int)
  -> Result<OrderBook, OrderError>
{
  Result.ok(b)
}

fn on_shipped(b: OrderBook, id: Int) -> Result<OrderBook, OrderError>
{
  Result.ok(b)
}

runloop ledger
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderBook
  init empty_book()
  invariant book_consistent
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(order) -> on_placed(book, order)
  when OrderMsg.Shipped(id) -> on_shipped(book, id)
}
`

// runloopSecondLoopProgram appends a second declared loop with a distinct name.
// v1 defines one loop per program, so the emitter must refuse rather than pick
// an interleaving nobody declared.
const runloopSecondLoopProgram = runloopOrderProgram + `
runloop ledger
  on inbox(OrderMsg)
  capacity 4
  drain at_most(8)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// emitRunloop loads src as one construct, checks it, and lowers it with the
// given trace, exactly as `belay build --events` does. A check failure is a
// test bug in the fixture, not the behavior under test.
func emitRunloop(t *testing.T, src string, events []interp.RawLoopEvent) (string, error) {
	t.Helper()
	name := "orders.belay"
	for _, line := range strings.Split(src, "\n") {
		if fields := strings.Fields(strings.TrimSpace(line)); len(fields) >= 2 && fields[0] == "module" {
			name = fields[1] + ".belay"
			break
		}
	}
	sources := []construct.Source{{Name: name, Src: []byte(src)}}
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{PinFS: runloopPinFS(name, src)})
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	return EmitProgramWithForeignsAndEvents(p.Program, 1, projectObligations(p), projectInstantiations(p), nil, events)
}

// runloopPinFS is the in-memory sidecar for the emitter fixtures: TP-1's check
// row requires a committed record, and these tests are about lowering, not the
// record. The synthesized record exercises every declared arm; its digests are
// placeholders because check verifies format and coverage only.
func runloopPinFS(name, src string) map[string][]byte {
	f, err := syntax.Parse(name, []byte(src))
	if err != nil {
		return nil
	}
	out := make(map[string][]byte)
	state := tracepin.StateDigest("test")
	for _, d := range f.Decls {
		rl, ok := d.(*syntax.RunloopDecl)
		if !ok || rl == nil || rl.Pin == "" {
			continue
		}
		events := make([]tracepin.Event, 0, len(rl.Arms))
		for i, arm := range rl.Arms {
			variant := arm.Variant
			if j := strings.LastIndex(variant, "."); j >= 0 {
				variant = variant[j+1:]
			}
			events = append(events, tracepin.Event{Index: i, Variant: variant, State: state})
		}
		if data, err := tracepin.Encode(events, state); err == nil {
			out[check.PinKey(name, rl.Pin)] = data
		}
	}
	return out
}

// TestRunloopOrderEmitsLoopMain pins the flip: a runloop program with no
// `fn main` emits a loop main calling the runtime runner, instead of the
// E_NO_MAIN the C tier returned before CS-2-ii. The trace is baked into main as
// typed payload locals and one trace array.
func TestRunloopOrderEmitsLoopMain(t *testing.T) {
	csrc, err := emitRunloop(t, runloopOrderProgram, []interp.RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"p": 2}},
		{Variant: "Paid", Fields: map[string]any{"id": 7}},
	})
	if err != nil {
		t.Fatalf("emit runloop: %v (want a loop main, not E_NO_MAIN)", err)
	}
	for _, want := range []string{
		// C3-4d made the loop main argv-taking so every runloop-capable entry
		// has one shape; a runloop-only program ignores the arguments.
		"int main(int argc, char **argv)",
		"(void)argc;",
		"(void)argv;",
		"bel_loop_0_init(bel_gym *g",
		"bel_loop_0_dispatch",
		"bel_loop_0_spec",
		"bel_rt_loop_run(&g, &bel_loop_0_spec, bel_trace, 3, stdout)",
		`bel_trace[0].variant = "Placed"`,
		`bel_trace[1].variant = "Paid"`,
		`bel_trace[2].variant = "Shutdown"`,
		"bel_ev_0_payloads[1]",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q:\n%s", want, csrc)
		}
	}
	// The Shutdown marker is appended by the emitter when the trace lacks it.
	if strings.Count(csrc, `"Shutdown"`) == 0 {
		t.Errorf("emitted C has no Shutdown marker:\n%s", csrc)
	}
}

// TestRunloopPrincipalLowersPayloadProof pins the Principal arm path: the
// handler leading with `Principal<Clerk>` is called with the runtime-minted
// proof (payloads[0]) prepended to the state and declared payloads, while the
// non-principal arm passes only the state and payloads. The dispatch table
// carries the role the handler declared.
func TestRunloopPrincipalLowersPayloadProof(t *testing.T) {
	csrc, err := emitRunloop(t, runloopPrincipalProgram, []interp.RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"order": 1}},
		{Variant: "Shipped", Fields: map[string]any{"id": 2}},
	})
	if err != nil {
		t.Fatalf("emit principal runloop: %v", err)
	}
	for _, want := range []string{
		// The principal arm: payloads[0] is the minted proof, state next, then
		// the shifted payload at payloads[1].
		"return fn_on_placed(g, line, col, payloads[0], state, payloads[1]);",
		// The plain arm: state then payload at payloads[0], no proof.
		"return fn_on_shipped(g, line, col, state, payloads[0]);",
		// The declaration's role is what the table mints.
		`{"Placed", "Clerk", bel_loop_0_arm_0, bel_loop_0_arm_0_payloads, 1}`,
		`{"Shipped", NULL, bel_loop_0_arm_1, bel_loop_0_arm_1_payloads, 1}`,
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q:\n%s", want, csrc)
		}
	}
	if strings.Contains(csrc, "return fn_on_placed(g, line, col, state, payloads[0]);") {
		t.Errorf("principal arm was lowered without the minted proof:\n%s", csrc)
	}
}

// TestRunloopMultipleLoopsRefuse pins v1's one-loop-per-program rule at the
// emitter: two declarations have no defined interleaving, so the lowering names
// every loop in an honest E_BUILD instead of picking one.
func TestRunloopMultipleLoopsRefuse(t *testing.T) {
	_, err := emitRunloop(t, runloopSecondLoopProgram, nil)
	if err == nil {
		t.Fatal("emit two runloops: want refusal, got a program")
	}
	e, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error = %T %v, want *belayerr.Err", err, err)
	}
	if e.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want %s", e.Code, belayerr.EBuild)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"2 runloops", "`orders`", "`ledger`", "one loop per program"} {
		if !strings.Contains(joined, want) {
			t.Errorf("refusal missing %q:\n%s", want, joined)
		}
	}
}

// TestRunloopInvariantLowered pins the runtime belt end to end: the declared
// `invariant book_consistent` becomes the bel_loop_0_invariant wrapper, the spec
// carries it as its ninth field, and the built binary evaluates it after each
// ok fold — the trace runs to a clean exit and prints the interpreter's render.
func TestRunloopInvariantLowered(t *testing.T) {
	requireCC(t)
	csrc, err := emitRunloop(t, runloopPrincipalProgram, []interp.RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"order": 1}},
		{Variant: "Shipped", Fields: map[string]any{"id": 2}},
	})
	if err != nil {
		t.Fatalf("emit principal runloop: %v", err)
	}
	for _, want := range []string{
		// The wrapper has the runner's calling shape and delegates to the
		// declared fn (the one call-entry tick lives in that fn's bel_enter).
		"static bel_val bel_loop_0_invariant(bel_gym *g, bel_val state, int line, int col) {",
		"return fn_book_consistent(g, line, col, state);",
		// The spec's trailing invariant field holds the wrapper; the TP-3
		// ensures fields are NULL when the loop declares none.
		"bel_loop_0_invariant, NULL, NULL\n};",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q:\n%s", want, csrc)
		}
	}

	out := filepath.Join(t.TempDir(), "ledger")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run compiled ledger: %v\nstderr: %s\nC source:\n%s",
			err, stderr.String(), csrc)
	}
	got := stdout.String()
	for _, want := range []string{
		"runloop: ledger",
		"event: Placed ok",
		"event: Shipped ok",
		"state: OrderBook{open: 0}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("compiled ledger output missing %q:\n%s", want, got)
		}
	}
}
