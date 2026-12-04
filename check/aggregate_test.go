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

// TestListAggregateElementConstraints pins the split: the numeric aggregates
// (sum/avg) are Int-only, while min/max are Ordered and accept String's byte
// order (EG-3). A non-Ordered element type is refused by the min/max row.
func TestListAggregateElementConstraints(t *testing.T) {
	for _, method := range []string{"sum", "avg"} {
		t.Run(method+" rejects String", func(t *testing.T) {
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
	for _, method := range []string{"min", "max"} {
		t.Run(method+" accepts String", func(t *testing.T) {
			res := checkSource(t, `fn f() -> Result<String, LookupError>
{
  let ss: List<String> = ["a"]
  ss.`+method+`()
}
`)
			if len(res.Errors) != 0 {
				t.Fatalf("List<String>.%s errors = %v, want none", method, res.Errors)
			}
		})
	}
}

// rowsSchema is the declaration every positive/negative field-check test uses.
const rowsSchema = `rows Entry {
  id: Int
  name: String
  value: Int
  owner: Atom
  school: Atom
}
`

// TestGroupedAggregateSurfaceChecksClean is the positive control for the fused
// `*_by` family: every verb types as Map<String, Int> on both the scope receiver
// and the `_for` one-shots, and a declared schema accepts the real fields.
func TestGroupedAggregateSurfaceChecksClean(t *testing.T) {
	src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Map<String, Int>
{
  let s = db.scoped(p)
  let a: Map<String, Int> = s.count_by(.school)
  let b: Map<String, Int> = s.sum_by(.school, .value)
  let c: Map<String, Int> = s.avg_by(.school, .value)
  let d: Map<String, Int> = s.min_by(.school, .value)
  let e: Map<String, Int> = s.max_by(.school, .value)
  let f: Map<String, Int> = db.count_by_for(p, .school)
  let g: Map<String, Int> = db.sum_by_for(p, .school, .value)
  let h: Map<String, Int> = db.avg_by_for(p, .school, .value)
  let i: Map<String, Int> = db.min_by_for(p, .school, .value)
  let j: Map<String, Int> = db.max_by_for(p, .school, .value)
  let _ = a
  let _ = b
  let _ = c
  let _ = d
  let _ = e
  let _ = f
  let _ = g
  let _ = h
  let _ = i
  let _ = j
  s.count_by(.school)
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("grouped aggregate surface errors = %v, want none", res.Errors)
	}
}

// TestAggFieldUndeclaredIsCompileError pins E_AGG_FIELD: with a declared rows
// schema, a field the schema does not declare is rejected at check time. Both
// the value position and the group position are checked.
func TestAggFieldUndeclaredIsCompileError(t *testing.T) {
	cases := []struct {
		name  string
		call  string
		field string
	}{
		{"value", "s.sum(.nonesuch)", "nonesuch"},
		{"group", "s.count_by(.nonesuch)", "nonesuch"},
		{"grouped_value", "s.sum_by(.school, .nonesuch)", "nonesuch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  let _ = ` + tc.call + `
  0
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.EAggField)
			if len(errs) != 1 {
				t.Fatalf("%s E_AGG_FIELD = %d, want 1: %v", tc.call, len(errs), res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			if !strings.Contains(joined, tc.field) {
				t.Errorf("diagnostic should name field %q: %s", tc.field, joined)
			}
			if !strings.Contains(joined, "value") {
				t.Errorf("diagnostic should list declared fields: %s", joined)
			}
		})
	}
}

// TestAggFieldWrongTypeIsCompileError pins E_AGG_TYPE: a declared field of the
// wrong type is a check-time type error, not a runtime surprise.
func TestAggFieldWrongTypeIsCompileError(t *testing.T) {
	cases := []struct {
		name string
		call string
	}{
		{"value_string", "s.sum(.name)"},
		{"group_int", "s.count_by(.value)"},
		{"grouped_value_string", "s.sum_by(.school, .name)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  let _ = ` + tc.call + `
  0
}
`
			res := checkSource(t, src)
			if len(errorsWithCode(res.Errors, belayerr.EAggType)) != 1 {
				t.Fatalf("%s E_AGG_TYPE = %v, want 1: %v", tc.call, errorsWithCode(res.Errors, belayerr.EAggType), res.Errors)
			}
		})
	}
}

// TestAggFieldWithoutSchemaStaysDynamic pins the Q5 fallback: without a `rows`
// declaration a bad field is not a check error; the runtime field guard owns it.
func TestAggFieldWithoutSchemaStaysDynamic(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.sum(.nonesuch)
}
`
	res := checkSource(t, src)
	if hasCode(res.Errors, belayerr.EAggField) || hasCode(res.Errors, belayerr.EAggType) {
		t.Fatalf("no schema must stay dynamic, got %v", res.Errors)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors without a schema: %v", res.Errors)
	}
}

// TestRawGroupedAggregateIdentity pins R3/R5 for the grouped family: without a
// Principal a raw grouped aggregate is E_NO_IDENTITY; with one it is E_SCOPE.
func TestRawGroupedAggregateIdentity(t *testing.T) {
	t.Run("no_identity", func(t *testing.T) {
		res := checkSource(t, `fn report(db: DbRead) -> Map<String, Int>
{
  db.count_by(.school)
}
`)
		errs := errorsWithCode(res.Errors, belayerr.ENoIdentity)
		var agg *belayerr.Err
		for _, e := range errs {
			if strings.Contains(e.Msg, "aggregate") {
				agg = e
				break
			}
		}
		if agg == nil {
			t.Fatalf("raw count_by E_NO_IDENTITY = %d, want the grouped-aggregate diagnostic: %v", len(errs), res.Errors)
		}
		joined := agg.Msg + "\n" + strings.Join(agg.Hints, "\n")
		for _, want := range []string{"Principal", "scoped(p)", "count_by_for"} {
			if !strings.Contains(joined, want) {
				t.Errorf("diagnostic missing %q:\n%s", want, joined)
			}
		}
	})
	t.Run("scope", func(t *testing.T) {
		res := checkSource(t, `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Map<String, Int>
{
  db.count_by(.school)
}
`)
		errs := errorsWithCode(res.Errors, belayerr.EScope)
		if len(errs) != 1 {
			t.Fatalf("raw count_by with Principal E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
		}
	})
}
