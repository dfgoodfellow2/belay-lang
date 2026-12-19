package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// The H2 guard-asymmetry pins (findings-security-pass13-lawfixpoint.md, H2).
// A guarded guarantee (an arithmetic term records a no-overflow range side
// condition) was treated asymmetrically by the conformance seam: the law VC
// entailed the guard out of the target's requires (the law row PROVEN) while
// the conformance VC's assumption set — only the recorded ensures — could not,
// so the same guarantee downgraded at the seam; and `conformanceClaims`'
// default branch re-wrapped the guard-honesty reason with its canned wording,
// so the CLI user could not tell a guard-asymmetry UNKNOWN from a plain
// non-entailment. Worse, query 2 (the explicit negation) evaluated the
// negated goal under the ORIGINAL goal's stale guards: a wrap artifact (a
// model outside the guard's range) could fuse into a hard VIOLATED.
//
// The fix re-wraps the negated goal through `guardedGoal` in `conformanceVC`
// (guards in the direction the negation needs) and preserves the specific
// downgrade reason in `conformanceClaims`' default branch. The sound choice
// is the re-wrap, not dropping the guards: dropping them would let an
// unguarded negation read as refuted by a wrap artifact — a false hard
// VIOLATED for a contract that holds.
//
// The verdict table below was verified against the implementation; a
// regression that changes a verdict must fix the implementation, never a
// fixture.

// h2aSource is the H2 fixture: the law claim's `x + 1` records a no-overflow
// range guard. The law VC puts the fn's requires in its assumptions, so the
// guard is entailed (x ∈ [0,50] ⇒ x+1 ∈ [1,51]) and the law row is PROVEN.
// The conformance VC's assumption set is only the recorded ensures
// (`smt.le(x, 50)` — requires are not in it), so the guard is NOT entailed
// (x = INT64_MIN wraps) and the conformance row downgrades to UNKNOWN with
// the guard-honesty reason — no longer re-wrapped into the canned wording.
const h2aSource = `module h2a exposing ()

law range_law:
  for x: Int
  smt.le(x + 1, 100)

fn bounded(x: Int) -> Int
  requires smt.ge(x, 0)
  requires smt.le(x, 50)
  ensures smt.le(x, 50)
{
  x
}
`

// h2pSource is the positive control: the guarantees establish BOTH bounds, so
// the guard is entailed by the guarantees alone (x ∈ [0,50] ⇒ x+1 ∈ [1,51],
// inside int64) and the conformance row stays PROVEN — the asymmetry fix must
// not lose an honest conformance proof.
const h2pSource = `module h2p exposing ()

law range_law:
  for x: Int
  smt.le(x + 1, 100)

fn bounded(x: Int) -> Int
  requires smt.ge(x, 0)
  requires smt.le(x, 50)
  ensures smt.ge(x, 0)
  ensures smt.le(x, 50)
{
  x
}
`

// h2vSource is the genuine-violation control: the guarantees put x in
// [200,1000], so x+1 ∈ [201,1001] contradicts the claim INSIDE the guard's
// range (no wrap in sight). The guarded negation is entailed — the only shape
// a hard VIOLATED row may take — and the contradiction reason must say so.
const h2vSource = `module h2v exposing ()

law range_law:
  for x: Int
  smt.le(x + 1, 100)

fn over(x: Int) -> Int
  requires smt.ge(x, 200)
  requires smt.le(x, 1000)
  ensures smt.ge(x, 200)
  ensures smt.le(x, 1000)
{
  x
}
`

// h2wSource is the wrap-artifact control: the requires pin x = INT64_MAX and
// the matching ensure is PROVEN, so the conformance assumption set is exactly
// `x = INT64_MAX`. There x+1 wraps (the guard is false for the only admitted
// input), so the guarded negation is entailed only vacuously — every IN-RANGE
// input violates the claim, and there are none. Without the fix the stale
// guards on the negated copy fused this wrap artifact into a hard VIOLATED
// for a contract that holds; with the fix the unentailed guard downgrades
// query 2 to UNKNOWN with the guard reason.
const h2wSource = `module h2w exposing ()

law range_law:
  for x: Int
  smt.le(x + 1, 100)

fn wrapped(x: Int) -> Int
  requires smt.eq(x, 9223372036854775807)
  ensures smt.eq(x, 9223372036854775807)
{
  x
}
`

// guardReasonWording is the verbatim wording `guardsEntailed` emits (the
// guard-honesty gate) and that the conformance default branch now preserves.
const guardReasonWording = "claim is conditional on a guard that the assumptions do not establish"

// contradictionReasonWording is the verbatim wording `conformanceClaims`
// emits when query 2 stands PROVEN (a genuine contradiction).
const contradictionReasonWording = "the function's proven guarantees entail the negation of the law claim"

// TestGuardAsymH2FixtureLawProvenConformanceUnknown pins h2a: the law row
// stays PROVEN (the guard is entailed by the requires) while the conformance
// row is UNKNOWN with the guard wording surviving the default branch — the
// CLI user can now tell a guard-asymmetry UNKNOWN from a plain non-entailment.
func TestGuardAsymH2FixtureLawProvenConformanceUnknown(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h2a.belay", h2aSource)

	lawRows := lawRowsOf(res)
	if len(lawRows) != 1 {
		t.Fatalf("law rows = %d, want 1: %#v", len(lawRows), res.Claims)
	}
	if lawRows[0].Verdict.Kind != check.VerdictProven {
		t.Fatalf("law row = %s (%s), want PROVEN (the guard is entailed by the requires)",
			lawRows[0].Verdict.Kind, lawRows[0].Verdict.Reason)
	}

	confRows := conformanceRowsOf(res)
	if len(confRows) != 1 {
		t.Fatalf("conformance rows = %d, want 1: %#v", len(confRows), res.Claims)
	}
	c := confRows[0]
	if c.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("conformance row = %s (%s), want UNKNOWN", c.Verdict.Kind, c.Verdict.Reason)
	}
	if !strings.Contains(c.Verdict.Reason, guardReasonWording) {
		t.Errorf("conformance row reason = %q, want the guard wording %q preserved (the H2 asymmetry, named)", c.Verdict.Reason, guardReasonWording)
	}
	if !strings.Contains(c.Verdict.Reason, "conformance undecided") {
		t.Errorf("conformance row reason = %q, want the canned wording kept behind the specific reason", c.Verdict.Reason)
	}
	if c.Verdict.Reason != "" && strings.HasPrefix(c.Verdict.Reason, "conformance undecided") {
		t.Errorf("conformance row reason = %q, want the specific guard reason IN FRONT of the canned wording", c.Verdict.Reason)
	}
}

// TestGuardAsymPositiveControlStaysProven pins h2p: when the guarantees
// establish both bounds the guard is entailed by the guarantees alone and the
// conformance row stays PROVEN — the fix is a downgrade path for unentailed
// guards, never a tax on honest proofs.
func TestGuardAsymPositiveControlStaysProven(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h2p.belay", h2pSource)

	confRows := conformanceRowsOf(res)
	if len(confRows) != 1 {
		t.Fatalf("conformance rows = %d, want 1: %#v", len(confRows), res.Claims)
	}
	c := confRows[0]
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("conformance row = %s (%s), want PROVEN (both bounds recorded ⇒ the guard is entailed)",
			c.Verdict.Kind, c.Verdict.Reason)
	}
	if c.Verdict.Reason != "" {
		t.Errorf("conformance row reason = %q, want empty for a clean PROVEN", c.Verdict.Reason)
	}
	for _, r := range lawRowsOf(res) {
		if r.Verdict.Kind != check.VerdictProven {
			t.Errorf("law row = %s (%s), want PROVEN", r.Verdict.Kind, r.Verdict.Reason)
		}
	}
}

// TestGuardAsymGenuineViolationControl pins h2v: guarantees that contradict
// the claim inside the guard's range (x ∈ [200,1000] ⇒ x+1 ≥ 201 > 100, no
// wrap) must reach the hard VIOLATED verdict with the contradiction reason —
// the guarded-negation re-wrap restores the refutation path for guarded
// guarantees.
func TestGuardAsymGenuineViolationControl(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h2v.belay", h2vSource)

	confRows := conformanceRowsOf(res)
	if len(confRows) != 1 {
		t.Fatalf("conformance rows = %d, want 1: %#v", len(confRows), res.Claims)
	}
	c := confRows[0]
	if c.Verdict.Kind != check.VerdictViolated {
		t.Fatalf("conformance row = %s (%s), want VIOLATED (the contradiction holds inside the guard's range)",
			c.Verdict.Kind, c.Verdict.Reason)
	}
	if !strings.Contains(c.Verdict.Reason, contradictionReasonWording) {
		t.Errorf("conformance row reason = %q, want the contradiction wording %q", c.Verdict.Reason, contradictionReasonWording)
	}
	if c.Counterexample != nil {
		t.Errorf("conformance row counterexample = %#v, want nil (query 2's model, if any, satisfies the claim — it refutes nothing)", c.Counterexample)
	}
}

// TestGuardAsymWrapArtifactControl pins h2w: with x pinned to INT64_MAX the
// only admitted input sits OUTSIDE the guard's range (x+1 wraps), so the
// guarded negation is entailed only vacuously. The conformance row must be
// UNKNOWN with the guard reason — never a hard VIOLATED fused out of the
// wrap artifact.
func TestGuardAsymWrapArtifactControl(t *testing.T) {
	requireZ3(t)
	res := proveVacuity(t, "h2w.belay", h2wSource)

	// The ensure must be PROVEN: the control is only meaningful when the
	// conformance assumption set is non-empty (`x = INT64_MAX` recorded).
	ensures := 0
	for _, c := range res.Claims {
		switch c.Kind {
		case "ensures":
			if c.Function != "wrapped" {
				continue
			}
			ensures++
			if c.Verdict.Kind != check.VerdictProven {
				t.Errorf("ensures row %q = %s (%s), want PROVEN (the requires pin makes the guarantee honest)", c.Claim, c.Verdict.Kind, c.Verdict.Reason)
			}
		case "conformance":
			if c.Verdict.Kind != check.VerdictUnknown {
				t.Fatalf("conformance row = %s (%s), want UNKNOWN — a wrap artifact outside the guard's range is never a refutation",
					c.Verdict.Kind, c.Verdict.Reason)
			}
			if !strings.Contains(c.Verdict.Reason, guardReasonWording) {
				t.Errorf("conformance row reason = %q, want the guard wording %q (the unentailed guard is the whole story here)",
					c.Verdict.Reason, guardReasonWording)
			}
			if c.Counterexample != nil {
				t.Errorf("conformance row counterexample = %#v, want nil (an unknown must not carry a model)", c.Counterexample)
			}
		}
	}
	if ensures == 0 {
		t.Fatalf("no ensures rows for wrapped: %#v", res.Claims)
	}
	if res.Violated != 0 {
		t.Errorf("res.Violated = %d, want 0; the wrap artifact must not fuse into any hard verdict", res.Violated)
	}
}
