package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// TestGenericBodyCheckedOnce pins the Dafny model: the body of a generic fn is
// checked ONCE with T abstract. An Ordered bound admits `<`; an unbounded
// parameter does not.
func TestGenericBodyCheckedOnce(t *testing.T) {
	ok := checkSource(t, `fn less_or_equal<T: Ordered>(a: T, b: T) -> Bool
{
  a < b
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("generic body with Ordered bound errors = %v, want none", ok.Errors)
	}

	identity := checkSource(t, `fn ident<T>(x: T) -> T
{
  x
}
`)
	if len(identity.Errors) != 0 {
		t.Fatalf("unbounded identity errors = %v, want none", identity.Errors)
	}

	unbounded := checkSource(t, `fn compare<T>(a: T, b: T) -> Bool
{
  a < b
}
`)
	if len(unbounded.Errors) != 2 {
		t.Fatalf("unbounded `<` errors = %d, want 2: %v", len(unbounded.Errors), unbounded.Errors)
	}
	if !strings.Contains(strings.Join(unbounded.Errors[0].Hints, "\n"), "bound `Ordered`") {
		t.Errorf("hint should name the Ordered bound: %v", unbounded.Errors[0].Hints)
	}
}

// TestGenericCallInferenceAndInstantiation pins call-site inference: a concrete
// argument determines T, the bound is satisfied via the Base impl, and the
// instantiation is recorded for monomorphization.
func TestGenericCallInferenceAndInstantiation(t *testing.T) {
	res := checkSource(t, `fn choose<T: Ordered>(a: T, b: T) -> T
{
  a
}

fn invoke() -> Int
{
  choose(1, 2)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("generic call errors = %v, want none", res.Errors)
	}
	if len(res.Instantiations) != 1 {
		t.Fatalf("instantiations = %+v, want one", res.Instantiations)
	}
	inst := res.Instantiations[0]
	if inst.Function != "choose" || inst.Caller != "invoke" {
		t.Errorf("instantiation = %+v, want choose called from invoke", inst)
	}
	if len(inst.TypeArgs) != 1 || inst.TypeArgs[0] != "Int" {
		t.Errorf("type args = %v, want [Int]", inst.TypeArgs)
	}
}

// TestGenericBoundUnsatisfied pins E_TYPE naming the bound and the type.
func TestGenericBoundUnsatisfied(t *testing.T) {
	res := checkSource(t, `type Foo {
  n: Int
}

fn choose<T: Ordered>(a: T, b: T) -> T
{
  a
}

fn invoke(a: Foo, b: Foo) -> Foo
{
  choose(a, b)
}
`)
	if len(res.Errors) == 0 {
		t.Fatal("want E_TYPE for an unsatisfied bound, got none")
	}
	e := res.Errors[0]
	if e.Code != belayerr.EType {
		t.Errorf("code = %v, want E_TYPE", e.Code)
	}
	if !strings.Contains(e.Msg, "`Foo` does not satisfy `Ordered`") {
		t.Errorf("message = %q, want `Foo` does not satisfy `Ordered`", e.Msg)
	}
	if len(res.Instantiations) != 0 {
		t.Errorf("a failed bound check must not record an instantiation: %+v", res.Instantiations)
	}
}

// TestGenericProofOnce is the headline M20 proof result: a generic fn's contract
// is PROVEN once with T abstract, using the Ordered laws as assumptions.
func TestGenericProofOnce(t *testing.T) {
	requireZ3(t)
	src := []byte(`fn promised<T: Ordered>(a: T, b: T) -> T
  requires less(a, b)
  ensures !less(b, a)
{
  a
}
`)
	p := check.LoadProject([]check.Source{{Name: "generic.belay", Src: src}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v", errs)
	}
	res := p.Prove(z3Solver(), check.ProofOptions{})
	if res.Proven != 1 || res.Unknown != 0 || res.Violated != 0 {
		t.Fatalf("generic proof = %d proven, %d unknown, %d violated; want 1/0/0: %v",
			res.Proven, res.Unknown, res.Violated, res.Claims)
	}
	if res.Claims[0].Function != "promised" {
		t.Errorf("claim function = %q, want promised", res.Claims[0].Function)
	}
	if !strings.Contains(res.Claims[0].Claim, "!less(b, a)") {
		t.Errorf("claim = %q, want the compound ensures", res.Claims[0].Claim)
	}
}

// TestOrderedImplLaws pins per-impl law proving: the Int impl's three laws are
// PROVEN (linear arithmetic after the body is inlined); the String impl's
// byte-order laws are honestly UNKNOWN (outside the Int fragment).
func TestOrderedImplLaws(t *testing.T) {
	requireZ3(t)
	var intImpl, stringImpl *syntax.ImplDecl
	for _, d := range syntax.BaseImpls() {
		switch d.For {
		case "Int":
			intImpl = d
		case "String":
			stringImpl = d
		}
	}
	if intImpl == nil || stringImpl == nil {
		t.Fatal("Base impls missing Ordered for Int/String")
	}

	intClaims := check.ProveImplLaws(z3Solver(), check.ProofOptions{}, []*syntax.ImplDecl{intImpl})
	if len(intClaims) != 3 {
		t.Fatalf("Int impl laws = %d claims, want 3: %v", len(intClaims), intClaims)
	}
	for _, c := range intClaims {
		if c.Verdict.Kind != check.VerdictProven {
			t.Errorf("Int law %q = %v, want PROVEN", c.Claim, c.Verdict.Kind)
		}
	}

	stringClaims := check.ProveImplLaws(z3Solver(), check.ProofOptions{}, []*syntax.ImplDecl{stringImpl})
	if len(stringClaims) != 3 {
		t.Fatalf("String impl laws = %d claims, want 3", len(stringClaims))
	}
	for _, c := range stringClaims {
		if c.Verdict.Kind == check.VerdictProven {
			t.Errorf("String byte-order law %q must not be claimed proven (%v)", c.Claim, c.Verdict)
		}
	}
}

// TestStringOrderingChecks pins that byte-order `<` is defined over String.
func TestStringOrderingChecks(t *testing.T) {
	res := checkSource(t, `fn before(a: String, b: String) -> Bool
{
  a < b
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("String `<` errors = %v, want none", res.Errors)
	}
}
