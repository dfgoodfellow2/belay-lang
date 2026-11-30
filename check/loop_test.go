package check_test

import (
	"testing"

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
