package check_test

import (
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
)

// kata4Source is the kata4 shape: a central law whose quantifiers bind a
// same-shape function by parameter types, and that function carries `ensures`
// lines. It is the fixture for both halves of the law-conformance arc:
// L1 pins that law claims never name the bound function as a subject, and the
// with-ensures half is the negative control for the L2 binding advisory.
const kata4Source = `law comparison_total:
  for a: Int
  for b: Int
  smt.le(a, b) or smt.le(b, a)

fn bigger(a: Int, b: Int) -> Int
  ensures smt.ge(result, a)
  ensures smt.ge(result, b)
{
  when is_greater_than(a, b) {
    b
  } else {
    b
  }
}

fn main() -> Int
{
  bigger(8, -17)
}
`

// kata4StrippedSource is kata4Source with the bound function's `ensures`
// lines removed: the law still binds `bigger` by parameter types, but the
// binding now carries no conformance vocabulary at all. This is the L2
// advisory's trigger case.
const kata4StrippedSource = `law comparison_total:
  for a: Int
  for b: Int
  smt.le(a, b) or smt.le(b, a)

fn bigger(a: Int, b: Int) -> Int
{
  when is_greater_than(a, b) {
    b
  } else {
    b
  }
}

fn main() -> Int
{
  bigger(8, -17)
}
`

// kata4AdvisoryClaim is the ratified L2 wording, exactly as the checker
// renders it for a single bound function.
const kata4AdvisoryClaim = "law comparison_total binds 1 functions; vocabulary-only — no conformance obligation"

// TestLawClaimSubjectIsTheLaw pins the L1 honesty rule at the proof door: a
// law claim's subject is the LAW, never the function `lawTargets` guessed a
// binding for. The heuristic matches by parameter types and `lawVC` never
// reads the bound function's body, so a row naming `bigger` claimed a
// conformance no prover ran. The bound function stays named only where it is
// data (LawReport.Targets), and its OWN ensures claims keep its name.
//
// The row checks are kind-aware (narrowed at L3 stage B): L1's rule was never
// "no row may name the function" — it was "no row is verified WITHOUT a
// conformance check behind it". Stage B adds the conformance checks, so a
// conformance row's subject IS the function it checked, and the law rows
// still never name it.
func TestLawClaimSubjectIsTheLaw(t *testing.T) {
	res := proveTranslations(t, kata4Source)
	lawClaims := 0
	conformance := 0
	for _, c := range res.Claims {
		switch c.Kind {
		case "law":
			lawClaims++
			if c.Function != "law comparison_total" {
				t.Errorf("law claim subject = %q, want \"law comparison_total\"", c.Function)
			}
		case "ensures":
			if c.Function != "bigger" {
				t.Errorf("ensures claim subject = %q, want \"bigger\" (the fn's own claims keep its name)", c.Function)
			}
		case "conformance":
			conformance++
			if c.Function != "bigger" {
				t.Errorf("conformance claim subject = %q, want \"bigger\" (a conformance row's subject is the fn it checked)", c.Function)
			}
		}
	}
	if lawClaims == 0 {
		t.Fatalf("no law claim rows in %#v", res.Claims)
	}
	if conformance == 0 {
		t.Fatalf("no conformance rows in %#v", res.Claims)
	}
}

// TestLawClaimSubjectProvenUnderZ3 pins the end-to-end shape a reader sees at
// `belay proof`: the law row is PROVEN under the law's name, and no row names
// the bound function. The binding guess must not leak into a verdict line.
func TestLawClaimSubjectProvenUnderZ3(t *testing.T) {
	requireZ3(t)
	f, err := parseTestSource("kata4.belay", []byte(kata4StrippedSource))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove([]byte(kata4StrippedSource), f, check.NewZ3(5*time.Second), check.ProofOptions{})
	law := claimByText(t, res, "comparison_total: smt.le(a, b) or smt.le(b, a)")
	if law.Function != "law comparison_total" {
		t.Errorf("law claim subject = %q, want \"law comparison_total\"", law.Function)
	}
	if law.Verdict.Kind != check.VerdictProven {
		t.Errorf("law verdict = %s, want proven (reason: %s)", law.Verdict.Kind, law.Verdict.Reason)
	}
	// Kind-aware narrowing (L3 stage B): L1's rule was never "no row may name
	// the function" — it was "no row is verified WITHOUT a conformance check
	// behind it", and stage B adds the checks. So a LAW row never names the
	// fn, while a CONFORMANCE row always does. This fixture uses
	// kata4StrippedSource — no ensures, conformance suppressed — so its
	// blanket check would still pass; it is narrowed explicitly anyway.
	for _, c := range res.Claims {
		switch c.Kind {
		case "law":
			if strings.Contains(c.Function, "bigger") {
				t.Errorf("law claim row %#v names the bound function; the binding guess must stay out of proof subjects", c)
			}
		case "conformance":
			if c.Function != "bigger" {
				t.Errorf("conformance claim subject = %q, want \"bigger\" (a conformance row's subject is the fn it checked)", c.Function)
			}
		}
	}
}

// TestLawBindingAdvisoryFiresWithoutEnsures pins the L2 trigger: a central law
// bound (by the M3 type-matching heuristic) only to functions with no
// `ensures` records the vocabulary advisory with the ratified wording. The
// advisory is green: it adds no diagnostic and changes no exit code.
func TestLawBindingAdvisoryFiresWithoutEnsures(t *testing.T) {
	res := checkSource(t, kata4StrippedSource)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (the advisory is never a diagnostic)", res.Errors)
	}
	var advisory *check.ContractClaim
	for i := range res.Claims {
		if res.Claims[i].Status == check.ClaimAdvisory {
			advisory = &res.Claims[i]
		}
	}
	if advisory == nil {
		t.Fatalf("no advisory claim in %#v", res.Claims)
	}
	if advisory.Claim != kata4AdvisoryClaim {
		t.Errorf("advisory claim = %q, want %q", advisory.Claim, kata4AdvisoryClaim)
	}
	if advisory.Function != "law comparison_total" {
		t.Errorf("advisory subject = %q, want \"law comparison_total\"", advisory.Function)
	}
}

// TestLawBindingAdvisoryCountsBoundFunctions pins the count for a law bound
// over two requires-only functions: the wording names every binding it
// disclaims, not just the first.
func TestLawBindingAdvisoryCountsBoundFunctions(t *testing.T) {
	res := checkSource(t, kata4StrippedSource+`
fn wider(a: Int, b: Int) -> Int
{
  a
}
`)
	var advisory *check.ContractClaim
	for i := range res.Claims {
		if res.Claims[i].Status == check.ClaimAdvisory {
			advisory = &res.Claims[i]
		}
	}
	if advisory == nil {
		t.Fatalf("no advisory claim in %#v", res.Claims)
	}
	want := "law comparison_total binds 2 functions; vocabulary-only — no conformance obligation"
	if advisory.Claim != want {
		t.Errorf("advisory claim = %q, want %q", advisory.Claim, want)
	}
}

// TestLawBindingAdvisorySilentWithEnsures is the negative control: when a
// bound function carries an `ensures`, the binding has conformance vocabulary
// and the advisory must not fire.
func TestLawBindingAdvisorySilentWithEnsures(t *testing.T) {
	res := checkSource(t, kata4Source)
	for _, c := range res.Claims {
		if c.Status == check.ClaimAdvisory {
			t.Errorf("advisory fired despite a bound `ensures`: %#v", c)
		}
	}
}

// TestLawBindingAdvisoryNeverFiresWithoutQuantifiers pins the scope line: a
// quantifier-less law binds nothing, so there is no type-guessed binding to
// disclaim and no row appears.
func TestLawBindingAdvisoryNeverFiresWithoutQuantifiers(t *testing.T) {
	res := checkSource(t, `law int_identity:
  1 == 1

fn one(n: Int) -> Int
{
  n
}
`)
	for _, c := range res.Claims {
		if c.Status == check.ClaimAdvisory {
			t.Errorf("advisory fired for a quantifier-less law: %#v", c)
		}
	}
}

// TestLawBindingAdvisoryInObligations pins the L2 obligations contract: the
// advisory is carried into the work list with kind "law" and the additive
// status value, while unproven rows still omit the field. The status field is
// obligations.json's first named additive addition (FROZEN-TYPE-ADDITIVE-CLASS):
// new values may appear, and a consumer must treat an unknown status as
// advisory-shaped (green, no action), never as an error.
func TestLawBindingAdvisoryInObligations(t *testing.T) {
	res := checkSource(t, kata4StrippedSource)
	obs := check.ObligationsForFile("kata4.belay", res)
	var advisory *check.Obligation
	unproven := 0
	for i := range obs {
		if obs[i].Status == string(check.ClaimAdvisory) {
			advisory = &obs[i]
		} else if obs[i].Status == "" {
			unproven++
		}
	}
	if advisory == nil {
		t.Fatalf("no advisory row in %#v", obs)
	}
	if advisory.Kind != check.ObligationLaw {
		t.Errorf("advisory kind = %q, want %q", advisory.Kind, check.ObligationLaw)
	}
	if advisory.Claim != kata4AdvisoryClaim {
		t.Errorf("advisory claim = %q, want %q", advisory.Claim, kata4AdvisoryClaim)
	}
	if advisory.Decide == "" || !strings.Contains(advisory.Decide, "ensures") {
		t.Errorf("advisory next move = %q, want the one way to give the binding force", advisory.Decide)
	}
	if unproven == 0 {
		t.Errorf("no status-less (unproven) rows beside the advisory: %#v", obs)
	}
}

// --- L3 stage B: the four kata4 quadrant pins ---
//
// The quadrant matrix crosses what a binding's PROVEN guarantees say about
// the law claim. Every fixture shares one shape — the central law
// ordered_params (for a: Int for b: Int smt.le(a, b)) bound by parameter
// types to bigger(a: Int, b: Int) -> Int — and only bigger's contracts and
// body change per quadrant:
//
//	1. unproven guarantee      -> conformance UNKNOWN advisory
//	2. guarantee entails claim -> conformance PROVEN
//	3. guarantee contradicts   -> conformance VIOLATED (hard error)
//	4. one-sided guarantee     -> conformance UNKNOWN advisory

// quadrantSource renders one quadrant fixture: the ordered_params law bound
// by type to bigger, with the caller's contracts and body. The law claim is
// a plain smt.* verb comparison, so no fixture drags a guard into either
// entailment query.
func quadrantSource(contracts, body string) string {
	return `law ordered_params:
  for a: Int
  for b: Int
  smt.le(a, b)

fn bigger(a: Int, b: Int) -> Int
` + contracts + `{
  ` + body + `
}
`
}

// proveZ3 runs one quadrant fixture through the full proof pass under z3,
// mirroring the five-second budget TestLawClaimSubjectProvenUnderZ3 gives the
// law row.
func proveZ3(t *testing.T, src string) *check.ProofResult {
	t.Helper()
	requireZ3(t)
	f, err := parseTestSource("kata4_quadrant.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return check.Prove([]byte(src), f, check.NewZ3(5*time.Second), check.ProofOptions{})
}

// conformanceRow returns the single conformance row of a one-binding quadrant
// fixture, and verifies the two-query caveat on it: query 2 re-uses query 1's
// encoding with only the goal flipped, Guards included, so any guard would
// route both entailment queries through guardsEntailed and change what
// PROVEN and VIOLATED mean. The quadrant fixtures speak plain smt.* verbs —
// no instantiated arithmetic compound, no divisor — so the shared encoding
// must carry no guards at all.
func conformanceRow(t *testing.T, res *check.ProofResult) check.ClaimResult {
	t.Helper()
	var row *check.ClaimResult
	for i := range res.Claims {
		if res.Claims[i].Kind != "conformance" {
			continue
		}
		if row != nil {
			t.Fatalf("multiple conformance rows in a one-binding fixture: %#v", res.Claims)
		}
		row = &res.Claims[i]
	}
	if row == nil {
		t.Fatalf("no conformance row in %#v", res.Claims)
	}
	if row.Function != "bigger" {
		t.Errorf("conformance subject = %q, want \"bigger\" (the fn under test)", row.Function)
	}
	if row.VC == nil {
		t.Fatalf("conformance row carries no VC: %#v", row)
	}
	if len(row.VC.Guards) != 0 {
		t.Errorf("conformance VC carries guards %v; plain smt.* verbs must not trip guardsEntailed on either query", row.VC.Guards)
	}
	return *row
}

// Quadrant 1 — an UNPROVEN guarantee. `ensures smt.le(result, a)` over a body
// that returns `b` is not discharged (result = b refutes it), so nothing is
// assumed at the binding. Empty assumptions decide nothing: query 1 is
// satisfiable and so is its negation, and the conformance row is UNKNOWN —
// advisory: Err() is nil and the row is never counted. An over-claim must not
// buy a conformance proof, and an unproven contract must not manufacture a
// contradiction either.
func TestLawConformanceUnprovenGuaranteeUnknownAdvisory(t *testing.T) {
	res := proveZ3(t, quadrantSource("  ensures smt.le(result, a)\n", "b"))
	row := conformanceRow(t, res)
	if row.Verdict.Kind != check.VerdictUnknown {
		t.Errorf("conformance verdict = %s (%s), want UNKNOWN advisory", row.Verdict.Kind, row.Verdict.Reason)
	}
	if row.Err() != nil {
		t.Errorf("Err() = %v, want nil (an undecided conformance is advisory)", row.Err())
	}
	if res.Unknown != 0 {
		t.Errorf("res.Unknown = %d, want 0 (an advisory conformance row is never counted)", res.Unknown)
	}
}

// Quadrant 2 — a PROVEN guarantee that ENTAILS the law claim. `requires
// smt.le(a, b)` discharges `ensures smt.le(a, b)`, and that proven fact is
// exactly the law claim, so query 1 is UNSAT — the guarantees entail the
// claim — and the conformance is PROVEN.
func TestLawConformanceProvenGuaranteeEntailsClaim(t *testing.T) {
	res := proveZ3(t, quadrantSource("  requires smt.le(a, b)\n  ensures smt.le(a, b)\n", "a"))
	row := conformanceRow(t, res)
	if row.Verdict.Kind != check.VerdictProven {
		t.Errorf("conformance verdict = %s (%s), want PROVEN", row.Verdict.Kind, row.Verdict.Reason)
	}
	if row.Err() != nil {
		t.Errorf("Err() = %v, want nil (PROVEN conformance)", row.Err())
	}
}

// Quadrant 3 — a PROVEN guarantee that CONTRADICTS the law claim. `requires
// smt.lt(b, a)` discharges `ensures smt.lt(b, a)`, and query 2 — the explicit
// negation — is UNSAT: the guarantees entail the claim's negation, a genuine
// contradiction between the contract and the law it is bound by. That is a
// hard VIOLATED: Err() is non-nil and the verdict is counted.
func TestLawConformanceContradictingGuaranteeViolated(t *testing.T) {
	res := proveZ3(t, quadrantSource("  requires smt.lt(b, a)\n  ensures smt.lt(b, a)\n", "a"))
	row := conformanceRow(t, res)
	if row.Verdict.Kind != check.VerdictViolated {
		t.Errorf("conformance verdict = %s (%s), want VIOLATED", row.Verdict.Kind, row.Verdict.Reason)
	}
	if row.Err() == nil {
		t.Errorf("Err() = nil, want the contradiction diagnostic (VIOLATED conformance is a hard error)")
	}
	if res.Violated == 0 {
		t.Errorf("res.Violated = 0, want the conformance contradiction counted")
	}
}

// Quadrant 4 — a ONE-SIDED proven guarantee. `ensures smt.le(result, a)` over
// a body that returns `a` is discharged, but the guarantee speaks about
// `result`, not about the law's a/b relation: it neither entails a ≤ b nor
// contradicts it. UNKNOWN again, advisory — the honest answer when the
// binding's proven strength does not reach the claim.
func TestLawConformanceOneSidedGuaranteeUnknownAdvisory(t *testing.T) {
	res := proveZ3(t, quadrantSource("  ensures smt.le(result, a)\n", "a"))
	row := conformanceRow(t, res)
	if row.Verdict.Kind != check.VerdictUnknown {
		t.Errorf("conformance verdict = %s (%s), want UNKNOWN advisory", row.Verdict.Kind, row.Verdict.Reason)
	}
	if row.Err() != nil {
		t.Errorf("Err() = %v, want nil (an undecided conformance is advisory)", row.Err())
	}
	if res.Unknown != 0 {
		t.Errorf("res.Unknown = %d, want 0 (an advisory conformance row is never counted)", res.Unknown)
	}
}
