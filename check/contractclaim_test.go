package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// TestCheckContractClaimProven pins the M22 z3-free contract prover's positive
// path: a linear comparison that follows from the requires is reported PROVEN
// by `belay check` (which runs no solver).
func TestCheckContractClaimProven(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Int
  requires smt.ge(n, 1)
  ensures smt.gt(n, 0)
{
  n
}
`)
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1: %#v", len(res.Claims), res.Claims)
	}
	c := res.Claims[0]
	if c.Status != check.ClaimProven {
		t.Fatalf("status = %s, want proven (reason: %s)", c.Status, c.Reason)
	}
	if c.Function != "f" || !strings.Contains(c.Claim, "smt.gt") {
		t.Errorf("claim record = %#v, want f / smt.gt", c)
	}
}

// TestCheckContractClaimD02Violated pins the DeepSeek finding's fix: a provably
// false contract is no longer silently green. `belay check` reports the violated
// claim as a structured, non-fatal item.
func TestCheckContractClaimD02Violated(t *testing.T) {
	res := checkFixture(t, "redteam/d02_check_false_claim.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (a violated contract is a warning, not an error)", res.Errors)
	}
	var found *check.ContractClaim
	for i := range res.Claims {
		if res.Claims[i].Function == "misclassify" {
			found = &res.Claims[i]
		}
	}
	if found == nil {
		t.Fatalf("no contract claim for misclassify: %#v", res.Claims)
	}
	if found.Status != check.ClaimViolated {
		t.Fatalf("status = %s, want violated (reason: %s)", found.Status, found.Reason)
	}
	if !strings.Contains(found.Claim, "is_negative") {
		t.Errorf("claim = %q, want the is_negative ensures", found.Claim)
	}
}

// TestCheckContractClaimOpaqueUnproven pins that an opaque contract verb is an
// unproven obligation, never a guess in either direction.
func TestCheckContractClaimOpaqueUnproven(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Int
  ensures lawful(n)
{
  n
}
`)
	if len(res.Claims) != 1 {
		t.Fatalf("claims = %d, want 1: %#v", len(res.Claims), res.Claims)
	}
	if res.Claims[0].Status != check.ClaimUnproven {
		t.Fatalf("status = %s, want unproven", res.Claims[0].Status)
	}
}

// TestCheckLawClaimNotSilentGreen pins DeepSeek wave-2 #1 (M26): a
// program-scoped `law` declaration enters the z3-free advisory prover, so
// `belay check` reports a claim item for it. A false law is never silently
// green; the interval prover may honestly report `unproven` for an unbounded
// relation, which is acceptable — the requirement is that a claim exists.
func TestCheckLawClaimNotSilentGreen(t *testing.T) {
	res := checkFixture(t, "proof_violation.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (the law claim is advisory)", res.Errors)
	}
	var found *check.ContractClaim
	for i := range res.Claims {
		if res.Claims[i].Function == "law nonnegative" {
			found = &res.Claims[i]
		}
	}
	if found == nil {
		t.Fatalf("no claim for `law nonnegative`; the law is silently green: %#v", res.Claims)
	}
	if found.Status == check.ClaimProven {
		t.Fatalf("false law `0 <= n` must never be reported proven: %#v", *found)
	}
	if !strings.Contains(found.Claim, "0 <= n") {
		t.Errorf("claim = %q, want the law's claim text", found.Claim)
	}
}
