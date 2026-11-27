package check_test

import (
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// TestM34DottedCallGeneratesObligation pins the generator half of the wave-5 S1
// fix: a capability/interface call is no longer skipped, so its declared
// `requires` becomes a call obligation with the actual argument substituted.
// The fake solver keeps this independent of z3; the CLI test pins the verdict.
func TestM34DottedCallGeneratesObligation(t *testing.T) {
	src := []byte(`capability AcctStore: AcctSource

interface AcctSource read {
  fn fetch(n: Int) -> Int
    requires smt.ge(n, 0)
}

type Source {
  seed: Int
}

impl AcctSource for Source {
  fn fetch(n: Int) -> Int {
    n
  }
}

fn drain(src: AcctSource) -> Int {
  src.fetch(-5)
}
`)
	f, err := syntax.Parse("m34.belay", src)
	if err != nil {
		t.Fatal(err)
	}
	summary := check.Check(src, f).Summary
	calls := check.ProveCalls(src, f, summary, fakeSolver{})
	var found bool
	for _, c := range calls {
		if c.Kind == "call" && c.Callee == "AcctSource.fetch" {
			found = true
			if c.Claim != "call AcctSource.fetch requires smt.ge(-5, 0)" {
				t.Errorf("claim = %q, want the dotted obligation with the argument substituted", c.Claim)
			}
			if c.Function != "drain" {
				t.Errorf("function = %q, want drain", c.Function)
			}
		}
	}
	if !found {
		var seen []string
		for _, c := range calls {
			seen = append(seen, c.Claim)
		}
		t.Fatalf("no obligation for AcctSource.fetch; obligations: %v", seen)
	}
}

// TestM34ContractlessDottedCallGeneratesNothing guards against over-rejection:
// Print's methods declare no `requires`, so a dotted Print call must not create
// a call obligation.
func TestM34ContractlessDottedCallGeneratesNothing(t *testing.T) {
	src := []byte(`fn main(out: PrintCapability) -> Int {
  let _ = out.print("ok")
  0
}
`)
	f, err := syntax.Parse("m34_print.belay", src)
	if err != nil {
		t.Fatal(err)
	}
	summary := check.Check(src, f).Summary
	if calls := check.ProveCalls(src, f, summary, fakeSolver{}); len(calls) != 0 {
		t.Fatalf("Print call generated %d obligations, want 0: %v", len(calls), calls)
	}
}

// TestM34RequiresDischargeIsRecorded pins the marker the gate consumes: a body
// whose field claim flips to proven because of `requires` is flagged, and a
// body that needs no precondition is not.
func TestM34RequiresDischargeIsRecorded(t *testing.T) {
	discharged := []byte(`type Account {
  balance: Int where balance >= 0
}

fn open(deposit: Int) -> Account
  requires smt.ge(deposit, 0)
{
  Account(balance: deposit)
}
`)
	f, err := syntax.Parse("m34_discharge.belay", discharged)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := check.Check(discharged, f).Summary.Function("open")
	if !ok {
		t.Fatal("missing summary for open")
	}
	if !s.RequiresDischarge {
		t.Fatal("requires-based discharge was not recorded")
	}

	plain := []byte(`type Account {
  balance: Int where balance >= 0
}

fn make(n: Int) -> Account {
  Account(balance: 0)
}
`)
	f2, err := syntax.Parse("m34_plain.belay", plain)
	if err != nil {
		t.Fatal(err)
	}
	s2, ok := check.Check(plain, f2).Summary.Function("make")
	if !ok {
		t.Fatal("missing summary for make")
	}
	if s2.RequiresDischarge {
		t.Fatal("a branch-only proof must not be marked requires-dependent")
	}
}
