package interp

import (
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// NT-1: a decimal literal round-trips through the scaled-Int representation and
// renders as fixed point.
func TestDecimalLiteralRoundTrip(t *testing.T) {
	cases := []struct{ text, want string }{
		{"1.25", "1.25"},
		{"2.50", "2.50"},
		{"1.00", "1.00"},
		{"0.05", "0.05"},
		{"10.00", "10.00"},
		{"0.00", "0.00"},
	}
	for _, c := range cases {
		n, scale, ok := parseDecimalLiteral(c.text)
		if !ok {
			t.Fatalf("parseDecimalLiteral(%q) failed", c.text)
		}
		if got := renderDecimal(n, scale); got != c.want {
			t.Errorf("render(%q) = %q, want %q", c.text, got, c.want)
		}
	}
	// A negative scaled value (reachable by subtraction) renders with a sign.
	if got := renderDecimal(-125, 2); got != "-1.25" {
		t.Errorf("renderDecimal(-125,2) = %q, want -1.25", got)
	}
	if got := renderDecimal(-5, 2); got != "-0.05" {
		t.Errorf("renderDecimal(-5,2) = %q, want -0.05", got)
	}
}

// NT-1: to_scale rescales with half-up (away from zero) rounding.
func TestDecimalConvertHalfUp(t *testing.T) {
	if got := convertDecimal(DecimalValue{N: 125, Scale: 2}, 3); got != (DecimalValue{N: 1250, Scale: 3}) {
		t.Errorf("125@2 -> 3 = %+v, want 1250@3", got)
	}
	// 3.1250 -> 3.13 (half-up).
	if got := convertDecimal(DecimalValue{N: 31250, Scale: 4}, 2); got != (DecimalValue{N: 313, Scale: 2}) {
		t.Errorf("31250@4 -> 2 = %+v, want 313@2", got)
	}
	// -1.25 -> -1.3 (away from zero).
	if got := convertDecimal(DecimalValue{N: -125, Scale: 2}, 1); got != (DecimalValue{N: -13, Scale: 1}) {
		t.Errorf("-125@2 -> 1 = %+v, want -13@1", got)
	}
}

// NT-1: a Decimal event payload binds as the scaled Int (the existing Int wire
// shape); the declared type-level scale is applied to the bound integer.
func TestDecimalEventPayloadBinding(t *testing.T) {
	pt := &syntax.Type{
		Kind: syntax.TypeName,
		Name: "Decimal",
		Args: []*syntax.Type{{Kind: syntax.TypeLiteral, Lit: "2"}},
	}
	v, err := bindEventPayload(pt, int64(125), nil)
	if err != nil {
		t.Fatalf("bindEventPayload: %v", err)
	}
	dv, ok := v.(DecimalValue)
	if !ok {
		t.Fatalf("payload = %T, want DecimalValue", v)
	}
	if dv.N != 125 || dv.Scale != 2 {
		t.Fatalf("payload = %+v, want {N:125 Scale:2}", dv)
	}
	if got := renderDecimal(dv.N, dv.Scale); got != "1.25" {
		t.Fatalf("rendered payload = %q, want 1.25", got)
	}
}
