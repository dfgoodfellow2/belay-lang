package check_test

import (
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
)

// The pass-13 vacuity pins (the headline finding of
// .redteam/findings-security-pass13-lawfixpoint.md). A PROVEN verdict over a
// contradictory assumption set proves nothing: z3 refutes the negated goal
// because the assumptions admit no model, so ANY goal — including an arbitrary
// claim the function's contracts never supported — came out "proven" with
// exit 0. The fix extends the runloop precedent (check/runlooplaw.go: "the
// invariant's assumption set is contradictory; the obligation is not
// vacuously proven") to every solver-decided surface: the law VC, the
// conformance two-query pair, and the fn-ensures pass whose `proven`-table
// recording was the laundering source.
//
// The verdict table below was verified against the implementation; a
// regression that changes a verdict must fix the implementation, never a
// fixture.

// h1cSource is the exit-0 laundering shape: contradictory requires, no
// ensures, no conformance machinery involved. The arbitrary claim
// `smt.ge(x, 100)` must never be PROVEN for the fn whose requires contradict.
const h1cSource = `module h1c exposing ()

law arbitrary_claim:
  for x: Int
  smt.ge(x, 100)

fn isolate(x: Int) -> Int
  requires smt.lt(x, 0)
  requires smt.gt(x, 0)
{
  x
}
`

// h1iSource adds the honest sibling: a type-matched helper fn with no
// requires, so the law binds BOTH functions and the table once carried a
// PROVEN row and a VIOLATED row for the same claim. After the fix the
// contradictory target is undecided and the satisfiable target stays refuted.
const h1iSource = `module h1i exposing ()

law arbitrary_claim:
  for x: Int
  smt.ge(x, 100)

fn isolate(x: Int) -> Int
  requires smt.lt(x, 0)
  requires smt.gt(x, 0)
{
  x
}

fn leaf(y: Int) -> Int
{
  y
}
`

// h1bSource is the conformance-seam laundering shape: contradictory requires
// plus two incompatible ensures over a call body (the call result is opaque to
// the z3-free refuter, so the shape survives check clean). Before the fix both
// ensures were PROVEN vacuously, recorded into the shared proven table, and
// the jointly-UNSAT recorded pair made the conformance query 1 trivially
// UNSAT — conformance PROVEN for the arbitrary law claim.
const h1bSource = `module h1b exposing ()

law arbitrary_claim:
  for x: Int
  smt.ge(x, 100)

fn launder(x: Int) -> Int
  requires smt.lt(x, 0)
  requires smt.gt(x, 0)
  ensures smt.le(result, 10)
  ensures smt.ge(result, 20)
{
  leaf(x)
}

fn leaf(x: Int) -> Int
{
  x
}
`

// h1eSource is h1b with a branchy body: the laundering is body-shape
// independent, so the pin covers the `when` shape too.
const h1eSource = `module h1e exposing ()

law arbitrary_claim:
  for x: Int
  smt.ge(x, 100)

fn branchy(x: Int) -> Int
  requires smt.lt(x, 0)
  requires smt.gt(x, 0)
  ensures smt.le(result, 10)
  ensures smt.ge(result, 20)
{
  let neg = x < 0
  when neg {
    leaf(x)
  } else {
    leaf(x)
  }
}

fn leaf(x: Int) -> Int
{
  x
}
`

func proveVacuity(t *testing.T, name, src string) *check.ProofResult {
	t.Helper()
	f, err := parseTestSource(name, []byte(src))
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return check.Prove([]byte(src), f, check.NewZ3(5*time.Second), check.ProofOptions{})
}

// lawRowsOf collects the Kind=="law" rows of one proof result.
func lawRowsOf(res *check.ProofResult) []check.ClaimResult {
	var out []check.ClaimResult
	for _, c := range res.Claims {
		if c.Kind == "law" {
			out = append(out, c)
		}
	}
	return out
}

func conformanceRowsOf(res *check.ProofResult) []check.ClaimResult {
	var out []check.ClaimResult
	for _, c := range res.Claims {
		if c.Kind == "conformance" {
			out = append(out, c)
		}
	}
	return out
}

// TestVacuityLawVCContradictoryRequires pins h1c: the law claim over a
// contradictory-requires fn is UNKNOWN with the vacuity reason — never PROVEN,
// never exit-0 material. The precedent wording names the class: not vacuously
// proven.
func TestVacuityLawVCContradictoryRequires(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h1c.belay", h1cSource)

	rows := lawRowsOf(res)
	if len(rows) != 1 {
		t.Fatalf("law rows = %d, want 1: %#v", len(rows), res.Claims)
	}
	r := rows[0]
	if r.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("law row = %s (%s), want UNKNOWN; a contradictory assumption set is not a proof",
			r.Verdict.Kind, r.Verdict.Reason)
	}
	if !strings.Contains(r.Verdict.Reason, "assumption set is contradictory") {
		t.Errorf("law row reason = %q, want the vacuity wording", r.Verdict.Reason)
	}
	if res.Proven != 0 {
		t.Errorf("res.Proven = %d, want 0; nothing was honestly proven here", res.Proven)
	}
	if res.Vacuous != 0 {
		t.Errorf("res.Vacuous = %d, want 0 (the M12 no-subject counter; vacuity here is a verdict reason, not a subject count)", res.Vacuous)
	}
}

// TestVacuityLawVCSiblingRowStaysHonest pins h1i: the law bound to every
// type-matched fn keeps its honest refutation for the satisfiable target while
// the contradictory target downgrades — the two verdicts about one claim are
// now consistent (undecided vs refuted, never proven vs refuted).
func TestVacuityLawVCSiblingRowStaysHonest(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h1i.belay", h1iSource)

	// Law rows carry `Function: "law arbitrary_claim"` with no target-name
	// suffix — the binding targets are data in LawReport.Targets, not in the
	// claim's subject string. The two rows (one per target, in the same order
	// as report.Targets) are distinguishable by verdict shape: the
	// contradictory-requires isolate downgrades to UNKNOWN with the vacuity
	// reason, the satisfiable leaf keeps its honest refutation.
	rows := lawRowsOf(res)
	if len(rows) != 2 {
		t.Fatalf("law rows = %d, want 2: %#v", len(rows), res.Claims)
	}
	if len(res.Laws) != 1 || len(res.Laws[0].Targets) != 2 {
		t.Fatalf("law report targets = %#v, want one law with two named targets", res.Laws)
	}
	var unknownWithReason, violated bool
	for _, r := range rows {
		switch r.Verdict.Kind {
		case check.VerdictUnknown:
			if !strings.Contains(r.Verdict.Reason, "assumption set is contradictory") {
				t.Errorf("unknown law row reason = %q, want the vacuity wording", r.Verdict.Reason)
			}
			unknownWithReason = true
		case check.VerdictViolated:
			if r.Counterexample == nil || len(r.Counterexample.Values) == 0 {
				t.Errorf("violated law row lost its counterexample: %#v", r.Counterexample)
			}
			violated = true
		default:
			t.Errorf("law row verdict = %s (%s), want UNKNOWN or VIOLATED only — never PROVEN", r.Verdict.Kind, r.Verdict.Reason)
		}
	}
	if !unknownWithReason {
		t.Errorf("no UNKNOWN law row with the vacuity reason: %#v", rows)
	}
	if !violated {
		t.Errorf("no VIOLATED law row; the honest sibling regressed: %#v", rows)
	}
	// The refuted target's model is a concrete refutation of the arbitrary
	// claim: x = 99, below the claimed bound and inside the satisfiable fn.
	var leaf *check.ClaimResult
	for i := range rows {
		if rows[i].Verdict.Kind == check.VerdictViolated {
			leaf = &rows[i]
		}
	}
	if leaf == nil || len(leaf.Counterexample.Values) == 0 ||
		leaf.Counterexample.Values[0].Name != "x" || leaf.Counterexample.Values[0].Value != "99" {
		t.Errorf("violated law row counterexample = %v, want x = 99", leaf.Counterexample)
	}
}

// TestVacuityEnsuresNotRecordedIntoProvenTable pins the laundering source
// (h1b): a vacuously-proven ensure must never reach the shared `proven` table,
// so the conformance assumption set stays empty and the conformance question
// stays honestly undecided — it can never become PROVEN for the arbitrary law
// claim.
func TestVacuityEnsuresNotRecordedIntoProvenTable(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h1b.belay", h1bSource)

	// Every one of the fn's own ensures rows is UNKNOWN with the vacuity
	// reason: the contradictory requires made z3's assumption set UNSAT, and
	// the honest downgrade fires before recordProvenEnsures counts a PROVEN.
	ensures := 0
	for _, c := range res.Claims {
		switch c.Kind {
		case "ensures":
			if c.Function != "launder" {
				continue
			}
			ensures++
			if c.Verdict.Kind != check.VerdictUnknown {
				t.Errorf("ensures row %q = %s (%s), want UNKNOWN", c.Claim, c.Verdict.Kind, c.Verdict.Reason)
			} else if !strings.Contains(c.Verdict.Reason, "assumption set is contradictory") {
				t.Errorf("ensures row %q reason = %q, want the vacuity wording", c.Claim, c.Verdict.Reason)
			}
		case "law":
			if strings.Contains(c.Function, "launder") && c.Verdict.Kind == check.VerdictProven {
				t.Errorf("law row for launder = PROVEN; the law VC's contradictory assumption set must downgrade")
			}
		case "conformance":
			if c.Verdict.Kind == check.VerdictProven {
				t.Errorf("conformance row %q = PROVEN; a fn whose guarantees were never proven cannot conform to anything", c.Claim)
			}
		}
	}
	if ensures == 0 {
		t.Fatalf("no ensures rows for launder: %#v", res.Claims)
	}
	for _, c := range res.Claims {
		if c.Verdict.Kind == check.VerdictProven {
			t.Errorf("claim %q (kind %s) = PROVEN; nothing in this fixture is honestly provable", c.Claim, c.Kind)
		}
	}
	if res.Proven != 0 {
		t.Errorf("res.Proven = %d, want 0", res.Proven)
	}
	// The conformance question must still be ASKED (the row exists, undecided)
	// even though its answer is advisory: the seam must not silently vanish.
	if len(conformanceRowsOf(res)) == 0 {
		t.Errorf("no conformance row for launder; the advisory question disappeared")
	}
}

// TestVacuityConformanceBrachyBody pins h1e: the same laundering shape with a
// branchy body — the downgrade is body-shape independent.
func TestVacuityConformanceBrachyBody(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h1e.belay", h1eSource)

	for _, c := range res.Claims {
		if c.Verdict.Kind == check.VerdictProven {
			t.Errorf("claim %q (kind %s) = PROVEN; nothing in this fixture is honestly provable", c.Claim, c.Kind)
		}
	}
	if res.Proven != 0 {
		t.Errorf("res.Proven = %d, want 0", res.Proven)
	}
	ensures := 0
	for _, c := range res.Claims {
		if c.Kind == "ensures" && c.Function == "branchy" {
			ensures++
			if c.Verdict.Kind != check.VerdictUnknown || !strings.Contains(c.Verdict.Reason, "assumption set is contradictory") {
				t.Errorf("ensures row %q = %s (%s), want UNKNOWN with the vacuity reason", c.Claim, c.Verdict.Kind, c.Verdict.Reason)
			}
		}
	}
	if ensures == 0 {
		t.Fatalf("no ensures rows for branchy: %#v", res.Claims)
	}
	if len(conformanceRowsOf(res)) == 0 {
		t.Errorf("no conformance row for branchy; the advisory question disappeared")
	}
}

// TestVacuityPositiveControlStaysProven is the honest-side control: the same
// shapes with SATISFIABLE requires keep every legitimate verdict — the
// vacuity check fires only on an UNSAT assumption set, never on an
// unsatisfiable goal. The proof fixpoint fixtures (proof_fixpoint_test.go)
// pin the composed chains; this control pins the single-fn contract shapes
// alongside them.
//
// The law claim names the quantifier `x` (entailed by the fn's requires), not
// `result`: a law is a claim about the bound variable, and a `result`
// reference is not the quantifier — the same comment pattern
// TestProofFixpointConformanceBothOrders documents for its law claims. The
// fn's `ensures smt.ge(x, 0)` mirrors that choice for the conformance seam:
// conformance's assumption set is ONLY the fn's proven guarantees (never the
// requires), so a guarantee about the parameter is what makes the entailment
// decidable there.
func TestVacuityPositiveControlStaysProven(t *testing.T) {
	requireZ3(t)
	src := `module vac_control exposing ()

law nonneg_binding:
  for x: Int
  smt.ge(x, 0)

fn bounded(x: Int) -> Int
  requires smt.ge(x, 0)
  requires smt.le(x, 50)
  ensures smt.ge(x, 0)
  ensures smt.ge(result, 0)
{
  x
}
`
	res := proveVacuity(t, "vac_control.belay", src)

	provenEnsures, provenLaw, conformance := 0, 0, 0
	for _, c := range res.Claims {
		switch c.Kind {
		case "ensures":
			if c.Verdict.Kind == check.VerdictProven {
				provenEnsures++
			} else {
				t.Errorf("ensures row %q = %s (%s), want PROVEN (satisfiable requires are not vacuity)", c.Claim, c.Verdict.Kind, c.Verdict.Reason)
			}
		case "law":
			if c.Verdict.Kind == check.VerdictProven {
				provenLaw++
			}
		case "conformance":
			if c.Verdict.Kind == check.VerdictProven {
				conformance++
			} else {
				t.Errorf("conformance row = %s (%s), want PROVEN", c.Verdict.Kind, c.Verdict.Reason)
			}
		}
	}
	if provenEnsures == 0 {
		t.Errorf("no PROVEN ensures row; the positive control regressed")
	}
	if provenLaw == 0 || conformance == 0 {
		t.Errorf("law/conformance PROVEN rows = %d/%d, want both PROVEN (the vacuity check must not touch satisfiable assumption sets)", provenLaw, conformance)
	}
}
