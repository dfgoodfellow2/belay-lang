package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

func bodyHasCode(errs belayerr.List, code string) bool {
	for _, e := range errs {
		if string(e.Code) == code {
			return true
		}
	}
	return false
}

func bodyErrorsText(errs belayerr.List) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.Msg)
	}
	return out
}

func TestBodyDeclValidSchemaChecksGreen(t *testing.T) {
	res := checkSource(t, `body NewClaim {
  name: Tainted<String>
  value: Int
  ok: Bool
  tags: List<Tainted<String>>
  address: Address
}

body Address {
  street: Tainted<String>
}

role Admin

route POST /claims
  (p: Principal<Admin, Write>)
  body NewClaim
  -> Result<Int, LookupError>
{
  Result.ok(body.value)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
}

func TestBodyDeclCleanStringIsTaint(t *testing.T) {
	res := checkSource(t, `body Bad {
  name: String
  tags: List<String>
}

route POST /x public_write
  body Bad
  -> Int
{
  1
}
`)
	if !bodyHasCode(res.Errors, "E_TAINT") {
		t.Fatalf("errors = %v, want E_TAINT", res.Errors)
	}
	msg := strings.Join(bodyErrorsText(res.Errors), " ")
	if !strings.Contains(msg, "`name`") || !strings.Contains(msg, "`tags`") {
		t.Fatalf("messages = %q, want both clean string leaves named", msg)
	}
}

func TestBodyDeclNonRepresentableIsType(t *testing.T) {
	res := checkSource(t, `body Bad {
  cap: IdentityCapability
  who: Principal<Admin>
  nmap: Map<String, Tainted<String>>
}
`)
	if !bodyHasCode(res.Errors, "E_TYPE") {
		t.Fatalf("errors = %v, want E_TYPE", res.Errors)
	}
}

func TestBodyDeclRecursionRefused(t *testing.T) {
	res := checkSource(t, `body A {
  b: B
}

body B {
  a: A
}
`)
	if !bodyHasCode(res.Errors, "E_TYPE") {
		t.Fatalf("errors = %v, want E_TYPE", res.Errors)
	}
	msg := strings.Join(bodyErrorsText(res.Errors), " ")
	if !strings.Contains(msg, "recursive body schema") {
		t.Fatalf("messages = %q, want the recursion diagnostic", msg)
	}
}

func TestBodyDeclTaintFiresAtSink(t *testing.T) {
	res := checkSource(t, `body N {
  name: Tainted<String>
}

route GET /x public
  body N
  -> String
{
  body.name
}
`)
	if !bodyHasCode(res.Errors, "E_TAINT") {
		t.Fatalf("errors = %v, want E_TAINT at the clean return sink", res.Errors)
	}
}

func TestBodyRouteRequiresNominalBody(t *testing.T) {
	res := checkSource(t, `type Plain {
  name: String
}

route POST /x public_write
  body Plain
  -> Int
{
  1
}
`)
	if !bodyHasCode(res.Errors, "E_TYPE") {
		t.Fatalf("errors = %v, want E_TYPE for a plain type attached as a body", res.Errors)
	}
}

func TestBodyRouteParamNamedBodyRefused(t *testing.T) {
	res := checkSource(t, `role Admin

body N {
  v: Int
}

route POST /x
  (p: Principal<Admin, Write>, body: Int)
  body N
  -> Int
{
  body.v
}
`)
	if !bodyHasCode(res.Errors, "E_TYPE") {
		t.Fatalf("errors = %v, want E_TYPE for a parameter named body", res.Errors)
	}
}
