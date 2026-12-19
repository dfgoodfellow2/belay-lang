package check_test

import (
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
)

// The three-chain pins nail down the L3 fixpoint: proofs compose through the
// call chain via the bounded fixpoint over the declaration graph. Each fixture
// is the same shape (leaf -> mid -> top, all ensuring `smt.ge(result, 0)`)
// with the declaration order or the contract seam varied. The verdict table
// below was verified against the implementation; a regression that changes a
// verdict must fix the implementation, never a fixture.

// v1_directSource declares the chain leaf -> mid -> top: the fixpoint reaches
// each callee's proven ensures before its caller's claim is decided.
const v1_directSource = `module v1_direct exposing ()

fn leaf(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  when is_positive(x) {
    x
  } else {
    0
  }
}

fn mid(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  leaf(x)
}

fn top(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  mid(x)
}
`

// v2_forwardSource is the headline: the SAME chain declared in forward order
// (top first, leaf last). Forward references must compose — the fixpoint over
// the declaration graph must not care where in the file a callee sits.
const v2_forwardSource = `module v2_forward exposing ()

fn top(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  mid(x)
}

fn mid(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  leaf(x)
}

fn leaf(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  when is_positive(x) {
    x
  } else {
    0
  }
}
`

// v3_nocontractSource drops `mid`'s ensures: the contract-less intermediary is
// the honest gap. `leaf` stays PROVEN (its own body decides it); `top` stays
// UNKNOWN because the call result crossing `mid` carries no proven guarantee.
const v3_nocontractSource = `module v3_nocontract exposing ()

fn leaf(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  when is_positive(x) {
    x
  } else {
    0
  }
}

fn mid(x: Int) -> Int
{
  leaf(x)
}

fn top(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  mid(x)
}
`

// v4_cycleSource closes the chain on itself (a -> b -> a). Cycles are the
// other honest gap: both members stay UNKNOWN, and the fixpoint must
// terminate instead of chasing the loop.
const v4_cycleSource = `module v4_cycle exposing ()

fn a(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  b(x)
}

fn b(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  a(x)
}
`

// v5_conformanceSource adds a law binding all three functions by shape. The
// conformance seam must fire for every bound function, in declaration order.
const v5_conformanceSource = `module v5_conformance exposing ()

law nonneg_binding:
  for x: Int
  smt.ge(result, 0)

fn leaf(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  when is_positive(x) {
    x
  } else {
    0
  }
}

fn mid(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  leaf(x)
}

fn top(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  mid(x)
}
`

// v5f_conformance_fwdSource is v5 in forward order: the conformance rows must
// be identical, proving the seam composes through forward references too.
const v5f_conformance_fwdSource = `module v5f_conformance_fwd exposing ()

law nonneg_binding:
  for x: Int
  smt.ge(result, 0)

fn top(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  mid(x)
}

fn mid(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  leaf(x)
}

fn leaf(x: Int) -> Int
  ensures smt.ge(result, 0)
{
  when is_positive(x) {
    x
  } else {
    0
  }
}
`

// stage1SkipReason is the ratified stage-1 skip wording: the call result is
// not inlined; it is constrained by the callee's already-proven ensures.
const stage1SkipReason = "call result constrained by the callee's proven ensures (direct callee, stage 1)"

// opaqueResultSkipReason is the interface rule's honest wording for a call
// whose callee carries no proven contract.
const opaqueResultSkipReason = "call result's value is opaque; its sort is recovered from the callee's declaration"

func proveFixpoint(t *testing.T, name, src string) *check.ProofResult {
	t.Helper()
	f, err := parseTestSource(name, []byte(src))
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return check.Prove([]byte(src), f, check.NewZ3(5*time.Second), check.ProofOptions{})
}

// ensuresRowsOf collects the Kind=="ensures" rows for one function.
func ensuresRowsOf(res *check.ProofResult, fn string) []check.ClaimResult {
	var out []check.ClaimResult
	for _, c := range res.Claims {
		if c.Kind == "ensures" && c.Function == fn {
			out = append(out, c)
		}
	}
	return out
}

func skipReasonOf(c check.ClaimResult, claim string) string {
	for _, s := range c.Skips {
		if s.Claim == claim {
			return s.Reason
		}
	}
	return ""
}

// TestProofFixpointDirectChain pins the direct chain: leaf is PROVEN on both
// of its rows (the fixpoint revisits it once per path), and mid/top are PROVEN
// with the stage-1 skip — the call result is constrained by the callee's
// proven ensures rather than inlined.
func TestProofFixpointDirectChain(t *testing.T) {
	requireZ3(t)
	res := proveFixpoint(t, "v1_direct.belay", v1_directSource)

	leaf := ensuresRowsOf(res, "leaf")
	if len(leaf) != 2 {
		t.Fatalf("leaf ensures rows = %d, want 2 (one per path through the chain)", len(leaf))
	}
	for i, c := range leaf {
		if c.Verdict.Kind != check.VerdictProven {
			t.Errorf("leaf row %d = %s (%s), want PROVEN", i, c.Verdict.Kind, c.Verdict.Reason)
		}
	}
	mid := ensuresRowsOf(res, "mid")
	top := ensuresRowsOf(res, "top")
	if len(mid) != 1 || len(top) != 1 {
		t.Fatalf("mid/top ensures rows = %d/%d, want 1/1", len(mid), len(top))
	}
	if mid[0].Verdict.Kind != check.VerdictProven {
		t.Errorf("mid = %s (%s), want PROVEN", mid[0].Verdict.Kind, mid[0].Verdict.Reason)
	}
	if top[0].Verdict.Kind != check.VerdictProven {
		t.Errorf("top = %s (%s), want PROVEN", top[0].Verdict.Kind, top[0].Verdict.Reason)
	}
	for _, c := range []check.ClaimResult{mid[0], top[0]} {
		got := skipReasonOf(c, "result")
		if !strings.Contains(got, stage1SkipReason) {
			t.Errorf("%s's result skip = %q, want the stage-1 callee-ensures reason", c.Function, got)
		}
	}
}

// TestProofFixpointForwardChain pins the headline: the same chain declared top
// first composes identically. Forward references must be proven, with the
// same stage-1 skip shape as the direct order.
func TestProofFixpointForwardChain(t *testing.T) {
	requireZ3(t)
	res := proveFixpoint(t, "v2_forward.belay", v2_forwardSource)

	leaf := ensuresRowsOf(res, "leaf")
	if len(leaf) != 2 {
		t.Fatalf("leaf ensures rows = %d, want 2", len(leaf))
	}
	for i, c := range leaf {
		if c.Verdict.Kind != check.VerdictProven {
			t.Errorf("leaf row %d = %s (%s), want PROVEN", i, c.Verdict.Kind, c.Verdict.Reason)
		}
	}
	mid := ensuresRowsOf(res, "mid")
	top := ensuresRowsOf(res, "top")
	if len(mid) != 1 || len(top) != 1 {
		t.Fatalf("mid/top ensures rows = %d/%d, want 1/1", len(mid), len(top))
	}
	if mid[0].Verdict.Kind != check.VerdictProven {
		t.Errorf("mid = %s (%s), want PROVEN (forward order must compose)", mid[0].Verdict.Kind, mid[0].Verdict.Reason)
	}
	if top[0].Verdict.Kind != check.VerdictProven {
		t.Errorf("top = %s (%s), want PROVEN (forward order must compose)", top[0].Verdict.Kind, top[0].Verdict.Reason)
	}
	for _, c := range []check.ClaimResult{mid[0], top[0]} {
		got := skipReasonOf(c, "result")
		if !strings.Contains(got, stage1SkipReason) {
			t.Errorf("%s's result skip = %q, want the stage-1 callee-ensures reason", c.Function, got)
		}
	}
}

// TestProofFixpointNoContractIntermediary pins the honest gap: with no
// contract on the intermediary, `leaf` is still PROVEN from its own body, and
// `top` is UNKNOWN with the opaque-result skip — the interface rule, not a
// prover failure.
func TestProofFixpointNoContractIntermediary(t *testing.T) {
	requireZ3(t)
	res := proveFixpoint(t, "v3_nocontract.belay", v3_nocontractSource)

	leaf := ensuresRowsOf(res, "leaf")
	if len(leaf) == 0 {
		t.Fatalf("no leaf ensures rows: %#v", res.Claims)
	}
	for i, c := range leaf {
		if c.Verdict.Kind != check.VerdictProven {
			t.Errorf("leaf row %d = %s (%s), want PROVEN", i, c.Verdict.Kind, c.Verdict.Reason)
		}
	}
	top := ensuresRowsOf(res, "top")
	if len(top) != 1 {
		t.Fatalf("top ensures rows = %d, want 1", len(top))
	}
	if top[0].Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("top = %s (%s), want UNKNOWN (contract-less intermediary)", top[0].Verdict.Kind, top[0].Verdict.Reason)
	}
	got := skipReasonOf(top[0], "result")
	if !strings.Contains(got, opaqueResultSkipReason) {
		t.Errorf("top's result skip = %q, want the opaque-result interface reason", got)
	}
}

// TestProofFixpointCycleStaysUnknownAndTerminates pins the other honest gap:
// a mutual cycle never becomes PROVEN (each member's guarantee would have to
// assume itself), both members are UNKNOWN, and the run terminates. Reaching
// a verdict table at all IS the termination pin — a runaway fixpoint never
// returns.
func TestProofFixpointCycleStaysUnknownAndTerminates(t *testing.T) {
	requireZ3(t)
	res := proveFixpoint(t, "v4_cycle.belay", v4_cycleSource)

	for _, fn := range []string{"a", "b"} {
		rows := ensuresRowsOf(res, fn)
		if len(rows) == 0 {
			t.Fatalf("no ensures rows for %s: %#v", fn, res.Claims)
		}
		for i, c := range rows {
			if c.Verdict.Kind != check.VerdictUnknown {
				t.Errorf("%s row %d = %s (%s), want UNKNOWN (cycles are honestly unknown)",
					fn, i, c.Verdict.Kind, c.Verdict.Reason)
			}
			if c.Verdict.Kind == check.VerdictViolated {
				t.Errorf("%s row %d reports VIOLATED; a cycle is UNKNOWN, never a counterexample", fn, i)
			}
		}
	}
}

// TestProofFixpointConformanceBothOrders pins the conformance seam across both
// declaration orders: every conformance row (Kind=="conformance") for leaf,
// mid, and top is PROVEN in v5 AND v5f — the law's guarantee reaches each
// bound function through the same fixpoint that composes the ensures. The
// `kind=law` rows stay UNKNOWN-tolerant: the L1 honesty rule keeps the law's
// subject the law itself, and an UNKNOWN law row is advisory, never a
// diagnostic.
func TestProofFixpointConformanceBothOrders(t *testing.T) {
	requireZ3(t)
	for _, tt := range []struct {
		name string
		src  string
	}{
		{"v5_conformance.belay", v5_conformanceSource},
		{"v5f_conformance_fwd.belay", v5f_conformance_fwdSource},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := proveFixpoint(t, tt.name, tt.src)

			conformance := map[string]check.ClaimResult{}
			for _, c := range res.Claims {
				switch c.Kind {
				case "conformance":
					if _, dup := conformance[c.Function]; dup {
						t.Errorf("duplicate conformance row for %s", c.Function)
						continue
					}
					conformance[c.Function] = c
				case "law":
					// L1 honesty: the law's subject is the law itself.
					if !strings.HasPrefix(c.Function, "law ") {
						t.Errorf("law row subject = %q, want the \"law <name>\" form", c.Function)
					}
					if c.Verdict.Kind == check.VerdictViolated {
						t.Errorf("law row = VIOLATED; law rows stay UNKNOWN-tolerant")
					}
					if c.Verdict.Kind != check.VerdictUnknown && c.Verdict.Kind != check.VerdictProven {
						t.Errorf("law row verdict = %s, want UNKNOWN (or the honest skip)", c.Verdict.Kind)
					}
				}
			}
			for _, fn := range []string{"leaf", "mid", "top"} {
				c, ok := conformance[fn]
				if !ok {
					t.Fatalf("no conformance row for %s: claims %#v", fn, res.Claims)
				}
				if c.Verdict.Kind != check.VerdictProven {
					t.Errorf("%s conformance = %s (%s), want PROVEN in %s",
						fn, c.Verdict.Kind, c.Verdict.Reason, tt.name)
				}
			}
		})
	}
}
