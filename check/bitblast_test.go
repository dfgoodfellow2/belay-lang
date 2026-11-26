package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// TestBitblastRingIdentities is the M13 headline: wrapping int64 arithmetic is
// a commutative ring, so the two nonlinear identities are PROVEN by the
// bitblast tier. The fast Int path cannot decide them and stays honest UNKNOWN.
func TestBitblastRingIdentities(t *testing.T) {
	requireZ3(t)
	src := readFixture(t, "proof_bitblast_ring.belay")
	f := parse(t, string(src))

	fast := check.Prove(src, f, z3Solver(), check.ProofOptions{})
	if fast.Proven != 0 || fast.Unknown != 2 || fast.Violated != 0 {
		t.Fatalf("fast counts = proven %d, unknown %d, violated %d; want 0/2/0",
			fast.Proven, fast.Unknown, fast.Violated)
	}
	for _, c := range fast.Claims {
		if c.Verdict.Kind != check.VerdictUnknown {
			t.Errorf("%s = %s, want UNKNOWN without bitblast", c.Claim, c.Verdict.Kind)
		}
	}

	slow := check.Prove(src, f, z3Solver(), check.ProofOptions{Bitblast: true})
	if slow.Proven != 2 || slow.Unknown != 0 || slow.Violated != 0 {
		t.Fatalf("bitblast counts = proven %d, unknown %d, violated %d; want 2/0/0 (reasons: %v)",
			slow.Proven, slow.Unknown, slow.Violated, reasons(slow))
	}
}

// TestBitblastWrapBreaksOrder pins the ring-versus-order distinction: the same
// wrapping algebra that proves a*b == b*a does NOT preserve order. `a - 1 < a`
// is true over the true integers and false at a = INT64_MIN, where the
// subtraction wraps to INT64_MAX. The ring premise forces the nonlinear retry,
// and the BV model prints back as a signed int64.
func TestBitblastWrapBreaksOrder(t *testing.T) {
	requireZ3(t)
	src := readFixture(t, "proof_bitblast_wrap.belay")
	f := parse(t, string(src))

	fast := check.Prove(src, f, z3Solver(), check.ProofOptions{})
	if fast.Violated != 0 || fast.Unknown != 1 {
		t.Fatalf("fast counts = proven %d, unknown %d, violated %d; want 0/1/0",
			fast.Proven, fast.Unknown, fast.Violated)
	}

	slow := check.Prove(src, f, z3Solver(), check.ProofOptions{Bitblast: true})
	if slow.Violated != 1 || slow.Unknown != 0 || slow.Proven != 0 {
		t.Fatalf("bitblast counts = proven %d, unknown %d, violated %d; want 0/0/1 (reasons: %v)",
			slow.Proven, slow.Unknown, slow.Violated, reasons(slow))
	}
	c := slow.Claims[0]
	if c.Counterexample == nil {
		t.Fatal("wrap violation must carry a counterexample")
	}
	var aValue string
	for _, v := range c.Counterexample.Values {
		if v.Name == "a" {
			aValue = v.Value
		}
	}
	if aValue != "-9223372036854775808" {
		t.Fatalf("counterexample a = %q, want the signed INT64_MIN (values: %v)",
			aValue, c.Counterexample.Values)
	}
	if c.VC == nil || !c.VC.Bitblast {
		t.Error("the violated claim should be reported from the bitblasted VC")
	}
}

// TestBitblastDivisibleBy proves the M13 condition verb: divisible_by(n*2, 2)
// is bvsrem(n*2, 2) == 0 under the honest nonzero-divisor assumption.
func TestBitblastDivisibleBy(t *testing.T) {
	requireZ3(t)
	src := readFixture(t, "proof_divisible_by.belay")
	f := parse(t, string(src))

	fast := check.Prove(src, f, z3Solver(), check.ProofOptions{})
	if fast.Unknown != 1 || fast.Proven != 0 {
		t.Fatalf("fast counts = proven %d, unknown %d; want 0/1", fast.Proven, fast.Unknown)
	}

	slow := check.Prove(src, f, z3Solver(), check.ProofOptions{Bitblast: true})
	if slow.Proven != 1 || slow.Unknown != 0 || slow.Violated != 0 {
		t.Fatalf("bitblast counts = proven %d, unknown %d, violated %d; want 1/0/0 (reasons: %v)",
			slow.Proven, slow.Unknown, slow.Violated, reasons(slow))
	}
	if !strings.Contains(slow.Claims[0].VC.Goal, "bvsrem") {
		t.Errorf("goal = %q, want a bvsrem encoding", slow.Claims[0].VC.Goal)
	}
}

func reasons(res *check.ProofResult) []string {
	var out []string
	for _, c := range res.Claims {
		out = append(out, c.Claim+": "+c.Verdict.Reason)
	}
	return out
}

// TestMapDuplicateKeyLenIsHonest pins M22's honest map-literal length. A map
// literal with a duplicate key collapses at run time (last value wins, first
// position kept), so the syntactic entry count is NOT the length. The translator
// claims an exact length only for distinct literal/atom keys; otherwise `len`
// stays uninterpreted and a satisfiable model is not a counterexample. The g13
// fixture used to prove `len == 2` falsely; it is now honestly UNKNOWN.
func TestMapDuplicateKeyLenIsHonest(t *testing.T) {
	requireZ3(t)
	src := `fn test_map_dup() -> Int
  ensures smt.eq(result, 2)
{
  let m: Map<String, Int> = ["a": 1, "a": 2]
  m.len()
}

fn main() -> Int {
  test_map_dup()
}
`
	f := parse(t, src)
	res := check.Prove([]byte(src), f, z3Solver(), check.ProofOptions{})
	if res.Proven != 0 || res.Unknown != 1 || res.Violated != 0 {
		t.Fatalf("counts = proven %d, unknown %d, violated %d; want 0/1/0 (was a false PROVEN before M22)\nreasons: %v",
			res.Proven, res.Unknown, res.Violated, reasons(res))
	}
	c := res.Claims[0]
	if c.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("duplicate-key len claim = %s, want UNKNOWN", c.Verdict.Kind)
	}
	if !strings.Contains(c.Verdict.Reason, "opaque") {
		t.Errorf("unknown reason = %q, want the opaque-terms honesty reason", c.Verdict.Reason)
	}
	var skipped []string
	for _, s := range c.VC.Skips {
		skipped = append(skipped, s.Reason)
	}
	joined := strings.Join(skipped, "\n")
	if !strings.Contains(joined, "map literal length is not statically decidable") {
		t.Errorf("skips = %q, want the duplicate-key reason", joined)
	}
}

// TestDivGuardIsEntailedNotAssumed pins M22's guard rule for division. The
// bitblast encoding used to ASSUME `divisor != 0`, so `x / x == 1` was PROVEN
// while the runtime crashes at x = 0. A guard now only supports a PROVEN
// verdict when the surrounding assumptions entail it: without a nonzero
// precondition the verdict is UNKNOWN; with `requires smt.ne(x, 0)` it is
// PROVEN.
func TestDivGuardIsEntailedNotAssumed(t *testing.T) {
	requireZ3(t)

	unprotected := `fn self_div(x: Int) -> Int
  ensures smt.eq(result, 1)
{
  x / x
}
`
	f := parse(t, unprotected)
	res := check.Prove([]byte(unprotected), f, z3Solver(), check.ProofOptions{Bitblast: true})
	if res.Proven != 0 || res.Unknown != 1 || res.Violated != 0 {
		t.Fatalf("no-precondition counts = proven %d, unknown %d, violated %d; want 0/1/0 (was a false PROVEN)\nreasons: %v",
			res.Proven, res.Unknown, res.Violated, reasons(res))
	}
	if c := res.Claims[0]; !strings.Contains(c.Verdict.Reason, "conditional on a guard") {
		t.Errorf("no-precondition reason = %q, want the guard-not-entailed reason", c.Verdict.Reason)
	}

	protected := `fn self_div(x: Int) -> Int
  requires smt.ne(x, 0)
  ensures smt.eq(result, 1)
{
  x / x
}
`
	f2 := parse(t, protected)
	res2 := check.Prove([]byte(protected), f2, z3Solver(), check.ProofOptions{Bitblast: true})
	if res2.Proven != 1 || res2.Unknown != 0 || res2.Violated != 0 {
		t.Fatalf("require-nonzero counts = proven %d, unknown %d, violated %d; want 1/0/0\nreasons: %v",
			res2.Proven, res2.Unknown, res2.Violated, reasons(res2))
	}
}

// TestOverflowGuardConditional pins M22's fast-path overflow guard. The Int path
// models mathematical integers, but the runtime wraps at 64 bits, so
// `successor(n) ensures result > n` used to be PROVEN while the runtime returned
// INT64_MIN. The claim is now conditional on a no-overflow guard that the
// assumptions do not establish, so it is UNKNOWN. Crucially the overflow reason
// must NOT trigger the bitblast retry: asking the BV64 tier would turn the
// honest UNKNOWN into a VIOLATED (a genuine wrap counterexample), and the
// regression requires UNKNOWN with no bitblast promotion.
func TestOverflowGuardConditional(t *testing.T) {
	requireZ3(t)
	const src = `fn successor(n: Int) -> Int
  ensures smt.gt(result, n)
{
  n + 1
}
`
	for _, bitblast := range []bool{false, true} {
		f, err := syntax.Parse("successor.belay", []byte(src))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		res := check.Prove([]byte(src), f, z3Solver(), check.ProofOptions{Bitblast: bitblast})
		if res.Proven != 0 || res.Unknown != 1 || res.Violated != 0 {
			t.Fatalf("bitblast=%v counts = proven %d, unknown %d, violated %d; want 0/1/0 (the overflow guard is not entailed)\nreasons: %v",
				bitblast, res.Proven, res.Unknown, res.Violated, reasons(res))
		}
		if !strings.Contains(res.Claims[0].Verdict.Reason, "conditional on a guard") {
			t.Errorf("bitblast=%v reason = %q, want the guard-not-entailed reason",
				bitblast, res.Claims[0].Verdict.Reason)
		}
	}
}

// TestOverflowGuardLenAxiomsKeepConcatProven pins that the length range axioms
// (0 <= len(x) <= MaxInt64/4) discharge the overflow guard on the len-concat
// sum. Without the axioms `len(a) + len(b)` is unbounded, its guard is not
// entailed, and this M10/M12 length proof would regress to UNKNOWN.
func TestOverflowGuardLenAxiomsKeepConcatProven(t *testing.T) {
	requireZ3(t)
	res := proveFixture(t, "proof_len_concat_params.belay", z3Solver())
	if res.Proven != 1 || res.Unknown != 0 || res.Violated != 0 {
		t.Fatalf("counts = proven %d, unknown %d, violated %d; want 1/0/0 (len axioms must discharge the concat overflow guard)\nreasons: %v",
			res.Proven, res.Unknown, res.Violated, reasons(res))
	}
}

// TestFieldClaimOverflowRefusal pins the M14 prover's overflow refusal. The
// saturating interval prover used to treat `INT64_MAX + 1` as an unbounded-but-
// positive value, so `NonNegative(value: 9223372036854775807 + 1)` proved
// `value >= 0` while the runtime wraps to INT64_MIN. The prover now flags the
// overflow-possible term and records a runtime FieldCheck instead of a proof.
func TestFieldClaimOverflowRefusal(t *testing.T) {
	src := []byte(`type NonNegative {
  value: Int where value >= 0
}

fn make_overflow() -> NonNegative {
  NonNegative(value: 9223372036854775807 + 1)
}
`)
	f, err := syntax.Parse("overflow.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Check(src, f)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (an unprovable claim is a FieldCheck obligation, not an error)", res.Errors)
	}
	got := fieldChecks(res)
	if len(got) != 1 {
		t.Fatalf("field checks = %v, want exactly one runtime obligation (no false proof)", got)
	}
	if got[0].Construction != "NonNegative" || got[0].Field != "value" {
		t.Errorf("obligation = %+v, want NonNegative.value", got[0])
	}
	if !strings.Contains(got[0].Claim, "value >= 0") {
		t.Errorf("obligation claim = %q, want `value >= 0`", got[0].Claim)
	}
}
