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
	// The then paths return `-n`; since M26 unary negation carries the int64
	// range guard, `is_negative(n)`/`n < 0` alone does not exclude n =
	// INT64_MIN, so those two paths are honestly UNKNOWN (conditional). The
	// else paths (`n` under n >= 0) remain PROVEN by the branch assumption.
	if res.Proven != 2 || res.Violated != 0 || res.Unknown != 2 {
		t.Fatalf("counts = proven %d, violated %d, unknown %d; want 2/0/2 (then paths are conditional on the int64 negation guard)\nclaims: %#v",
			res.Proven, res.Violated, res.Unknown, res.Claims)
	}
}

// TestZ3ProvesLawLenConcat is the M12 headline: the len-concat central law is
// stated with `++` in a law term and proven under real z3, with no function
// binding. The proof is the structural rewrite (`len(a ++ b)` becomes
// `len(a) + len(b)`), so the goal is a reflexive length identity.
func TestZ3ProvesLawLenConcat(t *testing.T) {
	requireZ3(t)
	src := `law len_concat:
  for a: String
  for b: String
  len(a ++ b) == len(a) + len(b)
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	if len(res.Laws) != 1 || res.Laws[0].Vacuous {
		t.Fatalf("laws = %#v, want one non-vacuous law", res.Laws)
	}
	c := claimByText(t, res, "len_concat: len(a ++ b) == len(a) + len(b)")
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("verdict = %s (%s), want PROVEN", c.Verdict.Kind, c.Verdict.Reason)
	}
	if !strings.Contains(c.VC.Goal, "(+ (len a) (len b))") {
		t.Errorf("goal = %q, want the structural rewrite `(+ (len a) (len b))`", c.VC.Goal)
	}
	if c.VC.Opaque {
		t.Error("the length identity must be fully interpreted")
	}
}

// TestZ3NonlinearLawTermIsUnknown checks the nonlinear policy: a `var * var`
// law claim is not guessed. It is recorded as a skip and the claim is UNKNOWN
// (the bitblast-retry tier is a later knob, never the default path).
func TestZ3NonlinearLawTermIsUnknown(t *testing.T) {
	requireZ3(t)
	src := `law nonlinear:
  for a: Int
  for b: Int
  a * b == b * a

fn pair(a: Int, b: Int) -> Int
{
  a
}
`
	res := check.Prove([]byte(src), parse(t, src), z3Solver(), check.ProofOptions{})
	c := claimByText(t, res, "nonlinear: a * b == b * a")
	if c.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("verdict = %s, want UNKNOWN for nonlinear law arithmetic", c.Verdict.Kind)
	}
	if !strings.Contains(c.Verdict.Reason, "nonlinear") {
		t.Errorf("reason = %q, want a nonlinear explanation", c.Verdict.Reason)
	}
	if len(c.Skips) == 0 {
		t.Error("nonlinear law term must record a skip")
	}
}
