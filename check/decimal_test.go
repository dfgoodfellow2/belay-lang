package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// NT-1: a Decimal literal types at its smallest fitting scale and flows to a
// same-scale annotation cleanly; `*` composes scales and `to_scale` names the
// only conversion.
func TestDecimalRoundTripTypes(t *testing.T) {
	res := checkSource(t, `rounding half_up

fn total() -> Decimal<2>
{
  let a: Decimal<2> = 1.25
  let b: Decimal<2> = 2.50
  a + b
}

fn area() -> Decimal<4>
{
  let a: Decimal<2> = 1.25
  let b: Decimal<2> = 2.50
  a * b
}

fn widened() -> Decimal<3>
{
  let a: Decimal<2> = 1.25
  a.to_scale(3)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
}

// NT-1: mixing scales is E_TYPE and names the explicit conversion escape hatch.
func TestDecimalScaleMixingRefused(t *testing.T) {
	res := checkSource(t, `rounding half_up

fn bad() -> Decimal<2>
{
  let a: Decimal<2> = 1.25
  let b: Decimal<3> = 2.500
  a + b
}
`)
	var found *belayerr.Err
	for i := range res.Errors {
		if res.Errors[i].Code == belayerr.EType {
			found = res.Errors[i]
		}
	}
	if found == nil {
		t.Fatalf("errors = %v, want an E_TYPE for the scale mix", res.Errors)
	}
	if !strings.Contains(strings.Join(found.Hints, "\n"), "to_scale") {
		t.Fatalf("E_TYPE hints = %v, want the `to_scale` escape hatch", found.Hints)
	}
}

// NT-1: the rounding policy is declared ONCE; a second `rounding` line is a
// parse refusal. Mixing policies is unrepresentable, not a precedence puzzle.
func TestDecimalRoundingDeclaredOnce(t *testing.T) {
	src := []byte("module test exposing ()\nrounding half_up\nrounding half_even\n")
	_, err := syntax.Parse("test.belay", src)
	if err == nil {
		t.Fatal("two rounding declarations parsed, want an E_PARSE refusal")
	}
	if !strings.Contains(err.Error(), "declared once") {
		t.Fatalf("parse error = %v, want a `declared once` refusal", err)
	}
}
