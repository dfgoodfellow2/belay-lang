package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// obligationsSource produces one obligation of every kind the list knows:
// an unproven contract claim, an unproven law, and a construction-site runtime
// field guard. Nothing here is an error: the fast gate reports them as work.
const obligationsSource = `type Account {
  owner: String
  balance: Int where balance >= 0
}

law nonnegative:
  for n: Int
  0 <= n

fn unbounded(x: Int, y: Int) -> Int
  requires is_positive(x)
  ensures is_positive(y)
{
  x
}

fn open(owner: String, deposit: Int) -> Account
{
  Account(owner: owner, balance: deposit)
}
`

// TestObligationsEveryUnprovenClaimAppears pins the M33 work-list contract:
// every unproven claim (contract, law, field guard) is present exactly once,
// keyed by an editable surface, with an honest next move and a reason. Proven
// claims never appear; a decided violation is a diagnostic, not an obligation.
func TestObligationsEveryUnprovenClaimAppears(t *testing.T) {
	res := checkSource(t, obligationsSource)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (unproven is advisory)", res.Errors)
	}

	obs := check.ObligationsForFile("test.belay", res)
	if len(obs) != 3 {
		t.Fatalf("obligations = %#v, want exactly 3 (contract, law, field guard)", obs)
	}

	kinds := make(map[string]check.Obligation, len(obs))
	for _, o := range obs {
		if o.Surface == "" || !strings.HasPrefix(o.Surface, "test.belay:") {
			t.Errorf("obligation %#v has no file:line surface", o)
		}
		if o.Claim == "" {
			t.Errorf("obligation %#v has no claim text", o)
		}
		if o.Decide == "" {
			t.Errorf("obligation %#v has no what-would-decide-it line", o)
		}
		kinds[o.Kind] = o
	}

	contract, ok := kinds[check.ObligationContract]
	if !ok {
		t.Fatalf("no contract obligation in %#v", obs)
	}
	if !strings.Contains(contract.Claim, "is_positive(y)") {
		t.Errorf("contract claim = %q, want the unproven ensures", contract.Claim)
	}
	if !strings.Contains(contract.Decide, "belay proof") {
		t.Errorf("contract next move = %q, want the solver gate named", contract.Decide)
	}

	law, ok := kinds[check.ObligationLaw]
	if !ok {
		t.Fatalf("no law obligation in %#v", obs)
	}
	if !strings.Contains(law.Claim, "law nonnegative") {
		t.Errorf("law claim = %q", law.Claim)
	}

	guard, ok := kinds[check.ObligationFieldGuard]
	if !ok {
		t.Fatalf("no field-claim-guard obligation in %#v", obs)
	}
	if guard.Claim != "balance >= 0" {
		t.Errorf("guard claim = %q, want balance >= 0", guard.Claim)
	}
	if !strings.Contains(guard.Decide, "requires") || !strings.Contains(guard.Decide, "when") {
		t.Errorf("guard next move = %q, want the two static doors named", guard.Decide)
	}
}

// TestObligationsExcludeProvenAndViolated keeps the list to actual work:
// a proven claim needs no action, and a refuted claim already failed the gate.
func TestObligationsExcludeProvenAndViolated(t *testing.T) {
	proven := checkSource(t, `fn bounded(n: Int) -> Int
  requires is_positive(n)
  ensures is_positive(n)
{
  n
}
`)
	if obs := check.ObligationsForFile("proven.belay", proven); len(obs) != 0 {
		t.Fatalf("proven obligations = %#v, want none", obs)
	}

	violated := checkSource(t, `fn bad(n: Int) -> Int
  requires is_negative(n)
  ensures is_positive(n)
{
  n
}
`)
	if len(violated.Errors) == 0 {
		t.Fatal("expected a refuted claim diagnostic")
	}
	if obs := check.ObligationsForFile("violated.belay", violated); len(obs) != 0 {
		t.Fatalf("violated obligations = %#v, want none (it is a diagnostic, exit 2)", obs)
	}
}

// TestObligationsEmptyShape: a clean file yields an empty, non-nil work list so
// consumers can iterate unconditionally.
func TestObligationsEmptyShape(t *testing.T) {
	res := checkSource(t, `fn one() -> Int { 1 }
`)
	obs := check.ObligationsForFile("empty.belay", res)
	if obs == nil {
		t.Fatal("obligations = nil, want an empty slice")
	}
	if len(obs) != 0 {
		t.Fatalf("obligations = %#v, want none", obs)
	}
	if got := check.ObligationsForFile("nil.belay", nil); got != nil {
		t.Fatalf("nil result obligations = %#v, want nil", got)
	}
}
