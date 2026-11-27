package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// M25: Base condition verbs are Bool-valued expressions, not citation-only.
// This is the closed M9a limitation: `let ok = is_positive(n)` types as Bool
// and the runtime evaluates it with the citation semantics.
func TestValuePositionBaseConditionVerbs(t *testing.T) {
	res := checkSource(t, `fn f(n: Int, s: String) -> Bool
{
  let a = is_positive(n)
  let b = is_empty(s)
  let c = divisible_by(n, 2)
  let d = in_range(0, n, 10)
  let e = is_equal(n, 0) or nonempty(s)
  a and b and c and d and e
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("value-position Base verbs should check clean: %v", res.Errors)
	}
	fn, ok := res.Summary.Function("f")
	if !ok {
		t.Fatal("missing summary for f")
	}
	if got, want := fn.Return.String(), "Bool"; got != want {
		t.Fatalf("return type = %s, want %s", got, want)
	}
}

func TestValuePositionBaseVerbArityIsChecked(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Bool
{
  is_positive(n, n)
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EType {
		t.Fatalf("code = %s, want %s", e.Code, belayerr.EType)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "fixed arity") {
		t.Errorf("arity hint missing: %v", e.Hints)
	}
}

func TestValuePositionBaseVerbArgumentSortsAreChecked(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Bool
{
  is_positive("nope")
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EType || !strings.Contains(e.Msg, "String") || !strings.Contains(e.Msg, "Int") {
		t.Fatalf("want a String/Int E_TYPE, got %s: %s", e.Code, e.Msg)
	}
}

func TestValuePositionBaseVerbNamedArgs(t *testing.T) {
	clean := checkSource(t, `fn f(n: Int) -> Bool
{
  is_positive(value: n)
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("declared label should be accepted: %v", clean.Errors)
	}

	res := checkSource(t, `fn f(n: Int) -> Bool
{
  is_positive(vale: n)
}
`)
	if len(res.Errors) != 1 || res.Errors[0].Code != belayerr.ENamedArg {
		t.Fatalf("errors = %v, want one E_NAMED_ARG", res.Errors)
	}
	if !strings.Contains(strings.Join(res.Errors[0].Hints, "\n"), "did you mean `value`?") {
		t.Errorf("named-arg hints missing did-you-mean: %v", res.Errors[0].Hints)
	}
}

func TestDeclaredFunctionShadowsBaseVerbName(t *testing.T) {
	// A project declaration of the same spelling keeps its meaning: the Base
	// table is a fallback, never a reserved takeover.
	res := checkSource(t, `fn is_positive(n: Int) -> Int
{
  n
}

fn f() -> Int
{
  let x: Int = is_positive(3)
  x
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("declared function should win over the Base verb: %v", res.Errors)
	}
}

// M25 precision: a field read on a known enum is rejected at check time. This
// closes the `db.row(2).name` gap, where the M2 opaque rule let the read pass
// `check` and fail at run time. A declared struct keeps typing normally.
func TestEnumFieldAccessIsRejected(t *testing.T) {
	res := checkSource(t, `role Student

fn main(p: Principal<Student>, db: DbCapability) -> String
{
  let r = db.row_for(p, 2)
  r.name
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EType {
		t.Fatalf("code = %s, want %s", e.Code, belayerr.EType)
	}
	if !strings.Contains(e.Msg, "Result") || !strings.Contains(e.Msg, "name") {
		t.Fatalf("message should name Result and the field: %q", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "dispatch") || !strings.Contains(joined, "ok") {
		t.Errorf("hints should point at dispatch and its cases:\n%s", joined)
	}
}

func TestDeclaredStructFieldReadStillTypes(t *testing.T) {
	res := checkSource(t, `type Pair {
  left: Int
  right: Int
}

fn f(p: Pair) -> Int
{
  p.left
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("declared struct field read should remain clean: %v", res.Errors)
	}
	fn, ok := res.Summary.Function("f")
	if !ok || fn.Return.String() != "Int" {
		t.Fatalf("return = %v, want Int", fn.Return)
	}
}

// M25 also pins the already-working half: capability methods in value position
// retain their declared return type and still record their effect. The call's
// position never changes the effect boundary.
func TestCapabilityCallsInValuePositionRecordEffects(t *testing.T) {
	res := checkSource(t, `role Student

fn main(p: Principal<Student>, db: DbCapability, out: PrintCapability) -> Int
{
  let c = db.count_for(p)
  let r = db.row_for(p, 2)
  let _ = out.print(r)
  c
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("capability value-position calls should check clean: %v", res.Errors)
	}
	fn, ok := res.Summary.Function("main")
	if !ok {
		t.Fatal("missing summary for main")
	}
	seen := map[string]bool{}
	for _, e := range fn.Effects {
		seen[e.Capability+"."+e.Method] = true
	}
	for _, want := range []string{"db.count_for", "db.row_for", "out.print"} {
		if !seen[want] {
			t.Errorf("effect %s not recorded; effects = %v", want, fn.Effects)
		}
	}
}
