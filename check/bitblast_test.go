package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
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
