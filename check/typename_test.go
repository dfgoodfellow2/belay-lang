package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestUnknownTypeDiagnosed pins the unapplied-head rule: a type name that
// names nothing is E_UNKNOWN_TYPE, with did-you-mean candidates when a known
// name is close.
func TestUnknownTypeDiagnosed(t *testing.T) {
	res := checkSource(t, `fn ghost(x: Ghost) -> Ghost
{
  x
}
`)
	errs := resultErrorsWithCode(res, belayerr.EUnknownType)
	if len(errs) == 0 {
		t.Fatalf("Ghost signature errors = %v, want E_UNKNOWN_TYPE", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "unknown type: Ghost") {
		t.Errorf("message = %q, want the type named", errs[0].Msg)
	}

	typo := checkSource(t, `fn f(x: Strng) -> Int
{
  0
}
`)
	errs = resultErrorsWithCode(typo, belayerr.EUnknownType)
	if len(errs) == 0 {
		t.Fatalf("Strng signature errors = %v, want E_UNKNOWN_TYPE", typo.Errors)
	}
	if !hasHint(errs[0], "did you mean `String`?") {
		t.Errorf("hints = %v, want a String suggestion", errs[0].Hints)
	}
}

// TestKnownAndOpaqueTypeNamesAccepted pins the accepted surface: Base types,
// collection applications, generic type parameters, taint wrappers, and the
// applied opaque type scheme (`Principal<Student>`) all check clean.
func TestKnownAndOpaqueTypeNamesAccepted(t *testing.T) {
	res := checkSource(t, `fn ok<T: Ordered>(r: Row, u: Unit, xs: List<Int>, t: T, s: Tainted<String>, p: Principal<Student>) -> Int
{
  0
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("accepted type names errors = %v, want none", res.Errors)
	}
}

// TestUnknownTypeArgumentDiagnosed pins that a KNOWN head resolves its
// arguments, so an opaque-scheme exemption cannot hide a typo inside List.
func TestUnknownTypeArgumentDiagnosed(t *testing.T) {
	res := checkSource(t, `fn f(xs: List<Ghost>) -> Int
{
  0
}
`)
	errs := resultErrorsWithCode(res, belayerr.EUnknownType)
	if len(errs) == 0 {
		t.Fatalf("List<Ghost> errors = %v, want E_UNKNOWN_TYPE", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "unknown type: Ghost") {
		t.Errorf("message = %q, want the argument named", errs[0].Msg)
	}
}

// TestBaseTypeNameReserved pins that the new Base value types are reserved:
// a user `type Unit` is E_COLLISION, exactly like `type Result`.
func TestBaseTypeNameReserved(t *testing.T) {
	res := checkSource(t, `type Unit {
  n: Int
}

fn main() -> Int
{
  0
}
`)
	if !hasCode(res.Errors, belayerr.ECollision) {
		t.Fatalf("type Unit errors = %v, want E_COLLISION", res.Errors)
	}
}
