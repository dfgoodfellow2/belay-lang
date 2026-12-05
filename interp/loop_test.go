package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestCollectionLoopIteratesInOrder pins the collection loop's visitor order
// and its structural bound: a List is visited once, front to back, and the
// loop leaves no value (the function returns the list's length separately).
func TestCollectionLoopIteratesInOrder(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [10, 20, 30]
  for x in xs { let _ = out.print(x) }
  xs.len()
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "10\n20\n30\n" {
		t.Fatalf("stdout = %q, want %q", res.out, "10\n20\n30\n")
	}
	if res.val != IntValue(3) {
		t.Fatalf("value = %s, want 3", Render(res.val))
	}
}

// TestCollectionLoopMapSortedOrder pins the Map form: (key, value) pairs in the
// canonical SORTED key order (the Map semantic), never hash or insertion order.
func TestCollectionLoopMapSortedOrder(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let m: Map<String, Int> = ["b": 2, "a": 1, "c": 3]
  for k, v in m {
    let _ = out.print(k)
    let _ = out.print(v)
  }
  m.len()
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "a\n1\nb\n2\nc\n3\n" {
		t.Fatalf("stdout = %q, want sorted key order", res.out)
	}
	if res.val != IntValue(3) {
		t.Fatalf("value = %s, want 3", Render(res.val))
	}
}

// TestCollectionLoopNestingProductOrder pins nesting: the outer loop runs its
// whole body once per element, so the product's visit order is outer-major.
func TestCollectionLoopNestingProductOrder(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1, 2]
  let ys: List<Int> = [10, 20]
  for x in xs {
    for y in ys {
      let _ = out.print(x + y)
    }
  }
  0
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "11\n21\n12\n22\n" {
		t.Fatalf("stdout = %q, want outer-major product order", res.out)
	}
}

// TestCountedLoopRunsHalfOpenRange pins the parsed counted form's IT-1
// execution: [lo, hi) with the index as Int. The at_most guard lands in IT-2.
func TestCountedLoopRunsHalfOpenRange(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..3 at_most(10) { let _ = out.print(i) }
  let lo: Int = 2
  let hi: Int = 2
  for j in lo..hi at_most(5) { let _ = out.print(j) }
  0
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "0\n1\n2\n" {
		t.Fatalf("stdout = %q, want 0..3 then zero trips", res.out)
	}
}

// TestCollectionLoopDeterministic pins determinism: two runs of the same
// program produce byte-identical output and consume identical fuel.
func TestCollectionLoopDeterministic(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [4, 5, 6]
  let m: Map<String, Int> = ["x": 1, "y": 2]
  for x in xs { let _ = out.print(x) }
  for k, v in m {
    let _ = out.print(k)
    let _ = out.print(v)
  }
  xs.len()
}`
	first := runSource(t, src, 9, Options{})
	if first.err != nil {
		t.Fatalf("first run: %v", first.err)
	}
	second := runSource(t, src, 9, Options{})
	if second.err != nil {
		t.Fatalf("second run: %v", second.err)
	}
	if first.out != second.out {
		t.Fatalf("nondeterministic stdout: %q vs %q", first.out, second.out)
	}
	if first.steps != second.steps {
		t.Fatalf("nondeterministic fuel: %d vs %d steps", first.steps, second.steps)
	}
}

// TestLoopPerIterationFuel pins one fuel tick per iteration at the loop
// header: a counted loop's cost grows by the loop tick plus the body's own
// steps per extra trip. Two ranges of different lengths differ by exactly
// (extra trips) * 3 — the header tick, the `let` statement tick, and the
// symbol read — with no collection literal to confound the count.
func TestLoopPerIterationFuel(t *testing.T) {
	short := runSource(t, `fn main() -> Int
{
  for i in 0..2 at_most(10) { let _ = i }
  0
}`, 1, Options{})
	if short.err != nil {
		t.Fatalf("short run: %v", short.err)
	}
	long := runSource(t, `fn main() -> Int
{
  for i in 0..5 at_most(10) { let _ = i }
  0
}`, 1, Options{})
	if long.err != nil {
		t.Fatalf("long run: %v", long.err)
	}
	if got := long.steps - short.steps; got != 9 {
		t.Fatalf("step delta = %d, want 9 (3 extra trips x 3 steps)", got)
	}
}

// TestCollectionLoopPerElementFuel pins that a collection loop's cost is
// proportional to its length: the step delta between a 2-element and a
// 5-element list is the three extra literal reads plus the three extra loop
// visits (header tick + `let` tick + symbol read), i.e. 3 * 4.
func TestCollectionLoopPerElementFuel(t *testing.T) {
	short := runSource(t, `fn main() -> Int
{
  let xs: List<Int> = [1, 2]
  for x in xs { let _ = x }
  0
}`, 1, Options{})
	if short.err != nil {
		t.Fatalf("short run: %v", short.err)
	}
	long := runSource(t, `fn main() -> Int
{
  let xs: List<Int> = [1, 2, 3, 4, 5]
  for x in xs { let _ = x }
  0
}`, 1, Options{})
	if long.err != nil {
		t.Fatalf("long run: %v", long.err)
	}
	if got := long.steps - short.steps; got != 12 {
		t.Fatalf("step delta = %d, want 12 (3 extra elements: literal + header + body)", got)
	}
}

// TestCountedLoopBoundExceededFailsClosed pins IT-2's runtime half: when the
// real trip count exceeds `at_most(N)`, the loop stops with
// LoopError.bound_exceeded BEFORE the first body effect. It never truncates,
// so nothing is printed for the trips that "would have fit".
func TestCountedLoopBoundExceededFailsClosed(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..5 at_most(2) { let _ = out.print(i) }
  0
}`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatalf("bound-exceeded run = %s, want LoopError.bound_exceeded", Render(res.val))
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want E_RUNTIME (exit 4)", res.err.Code)
	}
	if !strings.Contains(res.err.Msg, "LoopError.bound_exceeded") {
		t.Fatalf("message = %q, want LoopError.bound_exceeded", res.err.Msg)
	}
	if res.out != "" {
		t.Fatalf("stdout = %q, want no body effect (the loop fails before it starts)", res.out)
	}
}

// TestCountedLoopReservesFuelBeforeStart pins the sub-budget: the declared
// `at_most(N)` header budget is affordability-checked at loop entry, so a loop
// that cannot afford its bound fails with E_FUEL before ANY body step. The
// body's print must never run. This is a pre-check, not a deduction (P7-013).
func TestCountedLoopReservesFuelBeforeStart(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..1 at_most(50) { let _ = out.print("BODY") }
  0
}`
	res := runSource(t, src, 1, Options{Fuel: 10})
	if res.err == nil || res.err.Code != belayerr.EFuel {
		t.Fatalf("reservation run = %v, want E_FUEL", res.err)
	}
	if !strings.Contains(res.err.Msg, "counted loop reserves") {
		t.Fatalf("message = %q, want the reservation diagnostic", res.err.Msg)
	}
	if res.out != "" {
		t.Fatalf("stdout = %q, want the body never to have run", res.out)
	}
}

// TestCountedLoopBodyFuelIsGlobal pins the honest side of P7-013: the entry
// check covers only the declared HEADER budget. A loop whose bound is
// affordable still charges header ticks and body work to the global --fuel, so
// a body can exhaust the budget mid-loop AFTER earlier effects. This is the
// documented behavior (option b), not a reservation of the body's cost.
func TestCountedLoopBodyFuelIsGlobal(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..2 at_most(2) { let _ = out.print(i) }
  0
}`
	res := runSource(t, src, 1, Options{Fuel: 8})
	if res.err == nil || res.err.Code != belayerr.EFuel {
		t.Fatalf("run = %v, want E_FUEL from the body's global charge", res.err)
	}
	if res.out != "0\n" {
		t.Fatalf("stdout = %q, want the earlier effect (0) applied before the mid-loop E_FUEL", res.out)
	}
}

// TestCountedLoopAtExactBound runs a loop whose trip count equals its cap:
// the guard is `> N`, so the boundary case is a normal complete loop.
func TestCountedLoopAtExactBound(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..3 at_most(3) { let _ = out.print(i) }
  0
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("exact-bound run: %v", res.err)
	}
	if res.out != "0\n1\n2\n" {
		t.Fatalf("stdout = %q, want every trip", res.out)
	}
}

// TestCountedLoopBoundDeterministic pins determinism for the bounded form:
// two runs of the same program produce byte-identical output and consume
// identical fuel.
func TestCountedLoopBoundDeterministic(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..4 at_most(8) { let _ = out.print(i) }
  0
}`
	first := runSource(t, src, 7, Options{})
	if first.err != nil {
		t.Fatalf("first run: %v", first.err)
	}
	second := runSource(t, src, 7, Options{})
	if second.err != nil {
		t.Fatalf("second run: %v", second.err)
	}
	if first.out != second.out {
		t.Fatalf("nondeterministic stdout: %q vs %q", first.out, second.out)
	}
	if first.steps != second.steps {
		t.Fatalf("nondeterministic fuel: %d vs %d steps", first.steps, second.steps)
	}
}
