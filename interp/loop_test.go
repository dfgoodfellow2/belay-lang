package interp

import (
	"testing"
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

// TestCollectionLoopMapInsertionOrder pins the Map form: (key, value) pairs in
// insertion order, never hash order.
func TestCollectionLoopMapInsertionOrder(t *testing.T) {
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
	if res.out != "b\n2\na\n1\nc\n3\n" {
		t.Fatalf("stdout = %q, want insertion order", res.out)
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
