package interp

import (
	"strings"
	"testing"
)

// TestChainedFieldThenMethod pins the dotted-call fix at run time: a method
// call whose callee is a field path, `r.xs.len()`, reads the intermediate
// field and dispatches the method on the field value. This is the headline
// guarantee — check-green means run-works — so it runs the full source and
// inspects both the printed line and the returned value.
func TestChainedFieldThenMethod(t *testing.T) {
	src := `type Bag {
  label: String
  xs: List<Int>
}

fn main(out: PrintCapability) -> Int
{
  let r = Bag(label: "box", xs: [3, 1, 4, 1, 5])
  let _ = out.print(r.xs.len())
  r.xs.len()
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(5) {
		t.Fatalf("r.xs.len() = %s, want 5", Render(res.val))
	}
	if got := strings.TrimSpace(res.out); got != "5" {
		t.Fatalf("printed %q, want \"5\"", got)
	}
}

// TestChainedFieldThenMethodDeepAndArgTaking exercises the parts of the walk a
// single-segment path does not: more than one intermediate field read
// (`p.bag.xs.len()`) and a method that takes an argument (`r.xs.get(1)`),
// which must still dispatch its args at the resolved field value.
func TestChainedFieldThenMethodDeepAndArgTaking(t *testing.T) {
	src := `type Bag {
  label: String
  xs: List<Int>
}

type Pair {
  bag: Bag
}

fn main(out: PrintCapability) -> Int
{
  let r = Bag(label: "box", xs: [3, 1, 4, 1, 5])
  let p = Pair(bag: r)
  let _ = out.print(p.bag.xs.len())
  let _ = out.print(r.xs.get(1))
  p.bag.xs.len()
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(5) {
		t.Fatalf("p.bag.xs.len() = %s, want 5", Render(res.val))
	}
	lines := strings.Split(strings.TrimSpace(res.out), "\n")
	if len(lines) != 2 || lines[0] != "5" || lines[1] != "Result.ok(1)" {
		t.Fatalf("printed %q, want \"5\\nResult.ok(1)\"", res.out)
	}
}

// TestChainedFieldThenMethodMissingField names the failure honestly at run
// time too: a typo in an intermediate field points at the full callee path,
// not a bare segment.
func TestChainedFieldThenMethodMissingField(t *testing.T) {
	src := `type Bag {
  xs: List<Int>
}

fn main() -> Int
{
  let r = Bag(xs: [1, 2])
  r.nosuch.len()
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("r.nosuch.len() ran; want a loud unresolved-field error")
	}
	if !strings.Contains(res.err.Msg, "r.nosuch") {
		t.Fatalf("error = %q, want the full callee path named", res.err.Msg)
	}
}
