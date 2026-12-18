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
func TestLawClaimSubjectIsTheLaw(t *testing.T) {
	res := proveTranslations(t, kata4Source)
	lawClaims := 0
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
		}
	}
	if lawClaims == 0 {
		t.Fatalf("no law claim rows in %#v", res.Claims)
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
	for _, c := range res.Claims {
		if strings.Contains(c.Function, "bigger") {
			t.Errorf("claim row %#v names the bound function; the binding guess must stay out of proof subjects", c)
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
