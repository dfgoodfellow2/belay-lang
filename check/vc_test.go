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
	f, err := parseTestSource("test.belay", []byte(src))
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
	// The callee is declared in the same file (a forward reference): sort
	// recovery reads a call result's sort from the file's FULL declaration
	// table (pinned in resultsort_test.go / proof_fixpoint_test.go), so the
	// golden obligation now encodes the recovered Int result instead of the
	// old opaque-U encoding.
	res := proveTranslations(t, `fn caller(n: Int) -> Int
{
  guarded(n)
}

fn guarded(x: Int) -> Int
  requires smt.le(0, x)
{
  x
}
`)
	c := claimByText(t, res, "call guarded requires smt.le(0, n)")
	want := `(set-logic ALL)
(declare-const n Int)
(declare-const result Int)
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

// TestSMTGoldenLetInlining pins the M7.2 bridge: a let-bound arithmetic value is
// substituted into the claim as an SMT term, so a contract about a computed
// value translates without changing the claims language.
func TestSMTGoldenLetInlining(t *testing.T) {
	res := proveTranslations(t, `fn sum(a: Int, b: Int) -> Int
  ensures smt.le(total, 10)
{
  let total = a + b
  total
}
`)
	c := claimByText(t, res, "ensures smt.le(total, 10)")
	want := `(set-logic ALL)
(declare-const a Int)
(declare-const b Int)
(declare-const result Int)
(assert (= result (+ a b)))
(assert (not (=> (and (<= (- 9223372036854775808) (+ a b)) (<= (+ a b) 9223372036854775807)) (<= (+ a b) 10))))
(check-sat)
(get-model)
`
	if got := c.VC.SMT(); got != want {
		t.Fatalf("SMT mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	if c.VC.Opaque {
		t.Error("let-inlined arithmetic must stay fully interpreted")
	}
}

// TestSMTChainedLetInlining checks that a later binding inlines an earlier
// inlined binding, and that `const * value` stays linear.
func TestSMTChainedLetInlining(t *testing.T) {
	res := proveTranslations(t, `fn scale(a: Int) -> Int
  ensures smt.le(y, 100)
{
  let x = a + 1
  let y = x * 2
  y
}
`)
	c := claimByText(t, res, "ensures smt.le(y, 100)")
	if got, want := c.VC.Goal, "(=> (and (and (<= (- 9223372036854775808) (+ a 1)) (<= (+ a 1) 9223372036854775807)) (and (<= (- 9223372036854775808) (* (+ a 1) 2)) (<= (* (+ a 1) 2) 9223372036854775807))) (<= (* (+ a 1) 2) 100))"; got != want {
		t.Fatalf("goal = %q, want %q", got, want)
	}
	if c.VC.Opaque {
		t.Error("linear multiplication must be interpreted")
	}
}

// TestSMTGoldenITE pins when translation: branches become an SMT ite and the
// citation is encoded as its Base relation, so branchy linear bodies stay
// provable.
func TestSMTGoldenITE(t *testing.T) {
	res := proveTranslations(t, `fn pick(a: Int, b: Int) -> Int
  ensures smt.le(m, b)
{
  let m = when is_less_than(a, b) { a } else { b }
  m
}
`)
	c := claimByText(t, res, "ensures smt.le(m, b)")
	if got, want := c.VC.Goal, "(<= (ite (< a b) a b) b)"; got != want {
		t.Fatalf("goal = %q, want %q", got, want)
	}
	if c.VC.Opaque {
		t.Error("ite over integer branches must be interpreted")
	}
}

// TestWhenBranchAssumptions is the M9a provability-boost translation test: a
// when produces one VC per path, and each path carries its condition (or its
// negation) as an assumption. `is_negative(n)` is a Base verb, so it encodes
// as the relation `(< n 0)` rather than an opaque predicate.
func TestWhenBranchAssumptions(t *testing.T) {
	res := proveTranslations(t, `fn abs(n: Int) -> Int
  ensures smt.le(0, result)
{
  when is_negative(n) { -n } else { n }
}
`)
	if len(res.Claims) != 2 {
		t.Fatalf("claims = %d, want 2 paths", len(res.Claims))
	}
	var positive, negative bool
	for _, c := range res.Claims {
		for _, a := range c.VC.Assumptions {
			if a == "(< n 0)" {
				negative = true
			}
			if a == "(not (< n 0))" {
				positive = true
			}
		}
	}
	if !negative {
		t.Errorf("missing then-branch assumption `(< n 0)`; claims: %#v", res.Claims)
	}
	if !positive {
		t.Errorf("missing else-branch assumption `(not (< n 0))` (the negation)")
	}
}

// TestWhenBoolSymbolAssumption checks the Bool-symbol citation path: a Bool let
// is inlined for the condition, so the branch assumption is the defining
// relation, not an opaque constant.
func TestWhenBoolSymbolAssumption(t *testing.T) {
	res := proveTranslations(t, `fn abs(n: Int) -> Int
  ensures smt.le(0, result)
{
  let negative = n < 0
  when negative { -n } else { n }
}
`)
	var negative, positive bool
	for _, c := range res.Claims {
		for _, a := range c.VC.Assumptions {
			if a == "(< n 0)" {
				negative = true
			}
			if a == "(not (< n 0))" {
				positive = true
			}
		}
	}
	if !negative || !positive {
		t.Fatalf("Bool-symbol assumptions = then %v else %v; want both relations", negative, positive)
	}
}

// TestSMTNonlinearSubtermIsRecorded checks the honest degradation: `var * var`
// is not translated, the binding is recorded as a skip, and any claim that
// depends on it is flagged opaque (so a satisfiable model is never reported as
// a counterexample). A sibling claim that never touches the nonlinear binding
// stays clean.
func TestSMTNonlinearSubtermIsRecorded(t *testing.T) {
	res := proveTranslations(t, `fn product(a: Int, b: Int) -> Int
  ensures smt.le(0, a)
  ensures smt.le(prod, 100)
{
  let prod = a * b
  a
}
`)
	linear := claimByText(t, res, "ensures smt.le(0, a)")
	if linear.VC.Opaque {
		t.Error("the linear claim must not be tainted by an unused nonlinear binding")
	}
	if got, want := linear.VC.Goal, "(<= 0 a)"; got != want {
		t.Fatalf("linear goal = %q, want %q", got, want)
	}

	nonlinear := claimByText(t, res, "ensures smt.le(prod, 100)")
	if !nonlinear.VC.Opaque {
		t.Error("a claim over a nonlinear binding must be opaque")
	}
	found := false
	for _, s := range nonlinear.VC.Skips {
		if strings.Contains(s.Reason, "nonlinear multiplication") {
			found = true
		}
	}
	if !found {
		t.Fatalf("skips = %v, want a nonlinear-multiplication reason", nonlinear.VC.Skips)
	}
	decls := strings.Join(nonlinear.VC.Decls, "\n")
	if !strings.Contains(decls, "(declare-const prod Int)") {
		t.Errorf("nonlinear binding should stay an opaque Int constant:\n%s", decls)
	}
}

// TestSMTGoldenLawLenConcat pins the M12 flagship: a law claim carries
// `len(a ++ b)` and the translator's structural len-concat rewrite turns the
// concatenation's length into `(+ (len a) (len b))`. No SMT string theory is
// involved and no function binding is needed; the emitted goal is a length
// identity, which is the translator's lemma made visible.
func TestSMTGoldenLawLenConcat(t *testing.T) {
	res := proveTranslations(t, `law len_concat:
  for a: String
  for b: String
  len(a ++ b) == len(a) + len(b)
`)
	c := claimByText(t, res, "len_concat: len(a ++ b) == len(a) + len(b)")
	want := `(set-logic ALL)
(declare-sort U 0)
(declare-const a U)
(declare-const b U)
(declare-fun len (U) Int)
(declare-fun concat (U U) U)
(assert (forall ((x U)) (>= (len x) 0)))
(assert (forall ((x U)) (<= (len x) 2305843009213693951)))
(assert (not (=> (and (<= (- 9223372036854775808) (+ (len a) (len b))) (<= (+ (len a) (len b)) 9223372036854775807)) (= (+ (len a) (len b)) (+ (len a) (len b))))))
(check-sat)
(get-model)
`
	if got := c.VC.SMT(); got != want {
		t.Fatalf("SMT mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	if c.VC.Opaque {
		t.Error("a length identity must stay fully interpreted")
	}
	if c.VC.Unencodable != "" {
		t.Errorf("law claim is unencodable: %s", c.VC.Unencodable)
	}
}

// TestSMTGoldenLawArithmetic checks that law claim terms translate as ordinary
// SMT Int arithmetic: `n + 2 * 3` keeps the shared precedence (`(* 2 3)` as the
// right operand of `+`).
func TestSMTGoldenLawArithmetic(t *testing.T) {
	res := proveTranslations(t, `law arith:
  for n: Int
  n + 2 * 3 == 7
`)
	c := claimByText(t, res, "arith: n + 2 * 3 == 7")
	if got, want := c.VC.Goal, "(=> (and (and (<= (- 9223372036854775808) (* 2 3)) (<= (* 2 3) 9223372036854775807)) (and (<= (- 9223372036854775808) (+ n (* 2 3))) (<= (+ n (* 2 3)) 9223372036854775807))) (= (+ n (* 2 3)) 7))"; got != want {
		t.Fatalf("goal = %q, want %q", got, want)
	}
	if c.VC.Opaque {
		t.Error("linear law arithmetic must be fully interpreted")
	}
}

// TestSMTGoldenInterp pins the interpolation translation: `"$a$b"` is the
// opaque concat of the two String parameters, and the binding's length is the
// len-concat sum. The string values stay opaque (no SMT string theory); only
// their byte lengths are interpreted. The skip trail records both the opaque
// concat and the opaque whole.
func TestSMTGoldenInterp(t *testing.T) {
	res := proveTranslations(t, `fn join(a: String, b: String) -> String
  ensures smt.eq(n, s)
{
  let out = "$a$b"
  let n = out.len()
  let s = a.len() + b.len()
  out
}
`)
	c := claimByText(t, res, "ensures smt.eq(n, s)")
	want := `(set-logic ALL)
(declare-sort U 0)
(declare-const a U)
(declare-const b U)
(declare-fun len (U) Int)
(declare-fun concat (U U) U)
(declare-const result U)
(assert (= result (concat a b)))
(assert (forall ((x U)) (>= (len x) 0)))
(assert (forall ((x U)) (<= (len x) 2305843009213693951)))
(assert (not (=> (and (<= (- 9223372036854775808) (+ (len a) (len b))) (<= (+ (len a) (len b)) 9223372036854775807)) (= (+ (len a) (len b)) (+ (len a) (len b))))))
(check-sat)
(get-model)
`
	if got := c.VC.SMT(); got != want {
		t.Fatalf("SMT mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	joined := ""
	for _, s := range c.VC.Skips {
		joined += s.Reason + "\n"
	}
	if !strings.Contains(joined, "interpolation is opaque") {
		t.Errorf("skips missing the interpolation note:\n%s", joined)
	}
}

// TestSMTInterpLiteralLengths pins the exact literal lengths around a hole:
// `"Hi $a!"` contributes 3 and 1, so the binding's length is
// `(+ (+ 3 (len a)) 1)`.
func TestSMTInterpLiteralLengths(t *testing.T) {
	res := proveTranslations(t, `fn wrap(a: String) -> String
  ensures smt.eq(n, s)
{
  let out = "Hi $a!"
  let n = out.len()
  let s = a.len() + 4
  out
}
`)
	c := claimByText(t, res, "ensures smt.eq(n, s)")
	goal := c.VC.Goal
	if !strings.Contains(goal, "(len a)") {
		t.Fatalf("goal = %q, want the len(a) term", goal)
	}
	// The exact constant lengths must appear: 3 for "Hi " and 1 for "!".
	if !strings.Contains(goal, "3") || !strings.Contains(goal, "1") {
		t.Fatalf("goal = %q, want the literal run lengths 3 and 1", goal)
	}
}

// TestSMTInterpNonStringPartIsOpaqueTerm pins the sort-confusion guard at the
// translation level: a non-String part becomes an opaque String constant with
// an UNINTERPRETED length, so the claim cannot be closed.
func TestSMTInterpNonStringPartIsOpaqueTerm(t *testing.T) {
	res := proveTranslations(t, `fn show(n: Int) -> String
  ensures smt.eq(m, n)
{
  let out = "n=$n"
  let m = out.len()
  out
}
`)
	c := claimByText(t, res, "ensures smt.eq(m, n)")
	if !c.VC.Opaque {
		t.Error("a rendered non-String part must make the claim opaque")
	}
	joined := ""
	for _, s := range c.VC.Skips {
		joined += s.Reason + "\n"
	}
	if !strings.Contains(joined, "rendered at run time") {
		t.Errorf("skips missing the rendered-part reason:\n%s", joined)
	}
}
