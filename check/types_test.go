package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// fieldChecks flattens the runtime field-claim obligations in a check result.
func fieldChecks(res *check.Result) []check.FieldCheck {
	if res == nil || res.Summary == nil {
		return nil
	}
	var out []check.FieldCheck
	for _, fn := range res.Summary.Functions {
		out = append(out, fn.FieldChecks...)
	}
	return out
}

// resultErrorsWithCode returns a check result's diagnostics with the given
// stable code.
func resultErrorsWithCode(res *check.Result, code belayerr.Code) belayerr.List {
	return errorsWithCode(res.Errors, code)
}

// TestConstructionBranchProven is the M14a headline: a construction inside
// `when is_positive(x)` is statically verified from the branch assumption, so
// no runtime field check is recorded and the file checks clean.
func TestConstructionBranchProven(t *testing.T) {
	res := checkFixture(t, "types/branch_proven.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	if got := fieldChecks(res); len(got) != 0 {
		t.Fatalf("field checks = %v, want none (the branch assumption proves the claim)", got)
	}
	// M33: the work list agrees with the gate — no field-claim-guard
	// obligation remains for the showcase's branch-established construction.
	for _, o := range check.ObligationsForFile("branch_proven.belay", res) {
		if o.Kind == check.ObligationFieldGuard {
			t.Fatalf("branch-proven construction left a guard obligation: %#v", o)
		}
	}
}

// TestConstructionRuntimeCheckRecorded: the same claim outside a proving branch
// is an INFO-level required runtime check, not an error.
func TestConstructionRuntimeCheckRecorded(t *testing.T) {
	res := checkFixture(t, "types/runtime_check.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (an unprovable claim is a runtime check)", res.Errors)
	}
	checks := fieldChecks(res)
	if len(checks) != 1 {
		t.Fatalf("field checks = %v, want exactly one", checks)
	}
	c := checks[0]
	if c.Function != "open" || c.Construction != "Account" || c.Field != "balance" {
		t.Errorf("field check = %#v", c)
	}
	if c.Claim != "balance >= 0" {
		t.Errorf("claim text = %q, want %q", c.Claim, "balance >= 0")
	}
	if c.Line == 0 || c.Col == 0 {
		t.Errorf("field check position = %d:%d, want a real source position", c.Line, c.Col)
	}
}

// TestConstructionClaimViolated: when the context proves the negation of the
// claim, the construction is rejected statically as E_CLAIM.
func TestConstructionClaimViolated(t *testing.T) {
	res := checkSource(t, `type Account {
  balance: Int where balance >= 0
}

fn bad(x: Int) -> Account
{
  when is_negative(x) {
    Account(balance: x)
  } else {
    Account(balance: 0)
  }
}
`)
	errs := resultErrorsWithCode(res, belayerr.EClaim)
	if len(errs) != 1 {
		t.Fatalf("E_CLAIM errors = %v, want exactly one (all: %v)", errs, res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "Account.balance") || !strings.Contains(errs[0].Msg, "balance >= 0") {
		t.Errorf("message = %q", errs[0].Msg)
	}
	if got := fieldChecks(res); len(got) != 0 {
		t.Errorf("field checks = %v; a proven contradiction is an error, not a runtime check", got)
	}
}

// TestFieldClaimPropagation: a proven field invariant travels with the value
// through field access, so `a.balance + d` is proven non-negative under
// `is_positive(d)`.
func TestFieldClaimPropagation(t *testing.T) {
	res := checkSource(t, `type Account {
  balance: Int where balance >= 0
}

fn rewrap(a: Account) -> Account
{
  Account(balance: a.balance)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	// The invariant on `a.balance` is attached at the read, so the new
	// construction's claim is PROVEN without a runtime check. (M22: adding to
	// an unbounded field would instead be overflow-possible and record a
	// FieldCheck — see TestFieldClaimOverflowRefusal.)
	if got := fieldChecks(res); len(got) != 0 {
		t.Fatalf("field checks = %v, want none (the invariant propagates through a.balance)", got)
	}
}

// TestTaintFieldFlow: reading a `taint` field yields Tainted<String>, so it is
// E_TAINT at a validated sink.
func TestTaintFieldFlow(t *testing.T) {
	res := checkFixture(t, "types/taint_field.belay")
	errs := resultErrorsWithCode(res, belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("E_TAINT errors = %v, want exactly one (all: %v)", errs, res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "Tainted<String>") || !strings.Contains(errs[0].Msg, "Validated<Sql>") {
		t.Errorf("message = %q", errs[0].Msg)
	}
}

// TestEnumDispatchPayloadBinding: an enum-typed dispatch needs no partition
// law, and the payload binding is in scope with its declared type.
func TestEnumDispatchPayloadBinding(t *testing.T) {
	res := checkSource(t, `type Credential {
  id: Int
}

enum SessionState {
  guest
  authed(p: Credential)
}

fn record(p: Credential) -> Int
{
  0
}

fn describe(s: SessionState) -> Int
{
  dispatch s on SessionState {
    when guest {
      0
    }
    when authed(p) {
      record(p)
    }
  }
  0
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (payload `p` must be bound as Credential)", res.Errors)
	}
}

// TestEnumDispatchCaseSetMismatch: a missing enum case is E_DISPATCH naming it.
func TestEnumDispatchCaseSetMismatch(t *testing.T) {
	res := checkFixture(t, "types/enum_mismatch.belay")
	errs := resultErrorsWithCode(res, belayerr.EDispatch)
	if len(errs) != 1 {
		t.Fatalf("E_DISPATCH errors = %v, want exactly one", errs)
	}
	joined := strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "missing case(s): locked") {
		t.Errorf("hints missing the uncovered case:\n%s", joined)
	}
}

// TestEnumConstruction: `SessionState.authed(p)` is memberwise case
// construction; the payload is type-checked.
func TestEnumConstruction(t *testing.T) {
	clean := checkSource(t, `type Credential {
  id: Int
}

enum SessionState {
  guest
  authed(p: Credential)
}

fn login(p: Credential) -> SessionState
{
  SessionState.authed(p)
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("clean enum construction errors = %v", clean.Errors)
	}
	bad := checkSource(t, `type Credential {
  id: Int
}

enum SessionState {
  guest
  authed(p: Credential)
}

fn login(n: Int) -> SessionState
{
  SessionState.authed(n)
}
`)
	if errs := resultErrorsWithCode(bad, belayerr.EType); len(errs) != 1 {
		t.Fatalf("payload E_TYPE = %v, want exactly one (all: %v)", errs, bad.Errors)
	}
}

// TestConstructionFieldShapeErrors: missing, unknown, and duplicate fields are
// E_TYPE naming the shape problem.
func TestConstructionFieldShapeErrors(t *testing.T) {
	res := checkSource(t, `type Point {
  x: Int
  y: Int
}

fn bad() -> Point
{
  Point(x: 1, z: 2, x: 3)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) != 3 {
		t.Fatalf("E_TYPE errors = %v, want 3 (unknown z, duplicate x, missing y): %v", errs, res.Errors)
	}
	joined := ""
	for _, e := range errs {
		joined += e.Msg + "\n"
	}
	for _, want := range []string{"unknown field `z`", "more than once", "missing field `y`"} {
		if !strings.Contains(joined, want) {
			t.Errorf("errors missing %q:\n%s", want, joined)
		}
	}
}

// TestTypeNameCollision: two type declarations may not share a name.
func TestTypeNameCollision(t *testing.T) {
	res := checkSource(t, `type Account {
  balance: Int
}

type Account {
  owner: String
}
`)
	if errs := resultErrorsWithCode(res, belayerr.ECollision); len(errs) != 1 {
		t.Fatalf("E_COLLISION errors = %v, want exactly one (all: %v)", errs, res.Errors)
	}
}

// TestEnumDispatchLabelMustNameEnum: the pinned M14b rule. An enum-typed
// subject requires the enum name as the dispatch label.
func TestEnumDispatchLabelMustNameEnum(t *testing.T) {
	res := checkSource(t, `type Credential {
  id: Int
}

enum SessionState {
  guest
  authed(p: Credential)
}

fn f(s: SessionState) -> Int
{
  dispatch s on account {
    when guest {
      0
    }
    when authed(p) {
      1
    }
  }
  0
}
`)
	errs := resultErrorsWithCode(res, belayerr.EDispatch)
	if len(errs) != 1 {
		t.Fatalf("E_DISPATCH errors = %v, want exactly one (all: %v)", errs, res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "requires the enum name as the label") {
		t.Errorf("message = %q", errs[0].Msg)
	}
}

// TestRecordUpdateRechecksOnlyChangedFields: an update's changed field is
// decided; an unchanged field's claim is not re-decided (the value was already
// checked when it was constructed).
func TestRecordUpdateRechecksOnlyChangedFields(t *testing.T) {
	clean := checkSource(t, `type Account {
  owner: String
  balance: Int where balance >= 0
}

fn rename(a: Account) -> Account
{
  { a | owner = "grace" }
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("rename update errors = %v, want none", clean.Errors)
	}
	if got := fieldChecks(clean); len(got) != 0 {
		t.Errorf("field checks = %v, want none for an unchanged claim", got)
	}

	unprovable := checkSource(t, `type Account {
  owner: String
  balance: Int where balance >= 0
}

fn deposit(a: Account, d: Int) -> Account
{
  { a | balance = a.balance + d }
}
`)
	if len(unprovable.Errors) != 0 {
		t.Fatalf("deposit errors = %v, want none (a runtime check is recorded)", unprovable.Errors)
	}
	checks := fieldChecks(unprovable)
	if len(checks) != 1 || checks[0].Field != "balance" {
		t.Fatalf("field checks = %v, want one for the changed balance field", checks)
	}

	violated := checkSource(t, `type Account {
  owner: String
  balance: Int where balance >= 0
}

fn bad(a: Account, x: Int) -> Account
{
  when is_negative(x) {
    { a | balance = x }
  } else {
    a
  }
}
`)
	if errs := resultErrorsWithCode(violated, belayerr.EClaim); len(errs) != 1 {
		t.Fatalf("E_CLAIM errors = %v, want exactly one (all: %v)", errs, violated.Errors)
	}
}

// TestConstructionGuardHintTeachesProvingContext pins the M31 teaching hint:
// when a construction-site field claim records a runtime guard, the INFO record
// names the two static doors (a `when` branch and the caller's `requires`).
// The fixture has no `requires`, so the guard remains the honest fallback
// (M33 discharges it only when the caller's context actually establishes it).
func TestConstructionGuardHintTeachesProvingContext(t *testing.T) {
	res := checkFixture(t, "types/runtime_check.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (the claim is a runtime guard, not an error)", res.Errors)
	}
	checks := fieldChecks(res)
	if len(checks) != 1 {
		t.Fatalf("field checks = %v, want exactly one", checks)
	}
	joined := checks[0].Hint
	for _, want := range []string{"runtime guard", "`when` branch", "`requires`"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hint missing %q: %q", want, joined)
		}
	}
}

// TestConstructionCallerRequiresDischargesFieldClaim is M33's headline: the
// caller-guaranteed precondition `smt.ge(deposit, 0)` proves `balance >= 0` at
// the construction site, so no runtime guard is recorded and the work list has
// no field-claim-guard item.
func TestConstructionCallerRequiresDischargesFieldClaim(t *testing.T) {
	res := checkFixture(t, "types/open_account.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	if got := fieldChecks(res); len(got) != 0 {
		t.Fatalf("field checks = %v, want none (the caller's requires proves the claim)", got)
	}
	for _, o := range check.ObligationsForFile("open_account.belay", res) {
		if o.Kind == check.ObligationFieldGuard {
			t.Fatalf("discharged construction left a guard obligation: %#v", o)
		}
	}
}

// TestConstructionNonImplyingRequiresKeepsGuard pins the boundary: a
// precondition that does not establish the field claim changes nothing. The
// runtime guard (and its hint) remains exactly as before M33.
func TestConstructionNonImplyingRequiresKeepsGuard(t *testing.T) {
	res := checkSource(t, `type Deposit {
  balance: Int where balance >= 10
}

fn open(deposit: Int) -> Deposit
  requires is_positive(deposit)
{
  Deposit(balance: deposit)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (unprovable is a runtime guard)", res.Errors)
	}
	checks := fieldChecks(res)
	if len(checks) != 1 {
		t.Fatalf("field checks = %v, want exactly one", checks)
	}
	if checks[0].Claim != "balance >= 10" {
		t.Errorf("claim = %q", checks[0].Claim)
	}
	if checks[0].Hint == "" {
		t.Error("guard lost its proving-context hint")
	}
}
