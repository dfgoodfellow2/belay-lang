package check_test

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestPrincipalRoleReaderTyped pins the checker half of the role reader:
// `p.role()` on a sealed Principal types as String, and the call is recorded in
// the summary like every built-in method call.
func TestPrincipalRoleReaderTyped(t *testing.T) {
	res := checkSource(t, `role Teacher

fn f(p: Principal<Teacher>) -> String
{
  p.role()
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("role reader should check clean, got %v", res.Errors)
	}
	fn, ok := res.Summary.Function("f")
	if !ok {
		t.Fatal("summary missing f")
	}
	if fn.Return.Text != "String" || fn.Return.Unknown {
		t.Fatalf("return = %#v, want String", fn.Return)
	}
	if len(fn.Calls) != 1 || fn.Calls[0].Callee != "p.role" {
		t.Fatalf("calls = %#v, want the recorded p.role", fn.Calls)
	}
}

// TestPrincipalRoleArityRefused pins the negative: `role` takes no arguments,
// so `p.role(x)` is the same E_TYPE the built-in methods raise.
func TestPrincipalRoleArityRefused(t *testing.T) {
	res := checkSource(t, `role Teacher

fn f(p: Principal<Teacher>) -> String
{
  p.role(1)
}
`)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("E_TYPE = %d, want 1: %v", len(errs), res.Errors)
	}
}

// TestPrincipalUnknownMethodRefused pins that the sealed value has exactly one
// verb: any other spelling is a type error, matching the interpreter's refusal.
func TestPrincipalUnknownMethodRefused(t *testing.T) {
	res := checkSource(t, `role Teacher

fn f(p: Principal<Teacher>) -> String
{
  p.forge()
}
`)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("E_TYPE = %d, want 1: %v", len(errs), res.Errors)
	}
}
