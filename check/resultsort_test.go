package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// The lane-1 pins: a direct call's result recovers its sort from the callee's
// declaration, so a claim about a call result encodes against the right sort
// instead of failing with sort confusion. Only the sort is recovered, and only
// from a callee that precedes the caller in the same file. Lane 2 adds the
// stage-1 guarantee: when that callee's own ensures claims were discharged
// PROVEN in the same pass, they are instantiated as assumptions at the call
// (check/provenensures_test.go pins the verdict outcomes; this file pins the
// encoding and the skip trail).

// skipReasons flattens a claim's skip trail for reason assertions.
func skipReasons(c check.ClaimResult) string {
	var joined []string
	for _, s := range c.VC.Skips {
		joined = append(joined, s.Claim+": "+s.Reason)
	}
	return strings.Join(joined, "; ")
}

const resultSortRepro = `fn nonneg(x: Int) -> Int
  ensures smt.ge(result,0)
{
  when is_positive(x) { x } else { 0 }
}

fn twice(x: Int) -> Int
  ensures smt.ge(result,1)
{
  nonneg(x)
}
`

// TestDirectCallResultSortRecovers pins the sort-recovery mechanism: `twice`'s
// ensures claims about the result of a call to a preceding same-file callee.
// The claim must encode (no "compares non-integer values" sort error), record
// the callee's proven-ensures assumption in its skip trail, and stay UNKNOWN —
// `nonneg` guarantees `result >= 0`, which constrains the call result without
// entailing `result >= 1`.
func TestDirectCallResultSortRecovers(t *testing.T) {
	requireZ3(t)
	normalized := ensureModule("test.belay", []byte(resultSortRepro))
	f, err := parseTestSource("test.belay", normalized)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove(normalized, f, z3Solver(), check.ProofOptions{})

	// Calibration: the callee's own claim is decided, so the harness is live.
	// `nonneg`'s branches are decided by the Base verb `is_positive` (built-in
	// comparison), so both path VCs PROVEN.
	nonneg := claimByText(t, res, "ensures smt.ge(result, 0)")
	if nonneg.Function != "nonneg" {
		t.Fatalf("first ensures claim belongs to %q, want `nonneg`", nonneg.Function)
	}
	if nonneg.Verdict.Kind != check.VerdictProven {
		t.Fatalf("nonneg ensures verdict = %v, want PROVEN (calibration)", nonneg.Verdict.Kind)
	}

	// `twice`'s claim text differs from `nonneg`'s so claimByText resolves it
	// unambiguously; `smt.ge(result, 1)` still exercises the recovered-sort
	// encoding against the callee's Int declaration.
	ensures := claimByText(t, res, "ensures smt.ge(result, 1)")
	if ensures.Function != "twice" {
		t.Fatalf("ensures claim belongs to %q, want `twice`; claims: %+v", ensures.Function, res.Claims)
	}
	if ensures.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("twice ensures verdict = %v, want UNKNOWN (the assumption constrains but does not entail the claim)", ensures.Verdict.Kind)
	}
	// The verdict stays UNKNOWN: the assumed guarantee `smt.ge(result, 0)`
	// constrains the call result but does not entail `smt.ge(result, 1)`, and
	// the result constant is still not pinned to a concrete value. What the
	// trail must record is the new stage-1 wording — the callee's PROVEN
	// ensures were instantiated as assumptions (lane 2), so the sort-recovery
	// skip no longer names the opaque path.
	trail := skipReasons(ensures)
	if strings.Contains(trail, "compares non-integer values") {
		t.Errorf("sort confusion survived the recovery: %s", trail)
	}
	if !strings.Contains(trail, "call result constrained by the callee's proven ensures (direct callee, stage 1)") {
		t.Errorf("skips missing the proven-ensures reason:\n%s", trail)
	}
}

// TestDirectCallSortForwardReferenceStaysOpaque pins the honest-opaque rule
// for a genuinely undeclared callee: with the L3 fixpoint a same-file forward
// reference composes (pinned in proof_fixpoint_test.go), so an unresolvable
// callee is one that is NOT declared anywhere. Its result sort stays opaque
// and the claim keeps the honest opaque-result skip — no recovered-sort
// reason, no guessed sort.
func TestDirectCallSortForwardReferenceStaysOpaque(t *testing.T) {
	requireZ3(t)
	src := `fn forwarder(x: Int) -> Int
  ensures smt.ge(result,0)
{
  mystery(x)
}
`
	normalized := ensureModule("test.belay", []byte(src))
	f, err := parseTestSource("test.belay", normalized)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Prove(normalized, f, z3Solver(), check.ProofOptions{})
	ensures := claimByText(t, res, "ensures smt.ge(result, 0)")
	if ensures.Function != "forwarder" {
		t.Fatalf("ensures claim belongs to %q, want `forwarder`; claims: %+v", ensures.Function, res.Claims)
	}
	if ensures.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("forwarder ensures verdict = %v, want UNKNOWN", ensures.Verdict.Kind)
	}
	trail := skipReasons(ensures)
	if strings.Contains(trail, "recovered from the callee's declaration") {
		t.Errorf("forward reference resolved its sort; it must stay opaque: %s", trail)
	}
	if !strings.Contains(trail, "return expression is opaque") {
		t.Errorf("skips missing the opaque-result reason:\n%s", trail)
	}
}
