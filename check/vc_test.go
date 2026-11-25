package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// fakeSolver is an inert Solver for translation-only tests. It never decides a
// claim; it only lets Prove build the VCs.
type fakeSolver struct{}

func (fakeSolver) Check(vc *check.VC) (check.Verdict, *check.Counterexample) {
	return check.Verdict{Kind: check.VerdictUnknown, Reason: "fake solver"}, nil
}

func parse(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return f
}

func proveTranslations(t *testing.T, src string) *check.ProofResult {
	t.Helper()
	f := parse(t, src)
	return check.Prove([]byte(src), f, fakeSolver{}, check.ProofOptions{})
}

func claimByText(t *testing.T, res *check.ProofResult, text string) check.ClaimResult {
	t.Helper()
	for _, c := range res.Claims {
		if c.Claim == text {
			return c
		}
	}
	var seen []string
	for _, c := range res.Claims {
		seen = append(seen, c.Claim)
	}
	t.Fatalf("claim %q not found; claims: %v", text, seen)
	return check.ClaimResult{}
}

func TestSMTGoldenLaw(t *testing.T) {
	res := proveTranslations(t, `law refl:
  for n: Int
  n == n

fn identity(n: Int) -> Int
{
  n
}
`)
	c := claimByText(t, res, "refl: n == n")
	want := `(set-logic ALL)
(declare-const n Int)
(assert (not (= n n)))
(check-sat)
(get-model)
`
	if got := c.VC.SMT(); got != want {
		t.Fatalf("SMT mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	if c.VC.Opaque {
		t.Error("integer reflexivity must be fully interpreted")
	}
}

func TestSMTGoldenCallObligation(t *testing.T) {
	res := proveTranslations(t, `fn guarded(x: Int) -> Int
  requires smt.le(0, x)
{
  x
}

fn caller(n: Int) -> Int
{
  guarded(n)
}
`)
	c := claimByText(t, res, "call guarded requires smt.le(0, n)")
	want := `(set-logic ALL)
(declare-sort U 0)
(declare-const n Int)
(declare-const result U)
(assert (not (<= 0 n)))
(check-sat)
(get-model)
`
	if got := c.VC.SMT(); got != want {
		t.Fatalf("SMT mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	// The caller's opaque return value is irrelevant to the obligation, so
	// opacity must be use-sensitive and not taint the call VC.
	if c.VC.Opaque {
		t.Error("opaque but unused result must not make the call obligation opaque")
	}
}

func TestSMTTranslatesAndOrImplies(t *testing.T) {
	res := proveTranslations(t, `law logic:
  for n: Int
  0 <= n and n < 10 implies n < 10

fn f(n: Int) -> Int
{
  n
}
`)
	c := claimByText(t, res, "logic: 0 <= n and n < 10 implies n < 10")
	got := c.VC.Goal
	want := "(=> (and (<= 0 n) (< n 10)) (< n 10))"
	if got != want {
		t.Fatalf("goal = %q, want %q", got, want)
	}
}

func TestSMTInIsUnknownNotEmpty(t *testing.T) {
	res := proveTranslations(t, `law membership:
  for n: Int
  n in audit_log

fn f(n: Int) -> Int
{
  n
}
`)
	c := claimByText(t, res, "membership: n in audit_log")
	if c.VC.Unencodable == "" {
		t.Fatal("`in` must be recorded as unencodable, not translated")
	}
	if !strings.Contains(c.VC.Unencodable, "`in`") {
		t.Errorf("unencodable reason = %q, want mention of `in`", c.VC.Unencodable)
	}
	if c.VC.Goal != "" {
		t.Errorf("unencodable claim emitted a goal: %q", c.VC.Goal)
	}
	if len(c.VC.Skips) == 0 {
		t.Error("unencodable claim must record a skip and reason")
	}
}

func TestSMTStringComparisonIsUnknown(t *testing.T) {
	res := proveTranslations(t, `law name_match:
  for s: String
  s == "apsis"

fn f(s: String) -> Int
{
  0
}
`)
	c := claimByText(t, res, `name_match: s == "apsis"`)
	if c.VC.Unencodable == "" {
		t.Fatal("string comparison must be outside the M3 fragment")
	}
	if !strings.Contains(c.VC.Unencodable, "non-integer") {
		t.Errorf("reason = %q, want non-integer explanation", c.VC.Unencodable)
	}
}

func TestSMTRequiresAreAssumptions(t *testing.T) {
	res := proveTranslations(t, `fn guarded(x: Int) -> Int
  requires smt.le(0, x)
  ensures smt.le(0, x)
{
  x
}
`)
	c := claimByText(t, res, "ensures smt.le(0, x)")
	if len(c.VC.Assumptions) == 0 {
		t.Fatal("requires must become assumptions")
	}
	if c.VC.Goal != "(<= 0 x)" {
		t.Fatalf("goal = %q, want (<= 0 x)", c.VC.Goal)
	}
}
