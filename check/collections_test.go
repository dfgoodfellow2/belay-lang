package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestCollectionLiteralsType pins M15 decision 2: a collection literal has no
// self-inferred type. An annotated binding is clean; a bare one is E_TYPE with
// the exact annotate hint; a mixed literal is an element-wise E_TYPE.
func TestCollectionLiteralsType(t *testing.T) {
	ok := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  let m: Map<String, Int> = ["apsis": 1]
  let e: List<Int> = []
  let em: Map<String, Int> = [:]
  xs.len() + m.len() + e.len() + em.len()
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("annotated literals: %v", ok.Errors)
	}

	bare := checkSource(t, `fn f() -> Int
{
  let xs = [1, 2, 3]
  xs.len()
}
`)
	if len(bare.Errors) != 1 || bare.Errors[0].Code != belayerr.EType {
		t.Fatalf("bare literal errors = %v, want one E_TYPE", bare.Errors)
	}
	if !hasHint(bare.Errors[0], "collection literal requires a type — annotate the binding") {
		t.Fatalf("bare literal hints = %v, want the annotate hint", bare.Errors[0].Hints)
	}

	mixed := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, "two"]
  xs.len()
}
`)
	if !hasCode(mixed.Errors, belayerr.EType) {
		t.Fatalf("mixed literal errors = %v, want E_TYPE", mixed.Errors)
	}
}

// TestCollectionMethodsType pins the parametric builtin signatures. M16:
// `get`/`first` return Base `Result<..., LookupError>` values, because a
// lookup miss is an expected failure, not a crash.
func TestCollectionMethodsType(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  let ys = xs.push(4)
  let m: Map<String, Int> = ["a": 1]
  let m2 = m.set("b", 2)
  let ks: List<String> = m2.keys()
  let vs: List<Int> = m2.values()
  let a: Result<Int, LookupError> = xs.first()
  let b: Result<Int, LookupError> = xs.get(0)
  let c: Result<Int, LookupError> = m.get("a")
  let _ = a
  let _ = b
  let _ = c
  xs.len() + xs.count() + xs.sum() + ys.len() + m.len() + ks.len() + vs.len()
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("collection methods: %v", res.Errors)
	}

	sumWrong := checkSource(t, `fn f() -> Int
{
  let ss: List<String> = ["a"]
  ss.sum()
}
`)
	if !hasCode(sumWrong.Errors, belayerr.EType) {
		t.Fatalf("sum on List<String> errors = %v, want E_TYPE", sumWrong.Errors)
	}
}

// TestCollectionStaticBounds pins the division-precedent policy's static half:
// a literal index against a list of statically known length is rejected now;
// a symbolic index returns a Result err VALUE at run time (M16).
func TestCollectionStaticBounds(t *testing.T) {
	res := checkSource(t, `fn f() -> Result<Int, LookupError>
{
  let xs: List<Int> = [1, 2]
  xs.get(2)
}
`)
	if !hasCode(res.Errors, belayerr.EType) {
		t.Fatalf("out-of-range literal errors = %v, want E_TYPE", res.Errors)
	}
	if len(res.Errors) == 0 || !strings.Contains(strings.Join(res.Errors[0].Hints, "\n"), "index out of bounds") {
		t.Fatalf("hints = %v, want an index-out-of-bounds hint", hintSet(res.Errors))
	}

	sym := checkSource(t, `fn f(i: Int) -> Result<Int, LookupError>
{
  let xs: List<Int> = [1, 2]
  xs.get(i)
}
`)
	if len(sym.Errors) != 0 {
		t.Fatalf("symbolic index must stay a runtime value: %v", sym.Errors)
	}
}

// TestComprehensionType pins the self-inferred exception and the filter typing.
func TestComprehensionType(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  let evens = [x for x in xs where 1 < x]
  let doubled: List<Int> = [x * 2 for x in xs]
  evens.len() + doubled.len()
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("comprehension: %v", res.Errors)
	}

	badFilter := checkSource(t, `fn f() -> Int
{
  let xs: List<Int> = [1, 2]
  let ys = [x for x in xs where x]
  ys.len()
}
`)
	if !hasCode(badFilter.Errors, belayerr.EType) {
		t.Fatalf("non-Bool filter errors = %v, want E_TYPE", badFilter.Errors)
	}
}

// TestCollectionTaintComposes pins element-wise taint: a tainted element may not
// flow into a clean element position, and a tainted read may not flow into Int.
func TestCollectionTaintComposes(t *testing.T) {
	res := checkSource(t, `fn take(xs: List<Tainted<Int>>) -> Int
{
  let clean: List<Int> = xs
  clean.len()
}
`)
	if !hasCode(res.Errors, belayerr.ETaint) {
		t.Fatalf("List<Tainted<Int>> -> List<Int> errors = %v, want E_TAINT", res.Errors)
	}

	read := checkSource(t, `fn take(xs: List<Tainted<Int>>) -> Int
{
  let r: Result<Tainted<Int>, LookupError> = xs.get(0)
  dispatch r on Result {
    when ok(v) {
      let n: Int = v
      let _ = n
    }
    when err(e) {
      let _ = e
    }
  }
  0
}
`)
	if !hasCode(read.Errors, belayerr.ETaint) {
		t.Fatalf("tainted get payload into Int errors = %v, want E_TAINT", read.Errors)
	}
}

func hasCode(errs belayerr.List, code belayerr.Code) bool {
	for _, e := range errs {
		if e.Code == code {
			return true
		}
	}
	return false
}

func hasHint(e *belayerr.Err, hint string) bool {
	for _, h := range e.Hints {
		if h == hint {
			return true
		}
	}
	return false
}

func hintSet(errs belayerr.List) []string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Hints...)
	}
	return out
}
