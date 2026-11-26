package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

const recordTypeSource = `type Account {
  owner: String
  balance: Int where balance >= 0
}
`

// TestRecordConstructionAndFields: construction evaluates memberwise args and
// field reads return the declared values.
func TestRecordConstructionAndFields(t *testing.T) {
	res := runSource(t, recordTypeSource+`fn main(out: PrintCapability) -> Int
{
  let acct = Account(owner: "ada", balance: 4)
  let _ = out.print(acct)
  acct.balance
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(4) {
		t.Errorf("value = %v, want 4", res.val)
	}
	if !strings.Contains(res.out, `Account{owner: "ada", balance: 4}`) {
		t.Errorf("output = %q, want the canonical record rendering", res.out)
	}
}

// TestRecordStructuralEquality: same type and all fields equal => equal; a
// changed field => unequal.
func TestRecordStructuralEquality(t *testing.T) {
	res := runSource(t, recordTypeSource+`fn main(out: PrintCapability) -> Bool
{
  let a = Account(owner: "ada", balance: 4)
  let b = Account(owner: "ada", balance: 4)
  let c = { a | balance = 5 }
  let _ = out.print(a == b)
  a == b
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(true) {
		t.Errorf("equal records compared unequal: %v", res.val)
	}

	res = runSource(t, recordTypeSource+`fn main(out: PrintCapability) -> Bool
{
  let a = Account(owner: "ada", balance: 4)
  let c = { a | balance = 5 }
  a == c
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(false) {
		t.Errorf("different records compared equal: %v", res.val)
	}
}

// TestFieldClaimGuardFires: an unprovable claim is enforced at run time with
// the shared E_RUNTIME diagnostic.
func TestFieldClaimGuardFires(t *testing.T) {
	res := runSource(t, recordTypeSource+`fn main(out: PrintCapability) -> Int
{
  let a = Account(owner: "ada", balance: 0 - 1)
  a.balance
}
`, 1, Options{})
	if res.err == nil {
		t.Fatal("want E_RUNTIME, got a value")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want E_RUNTIME", res.err.Code)
	}
	if !strings.Contains(res.err.Msg, "field claim violated: balance >= 0") {
		t.Errorf("message = %q", res.err.Msg)
	}
}

// TestStaticProvenBranchRunsClean is the parity subtlety: inside
// `when is_positive(x)` the claim is statically proven (no obligation, no
// guard), so a positive value runs clean; the same function with a negative
// value outside the branch fails at the guardless construction? No: the
// checker would reject that call site. Here the branch guards the value, and
// the run must succeed with no field-check diagnostic.
func TestStaticProvenBranchRunsClean(t *testing.T) {
	res := runSource(t, recordTypeSource+`fn open(x: Int) -> Account
{
  when is_positive(x) {
    Account(owner: "ada", balance: x)
  } else {
    Account(owner: "ada", balance: 1)
  }
}

fn main(out: PrintCapability) -> Int
{
  let a = open(3)
  let _ = out.print(a)
  a.balance
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v (a statically proven claim must not fail at runtime)", res.err)
	}
	if res.val != IntValue(3) {
		t.Errorf("value = %v, want 3", res.val)
	}
}

// TestUpdateRechecksChangedField: an update re-checks only the changed field's
// claim, and a violating update fails at run time.
func TestUpdateRechecksChangedField(t *testing.T) {
	res := runSource(t, recordTypeSource+`fn main(out: PrintCapability) -> Int
{
  let a = Account(owner: "ada", balance: 4)
  let b = { a | balance = 0 - 1 }
  b.balance
}
`, 1, Options{})
	if res.err == nil {
		t.Fatal("want E_RUNTIME for the violating update, got a value")
	}
	if !strings.Contains(res.err.Msg, "field claim violated: balance >= 0") {
		t.Errorf("message = %q", res.err.Msg)
	}

	clean := runSource(t, recordTypeSource+`fn main(out: PrintCapability) -> Int
{
  let a = Account(owner: "ada", balance: 4)
  let b = { a | owner = "grace" }
  let _ = out.print(b)
  b.balance
}
`, 1, Options{})
	if clean.err != nil {
		t.Fatalf("clean update: %v", clean.err)
	}
	if clean.val != IntValue(4) {
		t.Errorf("unchanged field value = %v, want 4", clean.val)
	}
}

// TestEnumDispatchPayloadBinding: enum dispatch matches the runtime case and
// binds the payload in the case body.
func TestEnumDispatchPayloadBinding(t *testing.T) {
	res := runSource(t, `enum State {
  guest
  authed(p: Int)
}

fn main(out: PrintCapability) -> Int
{
  let ev = State.authed(41)
  let _ = out.print(ev)
  dispatch ev on State {
    when guest {
      let _ = out.print("guest")
    }
    when authed(p) {
      let _ = out.print(p + 1)
    }
  }
  0
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if !strings.Contains(res.out, "State.authed(41)") {
		t.Errorf("output = %q, want the enum rendering", res.out)
	}
	if !strings.Contains(res.out, "42") {
		t.Errorf("output = %q, want the bound payload value", res.out)
	}
}

// TestTaintFieldIsStaticOnly: the runtime value of a taint field is untagged;
// taint is carried entirely by the static type (M8 zero-runtime-cost rule).
func TestTaintFieldIsStaticOnly(t *testing.T) {
	res := runSource(t, `type Session {
  user: String
  taint token: String
}

fn main(out: PrintCapability) -> String
{
  let s = Session(user: "ada", token: "secret")
  let _ = out.print(s.token)
  s.token
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if _, ok := res.val.(StringValue); !ok {
		t.Fatalf("tainted field value = %T (%v), want a plain StringValue", res.val, res.val)
	}
	if TypeName(res.val) != "String" {
		t.Errorf("runtime type = %s, want String (taint is static)", TypeName(res.val))
	}
}

// TestRecordUpdateSiblingClaimGuard pins Kimi #6 / Grok (M26): updating one
// field re-checks a sibling-dependent claim on an unchanged field and fails
// closed at run time instead of returning a silently-broken value.
func TestRecordUpdateSiblingClaimGuard(t *testing.T) {
	res := runSource(t, `type Bounded {
  low: Int
  high: Int where high >= low
}

fn main() -> Int {
  let original = Bounded(low: 0, high: 1)
  let broken = { original | low = 2 }
  0
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME for the broken sibling invariant")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want E_RUNTIME", res.err.Code)
	}
	if !strings.Contains(res.err.Msg, "high >= low") {
		t.Fatalf("message = %q, want the sibling claim named", res.err.Msg)
	}
}

// TestNegatedFieldClaimGuard pins Kimi #7 (M26): `!(n == 0)` is evaluated at run
// time, not silently skipped.
func TestNegatedFieldClaimGuard(t *testing.T) {
	res := runSource(t, `type NonZero {
  n: Int where !(n == 0)
}

fn main() -> Int {
  let bad = NonZero(n: 0)
  0
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME for the violated negated claim")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want E_RUNTIME", res.err.Code)
	}
	if !strings.Contains(res.err.Msg, "!(n == 0)") {
		t.Fatalf("message = %q, want the negated claim named", res.err.Msg)
	}
}
