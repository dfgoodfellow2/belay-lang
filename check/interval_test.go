package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// NT-2: the constructed-field route is the PROVEN path for the containment law.
// A `type` with an Interval field whose claim is `iv.lo <= iv.hi`, constructed
// with constant endpoints, binds the concrete Decimals so the claim is a
// constant comparison the existing z3-free prover decides — no runtime guard.
func TestIntervalConstructedFieldClaimProven(t *testing.T) {
	res := checkSource(t, `rounding half_up

type Band {
  iv: Interval<2> where iv.lo <= iv.hi
}

fn make() -> Band
{
  Band(iv: interval(1.00, 2.00))
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	if got := fieldChecks(res); len(got) != 0 {
		t.Fatalf("field checks = %v, want none (the constant endpoints prove `lo <= hi`)", got)
	}
}

// NT-2: the QUANTIFIED containment law is honestly UNPROVEN. A two-variable
// relation (`iv.lo <= iv.hi` with both endpoints symbolic) is outside the
// z3-free fragment: `addLE` only records single-variable bounds. Extending it
// is a prover change deliberately out of this arc (a named future). The
// constructed-field route above is the proven path.
func TestIntervalQuantifiedLawUnproven(t *testing.T) {
	res := checkSource(t, `rounding half_up

law containment:
  for iv: Interval<2>
  iv.lo <= iv.hi
`)
	var claim *check.ContractClaim
	for i := range res.Claims {
		if strings.HasPrefix(res.Claims[i].Function, "law ") {
			claim = &res.Claims[i]
		}
	}
	if claim == nil {
		t.Fatalf("no law claim recorded: %#v", res.Claims)
	}
	if claim.Status != check.ClaimUnproven {
		t.Fatalf("status = %s, want unproven (two-variable relations are outside the fragment); reason: %s", claim.Status, claim.Reason)
	}
}

// NT-2: construction with a lower bound above the upper is a check-time
// refusal — v1 intervals are never empty by construction. (A computed empty
// interval needs solving ops, which v1 does not have.)
func TestIntervalConstructionRefusedLoGreaterThanHi(t *testing.T) {
	res := checkSource(t, `rounding half_up

fn f() -> Interval<2>
{
  interval(2.00, 1.00)
}
`)
	var found *belayerr.Err
	for i := range res.Errors {
		if res.Errors[i].Code == belayerr.EClaim {
			found = res.Errors[i]
		}
	}
	if found == nil {
		t.Fatalf("errors = %v, want an E_CLAIM for lo > hi", res.Errors)
	}
	if !strings.Contains(found.Msg, "exceeds upper bound") {
		t.Fatalf("message = %q, want the lo > hi refusal", found.Msg)
	}
}

// NT-2: interval endpoints must share one scale; mixing is E_TYPE.
func TestIntervalScaleMixingRefused(t *testing.T) {
	res := checkSource(t, `rounding half_up

fn f() -> Interval<2>
{
  interval(1.0, 2.00)
}
`)
	var found *belayerr.Err
	for i := range res.Errors {
		if res.Errors[i].Code == belayerr.EType {
			found = res.Errors[i]
		}
	}
	if found == nil {
		t.Fatalf("errors = %v, want an E_TYPE for the mixed endpoint scales", res.Errors)
	}
}
