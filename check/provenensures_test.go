package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// The lane-2 pins (stage A): a direct callee's PROVEN ensures is assumed at
// the call result. The kata shape is the lane-1 recalibrated `nonneg`: its
// branches are decided by the Base verb `is_positive`, so both path VCs are
// PROVEN, and the proof pass records `ensures smt.ge(result, 0)` for it.
//
//   1. Composition proves: a caller whose ensures is exactly the callee's
//      guarantee is discharged PROVEN by the assumed guarantee.
//   2. An over-claim stays UNKNOWN: the assumed guarantee constrains the
//      result but does not entail a stronger claim, and the satisfiable model
//      is downgraded (Opaque downgrades VIOLATED, never PROVEN).
//   3. Stripped guarantees regress to UNKNOWN: with the callee's ensures
//      removed, nothing is assumed and the call result stays honestly opaque.

// claimByFnAndText resolves one claim by its owning function and claim text.
// Caller and callee often claim the same text (`ensures smt.ge(result, 0)`),
// so claimByText's first-match rule cannot separate them here.
func claimByFnAndText(t *testing.T, res *check.ProofResult, fn, text string) check.ClaimResult {
	t.Helper()
	for _, c := range res.Claims {
		if c.Function == fn && c.Claim == text {
			return c
		}
	}
	var seen []string
	for _, c := range res.Claims {
		seen = append(seen, c.Function+" | "+c.Claim+" | "+c.Verdict.Kind.String())
	}
	t.Fatalf("claim %q of %q not found; claims:\n%s", text, fn, strings.Join(seen, "\n"))
	return check.ClaimResult{}
}

const provenEnsuresRepro = `fn nonneg(x: Int) -> Int
  ensures smt.ge(result,0)
{
  when is_positive(x) { x } else { 0 }
}

fn twice0(x: Int) -> Int
  ensures smt.ge(result,0)
{
  nonneg(x)
}

fn over(x: Int) -> Int
  ensures smt.ge(result,1)
{
  nonneg(x)
}
`

// TestProvenEnsuresCompositionProves pins pin 1: `twice0` claims exactly the
// guarantee its callee proved, so the instantiated assumption entails the
// caller's goal and the claim is PROVEN. The sat-model downgrade only touches
// VIOLATED verdicts; a genuine entailment is never demoted.
func TestProvenEnsuresCompositionProves(t *testing.T) {
	requireZ3(t)
	normalized := ensureModule("test.belay", []byte(provenEnsuresRepro))
	f, err := parseTestSource("test.belay", normalized)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove(normalized, f, z3Solver(), check.ProofOptions{})

	callee := claimByFnAndText(t, res, "nonneg", "ensures smt.ge(result, 0)")
	if callee.Verdict.Kind != check.VerdictProven {
		t.Fatalf("nonneg ensures verdict = %v, want PROVEN (calibration)", callee.Verdict.Kind)
	}

	caller := claimByFnAndText(t, res, "twice0", "ensures smt.ge(result, 0)")
	if caller.Verdict.Kind != check.VerdictProven {
		t.Fatalf("twice0 ensures verdict = %v (%s), want PROVEN (the callee's proven guarantee entails it)",
			caller.Verdict.Kind, caller.Verdict.Reason)
	}
	if !strings.Contains(skipReasons(caller), "call result constrained by the callee's proven ensures (direct callee, stage 1)") {
		t.Errorf("twice0's trail does not name the proven-ensures assumption:\n%s", skipReasons(caller))
	}
}

// TestProvenEnsuresOverClaimStaysUnknown pins pin 2: `over` claims a STRICTER
// bound than the callee proved. The assumed `result >= 0` does not entail
// `result >= 1`; the solver's satisfiable model over the opaque result
// constant is downgraded, so the claim is honestly UNKNOWN — never PROVEN by
// a weaker guarantee, never VIOLATED on a model that is not a counterexample.
func TestProvenEnsuresOverClaimStaysUnknown(t *testing.T) {
	requireZ3(t)
	normalized := ensureModule("test.belay", []byte(provenEnsuresRepro))
	f, err := parseTestSource("test.belay", normalized)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove(normalized, f, z3Solver(), check.ProofOptions{})

	over := claimByFnAndText(t, res, "over", "ensures smt.ge(result, 1)")
	if over.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("over ensures verdict = %v, want UNKNOWN (a proven `>= 0` does not entail `>= 1`)",
			over.Verdict.Kind)
	}
	if !strings.Contains(over.Verdict.Reason, "satisfiable model is not a counterexample") {
		t.Errorf("over's UNKNOWN reason does not name the sat-model downgrade: %s", over.Verdict.Reason)
	}
}

// TestProvenEnsuresStrippedGuaranteeRegresses pins pin 3: the callee's ensures
// is stripped, so the proof pass records nothing for it and the caller's claim
// regresses to UNKNOWN with the honest opaque-result trail. A guarantee is
// only assumed when it was actually proven in the same pass.
func TestProvenEnsuresStrippedGuaranteeRegresses(t *testing.T) {
	requireZ3(t)
	src := `fn nonneg(x: Int) -> Int
{
  when is_positive(x) { x } else { 0 }
}

fn twice0(x: Int) -> Int
  ensures smt.ge(result,0)
{
  nonneg(x)
}
`
	normalized := ensureModule("test.belay", []byte(src))
	f, err := parseTestSource("test.belay", normalized)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove(normalized, f, z3Solver(), check.ProofOptions{})

	caller := claimByFnAndText(t, res, "twice0", "ensures smt.ge(result, 0)")
	if caller.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("twice0 ensures verdict = %v, want UNKNOWN (the callee proves nothing to assume)",
			caller.Verdict.Kind)
	}
	trail := skipReasons(caller)
	if strings.Contains(trail, "call result constrained by the callee's proven ensures (direct callee, stage 1)") {
		t.Errorf("a callee with no proven ensures was assumed anyway:\n%s", trail)
	}
	if !strings.Contains(trail, "call result's value is opaque; its sort is recovered from the callee's declaration") {
		t.Errorf("the stripped-guarantee trail does not name the honest opaque-result skip:\n%s", trail)
	}
}
