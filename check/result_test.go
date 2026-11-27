package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestResultSignatureTypedError pins M16's reviewed-error-type rule: the error
// half of `Result<T, E>` must name a declared enum (or a union of them), the
// success half is free, and the whole successfully type-checks end to end with
// expected-type-directed construction inside `when` branches.
func TestResultSignatureTypedError(t *testing.T) {
	ok := checkSource(t, `enum LoginError {
  denied
  expired
}

type Report {
  title: String
}

fn load(ok: Bool) -> Result<Report, LoginError>
{
  let r = Report(title: "q3")
  when ok {
    Result.ok(r)
  } else {
    Result.err(LoginError.denied)
  }
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("typed Result signature: %v", ok.Errors)
	}

	undeclared := checkSource(t, `fn load() -> Result<Int, MissingError>
{
  Result.ok(1)
}
`)
	if !hasCode(undeclared.Errors, belayerr.EResult) {
		t.Fatalf("undeclared error type errors = %v, want E_RESULT", undeclared.Errors)
	}
	if !hasHint(undeclared.Errors[0], "the error type is part of the reviewed signature: name every failure mode") {
		t.Fatalf("hints = %v, want the reviewed-signature hint", undeclared.Errors[0].Hints)
	}

	notEnum := checkSource(t, `type LoginError {
  code: Int
}

fn load() -> Result<Int, LoginError>
{
  Result.ok(1)
}
`)
	if !hasCode(notEnum.Errors, belayerr.EResult) {
		t.Fatalf("non-enum error type errors = %v, want E_RESULT", notEnum.Errors)
	}

	arity := checkSource(t, `fn load() -> Result<Int>
{
  Result.ok(1)
}
`)
	if !hasCode(arity.Errors, belayerr.EResult) {
		t.Fatalf("Result arity errors = %v, want E_RESULT", arity.Errors)
	}
}

// TestResultConstructionExpectedType pins the M15-collection-parallel rule:
// a parameterized enum construction is expected-type-directed with NO
// inference. An annotated binding is clean; a bare `Result.ok(x)` is E_TYPE
// with the annotate hint; a payload of the wrong type is E_TYPE.
func TestResultConstructionExpectedType(t *testing.T) {
	ok := checkSource(t, `fn f() -> Int
{
  let r: Result<Int, LookupError> = Result.ok(1)
  let _ = r
  0
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("annotated Result: %v", ok.Errors)
	}

	bare := checkSource(t, `fn f() -> Int
{
  let r = Result.ok(1)
  let _ = r
  0
}
`)
	if !hasCode(bare.Errors, belayerr.EType) {
		t.Fatalf("bare Result.ok errors = %v, want E_TYPE", bare.Errors)
	}
	if !hasHint(bare.Errors[0], "parameterized enum construction requires a type — annotate the binding") {
		t.Fatalf("hints = %v, want the annotate hint", bare.Errors[0].Hints)
	}

	payload := checkSource(t, `fn f() -> Int
{
  let r: Result<Int, LookupError> = Result.ok("x")
  let _ = r
  0
}
`)
	if !hasCode(payload.Errors, belayerr.EType) {
		t.Fatalf("wrong ok payload errors = %v, want E_TYPE", payload.Errors)
	}

	reason := checkSource(t, `fn f() -> Int
{
  let r: Result<Int, LookupError> = Result.err(3)
  let _ = r
  0
}
`)
	if !hasCode(reason.Errors, belayerr.EType) {
		t.Fatalf("wrong err reason errors = %v, want E_TYPE", reason.Errors)
	}
}

// TestResultDispatchPayloadBinding pins the one handling idiom: enum dispatch
// over a Result substitutes the subject's type arguments into each bound
// payload, so `when ok(v)` binds v: Report and `when err(e)` binds e:
// LoginError. A payload used at the wrong type is E_TYPE.
func TestResultDispatchPayloadBinding(t *testing.T) {
	ok := checkSource(t, `enum LoginError {
  denied
}

type Report {
  title: String
}

fn handle(r: Result<Report, LoginError>) -> Int
{
  dispatch r on Result {
    when ok(v) {
      let t: String = v.title
      let _ = t
    }
    when err(e) {
      let x: LoginError = e
      let _ = x
    }
  }
  0
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("Result dispatch: %v", ok.Errors)
	}

	wrong := checkSource(t, `enum LoginError {
  denied
}

type Report {
  title: String
}

fn handle(r: Result<Report, LoginError>) -> Int
{
  dispatch r on Result {
    when ok(v) {
      let n: Int = v
      let _ = n
    }
    when err(e) {
      let _ = e
    }
  }
  0
}
`)
	if !hasCode(wrong.Errors, belayerr.EType) {
		t.Fatalf("Report payload into Int errors = %v, want E_TYPE", wrong.Errors)
	}

	wrongLabel := checkSource(t, `enum LoginError {
  denied
}

fn handle(r: Result<Int, LoginError>) -> Int
{
  dispatch r on auth {
    when ok(v) {
      let _ = v
    }
    when err(e) {
      let _ = e
    }
  }
  0
}
`)
	if !hasCode(wrongLabel.Errors, belayerr.EDispatch) {
		t.Fatalf("wrong dispatch label errors = %v, want E_DISPATCH", wrongLabel.Errors)
	}
}

// TestResultUserRaisedError pins `Result.err(LoginError.denied)`: a nullary
// enum case is a value (M16 adds the dotted-case form), and an undeclared case
// is still a construction error.
func TestResultUserRaisedError(t *testing.T) {
	ok := checkSource(t, `enum LoginError {
  denied
  expired
}

fn fail() -> Result<Int, LoginError>
{
  Result.err(LoginError.denied)
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("user-raised err: %v", ok.Errors)
	}

	unknown := checkSource(t, `enum LoginError {
  denied
}

fn fail() -> Result<Int, LoginError>
{
  Result.err(LoginError.locked)
}
`)
	if !hasCode(unknown.Errors, belayerr.EType) {
		t.Fatalf("unknown case errors = %v, want E_TYPE", unknown.Errors)
	}
	if len(unknown.Errors) == 0 || !strings.Contains(unknown.Errors[0].Msg, "unknown case `locked`") {
		t.Fatalf("message = %v, want the unknown-case diagnostic", unknown.Errors)
	}
}

// TestReservedBaseType pins M16's Base name reservation: `Result` and
// `LookupError` ship with the language, so a user declaration that reuses one
// is E_COLLISION rather than a silent shadow.
func TestReservedBaseType(t *testing.T) {
	enumReserved := checkSource(t, `enum Result {
  ok
  err
}
`)
	if !hasCode(enumReserved.Errors, belayerr.ECollision) {
		t.Fatalf("enum Result errors = %v, want E_COLLISION", enumReserved.Errors)
	}
	if !hasHint(enumReserved.Errors[0], "Base types, interfaces, capabilities, and worlds ship with the language and may not be redefined") {
		t.Fatalf("hints = %v, want the Base reservation hint", enumReserved.Errors[0].Hints)
	}

	typeReserved := checkSource(t, `type LookupError {
  code: Int
}
`)
	if !hasCode(typeReserved.Errors, belayerr.ECollision) {
		t.Fatalf("type LookupError errors = %v, want E_COLLISION", typeReserved.Errors)
	}
}
