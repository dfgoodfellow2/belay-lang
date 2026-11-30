package backend

import (
	"strings"
	"testing"
)

// TestLoopCParity is IT-1's backend promise: a program with a collection loop,
// a map loop, and a counted loop produces byte-identical output under the
// interpreter and the compiled C binary. The C emitter lowers a real loop in
// each branch (List, Map, range), so this is the differential check for the
// new control-flow shape.
func TestLoopCParity(t *testing.T) {
	requireCC(t)
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [5, 6, 7]
  for x in xs { let _ = out.print(x) }
  let m: Map<String, Int> = ["a": 1, "b": 2]
  for k, v in m {
    let _ = out.print(k)
    let _ = out.print(v)
  }
  for i in 0..3 at_most(10) { let _ = out.print(i) }
  xs.len()
}
`
	want := runInterpreted(t, src, 1)
	got := runCompiled(t, src, 1)
	if got != want {
		t.Fatalf("loop output diverged:\n--- interpreted ---\n%s\n--- compiled ---\n%s", want, got)
	}
}

// TestLoopEmissionShape pins the lowering's audit surface: the collection loop
// uses the fail-closed source guard and iterates both the List and Map views,
// while the counted loop uses the Int range guard. A truncating or silently
// wrong loop would not carry these guards.
func TestLoopEmissionShape(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1, 2]
  for x in xs { let _ = out.print(x) }
  let m: Map<String, Int> = ["a": 1]
  for k, v in m { let _ = out.print(k) }
  for i in 0..2 at_most(5) { let _ = out.print(i) }
  0
}
`
	csrc := emitProgram(t, src, 1)
	for _, want := range []string{
		"bel_rt_expect_collection",
		"bel_rt_expect_int",
		".nitems",
		".nmap",
		".keys[",
		".values[",
		"bel_tick(g,",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q\n%s", want, csrc)
		}
	}
}
