package check_test

import (
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestCollectionLoopEffectOnly pins IT-1's central rule: a loop body is
// effect-only. A Unit-producing statement list is clean; a body that tries to
// carry a value is E_TYPE with the accumulation escape named in the hints.
func TestCollectionLoopEffectOnly(t *testing.T) {
	ok := checkSource(t, `fn f(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1, 2, 3]
  for x in xs {
    let _ = out.print(x)
  }
  xs.len()
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("effect-only loop: %v", ok.Errors)
	}

	// A body whose final expression produces Int is an accumulator attempt:
	// the loop is effect-only, so the value is the shape error.
	bad := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  for x in xs {
    x + 1
  }
  0
}
`)
	if !hasCode(bad.Errors, belayerr.EType) {
		t.Fatalf("accumulation attempt errors = %v, want E_TYPE", bad.Errors)
	}
	if !hasHint(bad.Errors[0], "a loop body is effect-only: every statement produces Unit") {
		t.Fatalf("accumulation hints = %v, want the effect-only hint", bad.Errors[0].Hints)
	}
}

// TestCollectionLoopMapAndNesting pins the two collection sources and legal
// nesting: a Map loop binds key and value, and a loop inside a loop is the
// product shape (the bound is structural, not a rejection).
func TestCollectionLoopMapAndNesting(t *testing.T) {
	res := checkSource(t, `fn f(out: PrintCapability) -> Int
{
  let m: Map<String, Int> = ["a": 1, "b": 2]
  for k, v in m {
    let _ = out.print(k)
    let _ = out.print(v)
  }
  let xs: List<Int> = [1, 2]
  let ys: List<Int> = [3, 4]
  for x in xs {
    for y in ys {
      let _ = out.print(x + y)
    }
  }
  m.len() + xs.len()
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("map + nested loops: %v", res.Errors)
	}

	// A Map needs both binders; one is a shape error, not a silent key walk.
	oneBinder := checkSource(t, `fn f() -> Int
{
  let m: Map<String, Int> = ["a": 1]
  for k in m {
    let _ = k
  }
  0
}
`)
	if !hasCode(oneBinder.Errors, belayerr.EType) {
		t.Fatalf("map with one binder errors = %v, want E_TYPE", oneBinder.Errors)
	}
}

// TestCollectionLoopNotACollection pins E_ITER_NOT_COLLECTION: only a finite,
// typed List or Map is iterable. An Int source is the counted form's job.
func TestCollectionLoopNotACollection(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  let n: Int = 3
  for x in n {
    let _ = x
  }
  0
}
`)
	if !hasCode(res.Errors, belayerr.EIterNotCollection) {
		t.Fatalf("Int loop source errors = %v, want E_ITER_NOT_COLLECTION", res.Errors)
	}
	if !hasHint(res.Errors[0], "or use the counted form `for i in 0..n at_most(N)` for a numeric loop") {
		t.Fatalf("not-a-collection hints = %v, want the counted-loop hint", res.Errors[0].Hints)
	}
}

// TestCollectionLoopNoEarlyExit pins E_LOOP_ESCAPE for every early-exit
// spelling the body parser intercepts. A loop visits every element exactly
// once, so none of these is part of the shape.
func TestCollectionLoopNoEarlyExit(t *testing.T) {
	for _, kw := range []string{"break", "continue", "return", "goto"} {
		t.Run(kw, func(t *testing.T) {
			res := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  for x in xs {
    `+kw+`
  }
  0
}
`)
			if !hasCode(res.Errors, belayerr.ELoopEscape) {
				t.Fatalf("%s in loop errors = %v, want E_LOOP_ESCAPE", kw, res.Errors)
			}
		})
	}
}

// TestCountedLoopParsesAndTypes pins the IT-1 boundary: the counted form is
// parsed and its range types as Int, but its bound semantics are IT-2. A
// counted loop is not rejected by IT-1 merely for being counted.
func TestCountedLoopParsesAndTypes(t *testing.T) {
	res := checkSource(t, `fn f(out: PrintCapability) -> Int
{
  for i in 0..3 at_most(10) {
    let _ = out.print(i)
  }
  0
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("counted loop: %v", res.Errors)
	}

	badRange := checkSource(t, `fn f(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1]
  for i in xs..3 at_most(10) {
    let _ = out.print(i)
  }
  0
}
`)
	if !hasCode(badRange.Errors, belayerr.EType) {
		t.Fatalf("non-Int range bound errors = %v, want E_TYPE", badRange.Errors)
	}
}

// TestCountedLoopRequiresBound pins IT-2's sharpest rule: a counted loop with
// no `at_most(N)` is E_LOOP_UNBOUNDED, a hard check error (not an advisory),
// because the declared cap is the loop's fuel. The A1 hints name the exact
// repair and the two bounded alternatives.
func TestCountedLoopRequiresBound(t *testing.T) {
	res := checkSource(t, `fn f(out: PrintCapability) -> Int
{
  let n: Int = 3
  for i in 0..n {
    let _ = out.print(i)
  }
  0
}
`)
	var got *belayerr.Err
	for _, e := range res.Errors {
		if e.Code == belayerr.ELoopUnbounded {
			got = e
			break
		}
	}
	if got == nil {
		t.Fatalf("unbounded counted loop errors = %v, want E_LOOP_UNBOUNDED", res.Errors)
	}
	for _, hint := range []string{
		"add the bound: `for i in 0..n at_most(100) { ... }`",
		"or iterate a collection, whose length is the bound: `for x in xs { ... }`",
		"or use recursion with `requires decreases(xs)` when the shape genuinely needs it",
	} {
		if !hasHint(got, hint) {
			t.Errorf("E_LOOP_UNBOUNDED hints = %v, want %q", got.Hints, hint)
		}
	}
}

// TestCountedLoopBoundClaim pins the bound as a contract: the header `at_most`
// emits the same `n <= N` inequality the policy form states, recorded on the
// function summary. A literal range is PROVEN by the z3-free prover; a symbolic
// range is an honest UNKNOWN (the runtime guard enforces it).
func TestCountedLoopBoundClaim(t *testing.T) {
	proven := checkSource(t, `fn f(out: PrintCapability) -> Int
{
  for i in 0..10 at_most(20) {
    let _ = out.print(i)
  }
  0
}
`)
	if len(proven.Errors) != 0 {
		t.Fatalf("bounded literal loop: %v", proven.Errors)
	}
	claim, ok := loopClaim(proven, "ensures at_most(20, 10)")
	if !ok {
		t.Fatalf("claims = %v, want the derived bound claim", proven.Claims)
	}
	if claim.Status != check.ClaimProven {
		t.Fatalf("literal bound status = %s, want proven", claim.Status)
	}
	if bounds := loopBounds(t, proven, "f"); len(bounds) != 1 || bounds[0].Claim != "ensures at_most(20, 10)" {
		t.Fatalf("summary loop bounds = %v, want one derived claim", bounds)
	}

	symbolic := checkSource(t, `fn f(out: PrintCapability, n: Int) -> Int
{
  for i in 0..n at_most(10) {
    let _ = out.print(i)
  }
  0
}
`)
	if len(symbolic.Errors) != 0 {
		t.Fatalf("bounded symbolic loop: %v", symbolic.Errors)
	}
	claim, ok = loopClaim(symbolic, "ensures at_most(10, n)")
	if !ok {
		t.Fatalf("claims = %v, want the derived symbolic bound claim", symbolic.Claims)
	}
	if claim.Status != check.ClaimUnproven {
		t.Fatalf("symbolic bound status = %s, want unproven", claim.Status)
	}
}

// loopClaim finds one advisory contract claim by its rendered text.
func loopClaim(res *check.Result, text string) (check.ContractClaim, bool) {
	for _, c := range res.Claims {
		if c.Claim == text {
			return c, true
		}
	}
	return check.ContractClaim{}, false
}

// loopBounds returns the recorded bound claims for one function summary.
func loopBounds(t *testing.T, res *check.Result, fn string) []check.LoopBound {
	t.Helper()
	if res.Summary == nil {
		t.Fatalf("nil summary")
	}
	for _, f := range res.Summary.Functions {
		if f.Name == fn {
			return f.LoopBounds
		}
	}
	t.Fatalf("no summary for %s", fn)
	return nil
}
