package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// NT-1: the z3-free prover decides a law quantified over Decimal fields without
// any new solver. A Decimal value is an Int scaled by its type-level scale, and
// a comparison over it linearizes exactly like an Int comparison, so the
// existing reflexive/interval machinery decides the law at `belay check`.
func TestDecimalLawPassthrough(t *testing.T) {
	res := checkSource(t, `rounding half_up

law decimal_order_reflexive:
  for a: Decimal<2>
  a <= a
  a == a
`)
	var proved int
	for _, c := range res.Claims {
		if strings.HasPrefix(c.Function, "law ") {
			if c.Status != check.ClaimProven {
				t.Fatalf("law claim %q status = %s, want proven (reason: %s)", c.Function, c.Status, c.Reason)
			}
			proved++
		}
	}
	if proved != 2 {
		t.Fatalf("proven law claims = %d, want 2 (claims: %#v)", proved, res.Claims)
	}
}
