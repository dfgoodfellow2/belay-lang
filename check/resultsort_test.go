package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// The lane-1 pins: a direct call's result recovers its sort from the callee's
// declaration, so a claim about a call result encodes against the right sort
// instead of failing with sort confusion. The value stays opaque — only the
// sort is recovered, and only from a callee that precedes the caller in the
// same file.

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
// the recovered-sort skip reason, and stay UNKNOWN — the call result's value
// is still opaque, so proving anything about it would be dishonest.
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
		t.Fatalf("twice ensures verdict = %v, want UNKNOWN (the call result's value is opaque)", ensures.Verdict.Kind)
	}
	trail := skipReasons(ensures)
	if strings.Contains(trail, "compares non-integer values") {
		t.Errorf("sort confusion survived the recovery: %s", trail)
	}
	if !strings.Contains(trail, "call result's value is opaque; its sort is recovered from the callee's declaration") {
		t.Errorf("skips missing the recovered-sort reason:\n%s", trail)
	}
}

// TestDirectCallSortForwardReferenceStaysOpaque pins the scope rule: a callee
// declared AFTER the caller (or not declared at all) is unresolvable, so its
// result sort stays opaque and the claim keeps the honest opaque-result skip —
// no recovered-sort reason, no guessed sort.
func TestDirectCallSortForwardReferenceStaysOpaque(t *testing.T) {
	requireZ3(t)
	src := `fn forwarder(x: Int) -> Int
  ensures smt.ge(result,0)
{
  later(x)
}

fn later(x: Int) -> Int
{
  x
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
