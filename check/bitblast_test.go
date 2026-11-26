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
