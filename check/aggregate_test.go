package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestAggregateSurfaceChecksClean is the positive control for IT-3: the scoped
// receiver and the `_for` one-shots type as the family table says. sum is Int;
// avg/min/max are Result<Int, LookupError>.
func TestAggregateSurfaceChecksClean(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Result<Int, LookupError>
{
  let s = db.scoped(p)
  let a: Int = s.sum(.value)
  let b: Result<Int, LookupError> = s.avg(.value)
  let c: Result<Int, LookupError> = s.min(.value)
  let d: Result<Int, LookupError> = s.max(.value)
  let e: Int = db.sum_for(p, .value)
  let f: Result<Int, LookupError> = db.avg_for(p, .value)
  let g: Result<Int, LookupError> = db.min_for(p, .value)
  let h: Result<Int, LookupError> = db.max_for(p, .value)
  let _ = a
  let _ = b
  let _ = c
  let _ = d
  let _ = e
  let _ = f
  let _ = g
  let _ = h
  s.max(.value)
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("aggregate surface errors = %v, want none", res.Errors)
	}
}

// TestRawAggregateWithoutPrincipalIsNoIdentity pins Q12/R3: a raw aggregate has
// no scope to prove its row set, and without a Principal it has no identity at
// all. The repair is the scoped receiver or the `_for` one-shot.
func TestRawAggregateWithoutPrincipalIsNoIdentity(t *testing.T) {
	for _, method := range []string{"sum", "avg", "min", "max"} {
		t.Run(method, func(t *testing.T) {
			res := checkSource(t, `fn report(db: DbRead) -> Int
{
  let x = db.`+method+`(.value)
  let _ = x
  0
}
`)
			errs := errorsWithCode(res.Errors, belayerr.ENoIdentity)
			// The declaration-level R3 blanket also fires (a DbRead with no
			// Principal); the aggregate diagnostic is the second one. Assert
			// the aggregate-specific diagnostic is present and points at the
			// repairs.
			var agg *belayerr.Err
			for _, e := range errs {
				if strings.Contains(e.Msg, "aggregate") {
					agg = e
					break
				}
			}
			if agg == nil {
				t.Fatalf("raw %s E_NO_IDENTITY = %d, want an aggregate diagnostic: %v", method, len(errs), res.Errors)
			}
			joined := agg.Msg + "\n" + strings.Join(agg.Hints, "\n")
			for _, want := range []string{"Principal", "scoped(p)", method + "_for"} {
				if !strings.Contains(joined, want) {
					t.Errorf("diagnostic missing %q:\n%s", want, joined)
				}
			}
		})
	}
}

// TestRawAggregateWithPrincipalIsScope pins the other half of R3/R5: a
// declaration that HAS a Principal may not reach the raw aggregate; the scope
// (or the `_for` one-shot) is the only legal shape.
func TestRawAggregateWithPrincipalIsScope(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  db.sum(.value)
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("raw aggregate with Principal E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"scoped(p)", "sum_for", "scope: Student"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestAggregateFieldSelectorIsAtom pins the field selector's shape: an aggregate
// names a row field with an atom, not a String expression.
func TestAggregateFieldSelectorIsAtom(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.sum("value")
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("String field selector E_TYPE = %d, want 1: %v", len(errs), res.Errors)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "atom literal") {
		t.Errorf("hints should name the atom literal: %v", errs[0].Hints)
	}
}

// TestListAggregateRequiresIntElements pins the element constraint for the whole
// family, not just sum.
func TestListAggregateRequiresIntElements(t *testing.T) {
	for _, method := range []string{"sum", "avg", "min", "max"} {
		t.Run(method, func(t *testing.T) {
			res := checkSource(t, `fn f() -> Int
{
  let ss: List<String> = ["a"]
  let _ = ss.`+method+`()
  0
}
`)
			if !hasCode(res.Errors, belayerr.EType) {
				t.Fatalf("List<String>.%s errors = %v, want E_TYPE", method, res.Errors)
			}
		})
	}
}
