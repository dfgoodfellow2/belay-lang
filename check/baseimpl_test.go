package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestOrderedImplForBasePrimitive pins that a language-declared primitive can
// be an impl target (M20 Base primitive allowlist).
func TestOrderedImplForBasePrimitive(t *testing.T) {
	src := `impl Ordered for Int {
  fn less(a: Int, b: Int) -> Bool {
    a < b
  }
}
`
	res := checkSource(t, src)
	if len(res.Errors) != 0 {
		t.Fatalf("impl Ordered for Int errors = %v, want none", res.Errors)
	}
}

// TestOrderedImplForUndeclaredStillRejected pins that the allowlist is exactly
// the primitives: a name the language did not declare is still an error.
func TestOrderedImplForUndeclaredStillRejected(t *testing.T) {
	src := `impl Ordered for Ghost {
  fn less(a: Int, b: Int) -> Bool {
    a < b
  }
}
`
	res := checkSource(t, src)
	if len(res.Errors) == 0 {
		t.Fatal("impl Ordered for Ghost: want E_INTERFACE, got none")
	}
	e := res.Errors[0]
	if e.Code != belayerr.EInterface {
		t.Errorf("code = %v, want E_INTERFACE", e.Code)
	}
	if !strings.Contains(e.Msg, "implementing type `Ghost` is not a declared type") {
		t.Errorf("message = %q", e.Msg)
	}
}

// TestSelfTypeSubstitution pins the implicit self-type convention: the
// interface declares `less(a: T, b: T)`, and the impl's `for` type replaces T
// in the comparison. A wrong concrete signature still names the substituted
// type in the diagnostic.
func TestSelfTypeSubstitution(t *testing.T) {
	src := `type Foo {
  n: Int
}

impl Ordered for Foo {
  fn less(a: String, b: String) -> Bool {
    a == b
  }
}
`
	res := checkSource(t, src)
	if len(res.Errors) == 0 {
		t.Fatal("want a signature mismatch, got none")
	}
	msg := res.Errors[0].Msg
	if !strings.Contains(msg, "parameter 1 of `less` is `String`, the interface declares `Foo`") {
		t.Errorf("message = %q, want the self type substituted to Foo", msg)
	}
}

// TestSelfTypeOnlyBaseInterfaces pins M24's scoping: the implicit `T`
// substitution is a Base convention. A USER interface that mentions a declared
// type named T must match it literally; the impl's `for` type is not
// substituted into it.
func TestSelfTypeOnlyBaseInterfaces(t *testing.T) {
	src := `type T {
  n: Int
}

type Foo {
  n: Int
}

interface Box {
  fn get(a: T) -> T
}

impl Box for Foo {
  fn get(a: T) -> T {
    a
  }
}
`
	res := checkSource(t, src)
	if len(res.Errors) != 0 {
		t.Fatalf("user interface T should not self-substitute, errors = %v", res.Errors)
	}
}

// TestBaseOrderedSatisfactionRegistered pins that the AuthorityTable ships the
// Base implementations: no project declaration is needed for Int or String to
// satisfy Ordered, while an unimpl'd type does not.
func TestBaseOrderedSatisfactionRegistered(t *testing.T) {
	src := []byte("fn f() -> Int {\n  1\n}\n")
	p := check.LoadProject([]check.Source{{Name: "a.belay", Src: src}})
	if p.Auth == nil {
		t.Fatal("project has no authority table")
	}
	for _, typ := range []string{"Int", "String"} {
		if !p.Auth.Implemented("Ordered", typ) {
			t.Errorf("Base satisfaction missing: Ordered for %s", typ)
		}
	}
	if p.Auth.Implemented("Ordered", "Bool") {
		t.Error("Bool should not be registered as Ordered (no Base impl)")
	}
}

// TestUserImplRegistered pins that a project impl is registered in the
// authority table, so a bound check can consult it.
func TestUserImplRegistered(t *testing.T) {
	src := []byte(`type Foo {
  n: Int
}

impl Ordered for Foo {
  fn less(a: Foo, b: Foo) -> Bool {
    a.n < b.n
  }
}
`)
	p := check.LoadProject([]check.Source{{Name: "a.belay", Src: src}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v", errs)
	}
	if !p.Auth.Implemented("Ordered", "Foo") {
		t.Error("user impl Ordered for Foo was not registered")
	}
}

// TestNotExprFieldClaimChecks pins that the benign `!` widening does not break
// field-claim checking: an unproven inversion stays a runtime check, not an
// error.
func TestNotExprFieldClaimChecks(t *testing.T) {
	src := `type Counter {
  n: Int where !(n < 0)
}
`
	res := checkSource(t, src)
	if len(res.Errors) != 0 {
		t.Fatalf("field claim !(n < 0) errors = %v, want none", res.Errors)
	}
}
