package check_test

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
)

// requireZ3 skips a test when the z3 CLI is not on PATH. The proof gate is a
// subprocess kernel, so its integration tests are meaningful only with the
// binary present.
func requireZ3(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("z3 not found on PATH; skipping proof-gate integration test")
	}
}

func z3Solver() *check.Z3 { return check.NewZ3(5 * time.Second) }

func TestZ3ProvesIntegerReflexivity(t *testing.T) {
	requireZ3(t)
	src := `law refl:
  for n: Int
  n == n

fn identity(n: Int) -> Int
{
  n
}
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	c := claimByText(t, res, "refl: n == n")
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("verdict = %s (%s), want PROVEN", c.Verdict.Kind, c.Verdict.Reason)
	}
}

func TestZ3EmitsCounterexample(t *testing.T) {
	requireZ3(t)
	src := `law nonnegative:
  for n: Int
  0 <= n

fn identity(n: Int) -> Int
{
  n
}
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	c := claimByText(t, res, "nonnegative: 0 <= n")
	if c.Verdict.Kind != check.VerdictViolated {
		t.Fatalf("verdict = %s (%s), want VIOLATED", c.Verdict.Kind, c.Verdict.Reason)
	}
	if c.Counterexample == nil {
		t.Fatal("violation must carry a counterexample")
	}
	var found bool
	for _, v := range c.Counterexample.Values {
		if v.Name == "n" && v.Value == "-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("counterexample = %v, want n = -1", c.Counterexample.Values)
	}
	if err := c.Err(); err == nil || err.Code != "E_COUNTEREXAMPLE" {
		t.Fatalf("Err() = %v, want E_COUNTEREXAMPLE", err)
	}
}

func TestZ3UnknownForOpaqueClaim(t *testing.T) {
	requireZ3(t)
	src := `law opaque_claim:
  for p: Principal<Student>
  live(p)

fn fetch(p: Principal<Student>) -> Int
{
  0
}
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	c := claimByText(t, res, "opaque_claim: live(p)")
	if c.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("verdict = %s, want UNKNOWN", c.Verdict.Kind)
	}
	if c.Counterexample != nil {
		t.Fatal("an opaque satisfiable model must not become a counterexample")
	}
	if !strings.Contains(c.Verdict.Reason, "opaque") {
		t.Errorf("reason = %q, want an opacity explanation", c.Verdict.Reason)
	}
}

func TestZ3DischargesCallObligation(t *testing.T) {
	requireZ3(t)
	src := `fn guarded(x: Int) -> Int
  requires smt.le(0, x)
{
  x
}

fn caller(n: Int) -> Int
  requires smt.le(0, n)
{
  guarded(n)
}
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	c := claimByText(t, res, "call guarded requires smt.le(0, n)")
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("verdict = %s (%s), want PROVEN", c.Verdict.Kind, c.Verdict.Reason)
	}
}

func TestZ3MissingBinaryIsUnknown(t *testing.T) {
	// Do not require z3 here: a solver with no path must degrade to UNKNOWN
	// rather than error or silently prove.
	z := &check.Z3{}
	src := `law refl:
  for n: Int
  n == n

fn identity(n: Int) -> Int
{
  n
}
`
	res := check.Prove([]byte(src), parse(t, src), z, check.ProofOptions{})
	c := claimByText(t, res, "refl: n == n")
	if c.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("verdict = %s, want UNKNOWN when z3 is absent", c.Verdict.Kind)
	}
	if !strings.Contains(c.Verdict.Reason, "z3 not found") {
		t.Errorf("reason = %q, want a missing-z3 explanation", c.Verdict.Reason)
	}
}

// TestWhenBranchAssumptionProves is the M9a headline: a contract on a function
// whose value comes from a when is proven using the branch condition, without
// restating it. Each path is a separate VC; the then path assumes the citation
// and the else path assumes its negation.
func TestWhenBranchAssumptionProves(t *testing.T) {
	requireZ3(t)
	src := `fn abs(n: Int) -> Int
  ensures smt.le(0, result)
{
  when is_negative(n) { -n } else { n }
}

fn abs_symbol(n: Int) -> Int
  ensures smt.le(0, result)
{
  let negative = n < 0
  when negative { -n } else { n }
}
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	if res.Proven != 4 || res.Violated != 0 || res.Unknown != 0 {
		t.Fatalf("counts = proven %d, violated %d, unknown %d; want 4/0/0\nclaims: %#v",
			res.Proven, res.Violated, res.Unknown, res.Claims)
	}
}
