package check_test

import (
	"strings"
	"testing"
)

// R1 check-time: an event payload field's type must be a declared enum or a
// wire-bindable scalar. An undeclared name is refused, naming it.
func TestEventPayloadUndeclaredTypeRefused(t *testing.T) {
	res := checkSource(t, `
enum Msg {
  Judged(code: Ghost)
}

type St {
  n: Int
}

fn boot() -> St { St(n: 0) }

fn h(st: St, code: Ghost) -> Result<St, St> { Result.ok(st) }

runloop r
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state St
  init boot()
  pin "test.pin"
{
  when Msg.Judged(code) -> h(st, code)
}
`)
	found := false
	for _, e := range res.Errors {
		if strings.Contains(e.Msg, "Ghost") && strings.Contains(e.Msg, "not a declared enum") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want a payload-type refusal naming `Ghost`", res.Errors)
	}
}

// R1 check-time: a payload-carrying enum used as an event payload type is
// refused — nested enum payloads are a named future (nullary variants only).
func TestEventPayloadNestedEnumRefused(t *testing.T) {
	res := checkSource(t, `
enum Inner {
  Has(x: Int)
}

enum Msg {
  Judged(code: Inner)
}

type St {
  n: Int
}

fn boot() -> St { St(n: 0) }

fn h(st: St, code: Inner) -> Result<St, St> { Result.ok(st) }

runloop r
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state St
  init boot()
  pin "test.pin"
{
  when Msg.Judged(code) -> h(st, code)
}
`)
	found := false
	for _, e := range res.Errors {
		if strings.Contains(e.Msg, "nested enum payloads") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want a nested-enum-payload refusal", res.Errors)
	}
}
