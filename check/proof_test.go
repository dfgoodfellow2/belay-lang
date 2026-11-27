package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// TestUnaryNegOverflowConditional pins Kimi #1 (M26): unary negation joins the
// Int overflow-guard set, so `requires n < 0; ensures -n > 0` is UNKNOWN
// (conditional on the range guard) rather than falsely PROVEN at INT64_MIN.
func TestUnaryNegOverflowConditional(t *testing.T) {
	requireZ3(t)
	res := checkProjectFixture(t, "redteam/w2_kimi_unary_neg.belay").Prove(z3Solver(), check.ProofOptions{})
	var ensures *check.ClaimResult
	for i := range res.Claims {
		if strings.Contains(res.Claims[i].Claim, "smt.gt(result, 0)") {
			ensures = &res.Claims[i]
		}
	}
	if ensures == nil {
		t.Fatalf("no ensures claim for `negate`: %v", res.Claims)
	}
	if ensures.Verdict.Kind == check.VerdictProven {
		t.Fatalf("unary negation overflow must not be PROVEN: %#v", *ensures)
	}
	if ensures.Verdict.Kind != check.VerdictUnknown {
		t.Errorf("verdict = %v, want UNKNOWN (conditional on the int64 guard)", ensures.Verdict.Kind)
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return src
}

func proveFixture(t *testing.T, name string, solver check.Solver) *check.ProofResult {
	t.Helper()
	src := readFixture(t, name)
	f, err := syntax.Parse(name, src)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return check.Prove(src, f, solver, check.ProofOptions{})
}

func TestProveLawBindingAndVacuous(t *testing.T) {
	src := `law int_refl:
  for n: Int
  n == n

law principal_live:
  for p: Principal
  live(p)

law vacuous_route:
  for r: Route<StudentData>
  live(r)

fn one(n: Int) -> Int
{
  n
}

fn two(p: Principal<Student>) -> Int
{
  0
}
`
	res := proveTranslations(t, src)
	if len(res.Laws) != 3 {
		t.Fatalf("laws = %d, want 3", len(res.Laws))
	}
	if got := res.Laws[0].Targets; len(got) != 1 || got[0] != "one" {
		t.Errorf("int_refl targets = %v, want [one]", got)
	}
	if res.Laws[0].Vacuous {
		t.Error("int_refl must not be vacuous")
	}
	if got := res.Laws[1].Targets; len(got) != 1 || got[0] != "two" {
		t.Errorf("principal_live targets = %v, want [two] (head match)", got)
	}
	if !res.Laws[2].Vacuous {
		t.Error("vacuous_route must be reported vacuous")
	}
	if res.Laws[2].Reason == "" {
		t.Error("vacuous law must explain why it has no subjects")
	}
	if res.Vacuous != 1 {
		t.Errorf("Vacuous = %d, want 1", res.Vacuous)
	}
}

func TestProveFixtures(t *testing.T) {
	requireZ3(t)
	tests := []struct {
		fixture  string
		proven   int
		violated int
		unknown  int
		vacuous  int
	}{
		{"proof_ok.belay", 1, 0, 0, 1},
		{"proof_violation.belay", 0, 1, 0, 0},
		{"proof_unknown.belay", 0, 0, 1, 0},
		{"proof_calls.belay", 0, 1, 0, 0},
		{"proof_calls_ok.belay", 1, 0, 0, 0},
		{"proof_law_len_concat.belay", 1, 0, 0, 0},
		{"proof_len_append.belay", 1, 0, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			res := proveFixture(t, tt.fixture, check.NewZ3(5*time.Second))
			if res.Proven != tt.proven || res.Violated != tt.violated || res.Unknown != tt.unknown || res.Vacuous != tt.vacuous {
				t.Fatalf("counts = proven %d, violated %d, unknown %d, vacuous %d; want %d/%d/%d/%d",
					res.Proven, res.Violated, res.Unknown, res.Vacuous,
					tt.proven, tt.violated, tt.unknown, tt.vacuous)
			}
		})
	}
}

func TestProveViolationCarriesCounterexample(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_violation.belay", check.NewZ3(5*time.Second))
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1", len(res.Claims))
	}
	c := res.Claims[0]
	if c.Verdict.Kind != check.VerdictViolated {
		t.Fatalf("verdict = %s, want VIOLATED", c.Verdict.Kind)
	}
	if c.Counterexample == nil || len(c.Counterexample.Values) == 0 {
		t.Fatal("violation must carry a counterexample")
	}
	if c.Counterexample.Values[0].Name != "n" || c.Counterexample.Values[0].Value != "-1" {
		t.Errorf("counterexample = %v, want n = -1", c.Counterexample.Values)
	}
	e := c.Err()
	if e == nil || e.Code != "E_COUNTEREXAMPLE" {
		t.Fatalf("Err() = %v, want E_COUNTEREXAMPLE", e)
	}
	if e.Line != 5 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 5:1", e.Line, e.Col)
	}
}

func TestProveCallsConsumesSummary(t *testing.T) {
	src := readFixture(t, "proof_calls.belay")
	f, err := syntax.Parse("proof_calls.belay", src)
	if err != nil {
		t.Fatal(err)
	}
	summary := check.Check(src, f).Summary
	calls := check.ProveCalls(src, f, summary, fakeSolver{})
	if len(calls) != 1 {
		t.Fatalf("call obligations = %d, want 1 (the Summary seam must expose one call)", len(calls))
	}
	if calls[0].Kind != "call" || calls[0].Function != "caller" {
		t.Errorf("obligation = %+v, want caller/call", calls[0])
	}
	if calls[0].Line != 14 || calls[0].Col != 3 {
		t.Errorf("position = %d:%d, want 14:3", calls[0].Line, calls[0].Col)
	}
}

func TestProveVerdictPlumbing(t *testing.T) {
	src := `fn f(n: Int) -> Int { n }
`
	f := parse(t, src)
	res := check.Prove([]byte(src), f, fakeSolver{}, check.ProofOptions{Verdict: "/tmp/kernel.lean"})
	if res.KernelSpec != "/tmp/kernel.lean" {
		t.Fatalf("KernelSpec = %q, want the recorded path", res.KernelSpec)
	}
}

// TestProveMonotoneProvability is spec rule 8 made executable: extending the
// body grammar with operators can only ADD honest per-claim UNKNOWNs, never
// take a provable claim away. One function carries an M2-era claim (provable
// from its requires) and a claim over a nonlinear `a * b` term (outside the
// fragment). In a single proof run the first must be PROVEN and the second
// UNKNOWN.
func TestProveMonotoneProvability(t *testing.T) {
	requireZ3(t)
	src := `fn mix(a: Int, b: Int) -> Int
  requires smt.le(0, a)
  ensures smt.le(0, a)
  ensures smt.le(prod, 100)
{
  let prod = a * b
  a
}
`
	f, err := syntax.Parse("monotone.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove([]byte(src), f, z3Solver(), check.ProofOptions{})
	if len(res.Claims) != 2 {
		t.Fatalf("claims = %d, want 2", len(res.Claims))
	}
	if res.Proven != 1 || res.Unknown != 1 || res.Violated != 0 {
		t.Fatalf("counts = proven %d, unknown %d, violated %d; want 1/1/0",
			res.Proven, res.Unknown, res.Violated)
	}

	var linear, nonlinear check.ClaimResult
	for _, c := range res.Claims {
		switch c.Claim {
		case "ensures smt.le(0, a)":
			linear = c
		case "ensures smt.le(prod, 100)":
			nonlinear = c
		}
	}
	if linear.Verdict.Kind != check.VerdictProven {
		t.Errorf("the requires-backed claim = %s, want PROVEN (monotonicity forbids losing it)\nreason: %s",
			linear.Verdict.Kind, linear.Verdict.Reason)
	}
	if nonlinear.Verdict.Kind != check.VerdictUnknown {
		t.Errorf("the nonlinear claim = %s, want UNKNOWN", nonlinear.Verdict.Kind)
	}
	if !strings.Contains(nonlinear.Verdict.Reason, "opaque terms") {
		t.Errorf("nonlinear unknown reason = %q, want the opaque-terms honesty reason",
			nonlinear.Verdict.Reason)
	}
}

// TestProveLenAppendLanding pins the len-append rewrite: `xs.push(x)` carries
// `len(xs) + 1` by construction, so a claim comparing the pushed list's length
// with the same sum is PROVEN. This is the list mirror of len-concat, and the
// goal assertion catches a silent regression to UNKNOWN.
func TestProveLenAppendLanding(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_len_append.belay", z3Solver())
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1", len(res.Claims))
	}
	if res.Proven != 1 || res.Violated != 0 || res.Unknown != 0 {
		t.Fatalf("counts = proven %d, violated %d, unknown %d; want 1/0/0 (reason: %s)",
			res.Proven, res.Violated, res.Unknown, res.Claims[0].Verdict.Reason)
	}
	goal := res.Claims[0].VC.Goal
	if !strings.Contains(goal, "(+ (len xs) 1)") {
		t.Errorf("goal = %q, want the len-append sum `(+ (len xs) 1)`", goal)
	}
}

// TestProveLenConcatLiteralLanding pins the len-concat rewrite on literals: a
// concatenation of string literals has an exact byte length, so the claim is
// pure linear arithmetic after inlining and comes back PROVEN. The goal text
// is asserted too, so a regression that stops rewriting (and would silently
// degrade the claim to UNKNOWN) fails here rather than passing by accident.
func TestProveLenConcatLiteralLanding(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_len_concat.belay", z3Solver())
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1", len(res.Claims))
	}
	if res.Proven != 1 || res.Violated != 0 || res.Unknown != 0 {
		t.Fatalf("counts = proven %d, violated %d, unknown %d; want 1/0/0 (reason: %s)",
			res.Proven, res.Violated, res.Unknown, res.Claims[0].Verdict.Reason)
	}
	goal := res.Claims[0].VC.Goal
	if !strings.Contains(goal, "(+ (+ 2 2) 2)") {
		t.Errorf("goal = %q, want the len-concat sum `(+ (+ 2 2) 2)`", goal)
	}
}

// TestProveLenConcatParamsLanding pins the len-concat lemma over parameters:
// `out.len()` on `a ++ b` becomes `len(a) + len(b)`, so the claim comparing it
// with the same sum computed from the parts is PROVEN by linear arithmetic.
func TestProveLenConcatParamsLanding(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_len_concat_params.belay", z3Solver())
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1", len(res.Claims))
	}
	if res.Proven != 1 || res.Violated != 0 || res.Unknown != 0 {
		t.Fatalf("counts = proven %d, violated %d, unknown %d; want 1/0/0 (reason: %s)",
			res.Proven, res.Violated, res.Unknown, res.Claims[0].Verdict.Reason)
	}
	goal := res.Claims[0].VC.Goal
	if !strings.Contains(goal, "(+ (len a) (len b))") {
		t.Errorf("goal = %q, want the rewritten `(+ (len a) (len b))`", goal)
	}
}

// TestProveInterpLen is the M17b headline: interpolation is the `++` chain it
// denotes, so a length claim over `"$a$b"` is PROVEN by the len-concat lemma
// carried by construction — the same structural rewrite `++` uses, with no SMT
// string theory and no quantified axiom.
func TestProveInterpLen(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_interp_len.belay", z3Solver())
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1", len(res.Claims))
	}
	if res.Proven != 1 || res.Violated != 0 || res.Unknown != 0 {
		t.Fatalf("counts = proven %d, violated %d, unknown %d; want 1/0/0 (reason: %s)",
			res.Proven, res.Violated, res.Unknown, res.Claims[0].Verdict.Reason)
	}
	goal := res.Claims[0].VC.Goal
	if !strings.Contains(goal, "(+ (len a) (len b))") {
		t.Errorf("goal = %q, want the interpolation len-concat sum `(+ (len a) (len b))`", goal)
	}
}

// TestProveInterpLenLiteral pins the literal-around-hole case: `"Hi $a!"`
// carries `3 + len(a) + 1`, so a claim of `len(a) + 4` is PROVEN.
func TestProveInterpLenLiteral(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_interp_len_literal.belay", z3Solver())
	if res.Proven != 1 || res.Unknown != 0 || res.Violated != 0 {
		t.Fatalf("counts = proven %d, unknown %d, violated %d; want 1/0/0 (reason: %s)",
			res.Proven, res.Unknown, res.Violated, res.Claims[0].Verdict.Reason)
	}
}

// TestProveInterpNonStringPartIsOpaque pins the sort-confusion guard: a
// non-String part renders at run time, so its length is NOT the value's, and
// the claim stays honestly UNKNOWN with a skip naming the reason. A false
// proof here would be a soundness hole, so the test asserts UNKNOWN, not just
// `not violated`.
func TestProveInterpNonStringPartIsOpaque(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_interp_len_opaque.belay", z3Solver())
	if res.Unknown != 1 || res.Proven != 0 {
		t.Fatalf("counts = proven %d, unknown %d; want 0/1 (a non-String part's length is not provable)",
			res.Proven, res.Unknown)
	}
	joined := ""
	for _, s := range res.Claims[0].VC.Skips {
		joined += s.Reason + "\n"
	}
	if !strings.Contains(joined, "rendered at run time") {
		t.Errorf("skips missing the non-String-part reason:\n%s", joined)
	}
}

// TestOpaqueCitationWording pins the session-74 wording fix: an intentionally
// opaque verb citation is E_UNKNOWN whose hint says the claim is opaque by
// design, and never suggests rewriting the claim (opacity is the design).
func TestOpaqueCitationWording(t *testing.T) {
	src := `fn sanitize(x: Int) -> Int
  ensures redacts(result)
{
  x
}
`
	res := proveTranslations(t, src)
	c := claimByText(t, res, "ensures redacts(result)")
	if !c.VC.OpaqueCitation {
		t.Fatal("VC.OpaqueCitation = false, want true for a cited opaque verb")
	}
	e := c.Err()
	if e == nil || e.Code != "E_UNKNOWN" {
		t.Fatalf("Err() = %v, want E_UNKNOWN", e)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{
		"opaque by design",
		"`belay proof` will not decide it",
		"modelling seam",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("hint missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "reduce the claim") {
		t.Errorf("opaque wording must not suggest a rewrite:\n%s", joined)
	}
}
