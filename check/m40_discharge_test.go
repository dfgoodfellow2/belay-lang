package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// This file is M40 batch 3: the contract union and the order-independent
// whole-program discharge check. Before this batch a dotted call saw only the
// interface's `requires`, and RequiresDischargeFor returned the FIRST matching
// impl summary. Both made the verdict depend on declaration order: an impl that
// promises more than its interface was invisible at the call site, and one
// guard-dropping impl could be masked by a sibling without a discharge. These
// tests pin the two halves directly, independent of the CLI and the corpus.

// m40DischargeIfaceAndAccount is the shared prefix for the order tests: an
// interface with a weak precondition, a field claim only a `requires` can
// discharge, and two implementing types (one plain, one that relies on the
// interface's `requires` to construct a guarded Account).
const m40DischargePrefix = `capability AcctStore: AcctSource

interface AcctSource read {
  fn fetch(n: Int) -> Int
    requires smt.ge(n, 0)
}

type Account {
  balance: Int where balance >= 0
}

type SourceA {
  seed: Int
}

type SourceB {
  seed: Int
}

`

const m40DischargePlainImpl = `impl AcctSource for SourceA {
  fn fetch(n: Int) -> Int {
    n
  }
}

`

const m40DischargeGuardedImpl = `impl AcctSource for SourceB {
  fn fetch(n: Int) -> Int {
    let a = Account(balance: n)
    a.balance
  }
}

`

// m40DischargeWorld provides the capability the signature names, so the project
// loads in project world `local` instead of being rejected as E_WORLD.
const m40DischargeWorld = `fn drain(src: AcctSource) -> Int {
  src.fetch(0)
}

world local {
  fs_root: "/tmp/belay-m40-discharge-fs"
  capability AcctStore: AcctSource
}
`

// loadM40Project loads one self-contained source in world `local` and requires
// it to be free of load diagnostics, so a test failure is about the discharge
// property rather than a malformed program.
func loadM40Project(t *testing.T, src string) *check.Project {
	t.Helper()
	p := check.LoadProjectInWorld([]check.Source{{Name: "m40_discharge.belay", Src: []byte(src)}}, "local")
	if len(p.Files) != 1 {
		t.Fatalf("project has %d files, want 1", len(p.Files))
	}
	if errs := p.Files[0].Errors; len(errs) > 0 {
		t.Fatalf("fixture has load diagnostics: %v", errs)
	}
	return p
}

// TestM40RequiresDischargeForIsOrderIndependent pins the whole-program half of
// the fix: with one guard-dropping impl and one plain impl, the answer is true
// regardless of which impl is declared first (the pre-M40 first-match bug
// returned false when the plain impl came first).
func TestM40RequiresDischargeForIsOrderIndependent(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "plain impl first",
			src:  m40DischargePrefix + m40DischargePlainImpl + m40DischargeGuardedImpl + m40DischargeWorld,
		},
		{
			name: "guarded impl first",
			src:  m40DischargePrefix + m40DischargeGuardedImpl + m40DischargePlainImpl + m40DischargeWorld,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := loadM40Project(t, tc.src)
			if !p.RequiresDischargeFor("AcctSource.fetch") {
				t.Fatal("RequiresDischargeFor = false, want true: one implementor dropped its field guard")
			}
		})
	}
}

// TestM40RequiresDischargeForWithoutGuardedImpl documents the other direction:
// when every implementor discharges without a `requires`, the call site has no
// special obligation and nothing is over-rejected.
func TestM40RequiresDischargeForWithoutGuardedImpl(t *testing.T) {
	src := m40DischargePrefix + m40DischargePlainImpl + m40DischargeWorld
	p := loadM40Project(t, src)
	if p.RequiresDischargeFor("AcctSource.fetch") {
		t.Fatal("RequiresDischargeFor = true, want false: no implementor relies on `requires`")
	}
}

// m40UnionSource is a one-impl program whose interface asks for `smt.ge(n, 0)`
// and whose implementation asks for the stronger `smt.ge(n, 10)`. A call passes
// the literal 5, so the caller must prove both.
func m40UnionSource(t *testing.T) []byte {
	t.Helper()
	return []byte(`interface AcctSource read {
  fn fetch(n: Int) -> Int
    requires smt.ge(n, 0)
}

type Source {
  seed: Int
}

`)
}

// m40UnionClaims returns the claim texts generated for the dotted call in a
// program built from the shared prefix plus impl and caller fragments.
func m40UnionClaims(t *testing.T, impl, caller string) []string {
	t.Helper()
	src := append(m40UnionSource(t), []byte(impl+caller)...)
	f, err := syntax.Parse("m40_union.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	summary := check.Check(src, f).Summary
	var claims []string
	for _, c := range check.ProveCalls(src, f, summary, fakeSolver{}) {
		if c.Kind == "call" && c.Callee == "AcctSource.fetch" {
			claims = append(claims, c.Claim)
		}
	}
	return claims
}

// TestM40CallObligationIncludesImplRequires pins the union at the call site: the
// obligation set is the interface's `requires` AND every implementor's, so the
// stronger impl precondition appears in the caller's VC. This is what makes the
// stronger-requires fixture an E_COUNTEREXAMPLE.
func TestM40CallObligationIncludesImplRequires(t *testing.T) {
	impl := `impl AcctSource for Source {
  fn fetch(n: Int) -> Int
    requires smt.ge(n, 10)
  {
    n
  }
}

`
	caller := `fn drain(src: AcctSource) -> Int {
  src.fetch(5)
}
`
	claims := m40UnionClaims(t, impl, caller)
	joined := strings.Join(claims, "\n")
	if !strings.Contains(joined, "smt.ge(5, 0)") {
		t.Errorf("missing the interface obligation smt.ge(5, 0):\n%s", joined)
	}
	if !strings.Contains(joined, "smt.ge(5, 10)") {
		t.Errorf("missing the impl obligation smt.ge(5, 10):\n%s", joined)
	}
}

// TestM40CallUnionIsImplOrderIndependent pins that the union does not depend on
// declaration order. Two impls (declared either way) contribute their
// preconditions to the same dotted call.
func TestM40CallUnionIsImplOrderIndependent(t *testing.T) {
	implA := `impl AcctSource for Source {
  fn fetch(n: Int) -> Int
    requires smt.ge(n, 10)
  {
    n
  }
}

`
	// A second implementor type is needed for the second impl. Reuse Source with
	// two methods is not allowed (duplicate impl), so this variant adds a second
	// type and keeps the same method name through the interface.
	implB := `type Source2 {
  seed: Int
}

impl AcctSource for Source2 {
  fn fetch(n: Int) -> Int
    requires smt.ge(n, 20)
  {
    n
  }
}

`
	caller := `fn drain(src: AcctSource) -> Int {
  src.fetch(5)
}
`
	for _, tc := range []struct {
		name string
		impl string
	}{
		{"A then B", implA + implB},
		{"B then A", implB + implA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := strings.Join(m40UnionClaims(t, tc.impl, caller), "\n")
			for _, want := range []string{"smt.ge(5, 0)", "smt.ge(5, 10)", "smt.ge(5, 20)"} {
				if !strings.Contains(claims, want) {
					t.Errorf("missing %s; obligations:\n%s", want, claims)
				}
			}
		})
	}
}
