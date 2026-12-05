package interp

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// TF-4b: a Decimal body field captures a JSON number EXACTLY at its declared
// scale. This is the route-body surface (T-1).
func TestDecimalBodyCaptureExact(t *testing.T) {
	src := `module tfdecimal exposing ()
body Claim {
  name: Tainted<String>
  amount: Decimal<2>
}

route POST /claims public_write
  body Claim
  -> Decimal<2>
{
  body.amount
}
`
	prog := loadSource(t, src)
	in := New(prog, NewGym(1, io.Discard), Options{})
	body := &JSONValue{Kind: JSONObject, Object: []JSONMember{
		{Key: "name", Value: JSONValue{Kind: JSONString, Str: "ada"}},
		{Key: "amount", Value: JSONValue{Kind: JSONNumber, Num: "1250.50"}},
	}}
	v, err := in.RunRouteAuthJSON("POST", "/claims", nil, nil, body)
	if err != nil {
		t.Fatalf("route run: %v", err)
	}
	dv, ok := v.(DecimalValue)
	if !ok {
		t.Fatalf("result = %T, want DecimalValue", v)
	}
	if dv.N != 125050 || dv.Scale != 2 {
		t.Fatalf("captured = %+v, want {N:125050 Scale:2} (1250.50)", dv)
	}
}

// TF-4b: a number whose fractional digits do not fit the declared scale is
// refused (never truncated), naming the field path.
func TestDecimalBodyCaptureFractionRefused(t *testing.T) {
	src := `module tfdecimal exposing ()
body Claim {
  name: Tainted<String>
  amount: Decimal<2>
}

route POST /claims public_write
  body Claim
  -> Decimal<2>
{
  body.amount
}
`
	prog := loadSource(t, src)
	in := New(prog, NewGym(1, io.Discard), Options{})
	body := &JSONValue{Kind: JSONObject, Object: []JSONMember{
		{Key: "name", Value: JSONValue{Kind: JSONString, Str: "ada"}},
		{Key: "amount", Value: JSONValue{Kind: JSONNumber, Num: "1.005"}},
	}}
	_, err := in.RunRouteAuthJSON("POST", "/claims", nil, nil, body)
	if err == nil {
		t.Fatal("1.005 into Decimal<2> was accepted; want a fraction refusal")
	}
	joined := err.Msg + " " + strings.Join(err.Hints, " ")
	if !strings.Contains(joined, "amount") || !strings.Contains(joined, "does not fit") {
		t.Fatalf("refusal does not name the field/scale: %q", joined)
	}
}

// TF-4b: the foreign result-schema surface (`-> body Schema`) captures a
// Decimal field exactly through the schema-directed decoder, and refuses a
// fraction that does not fit.
func TestForeignSchemaDecimalCapture(t *testing.T) {
	bd := &syntax.BodyDecl{Name: "Claim", Fields: []syntax.FieldDecl{
		{Name: "amount", Type: &syntax.Type{Kind: syntax.TypeName, Name: "Decimal",
			Args: []*syntax.Type{{Kind: syntax.TypeLiteral, Lit: "2"}}}},
	}}
	bodies := map[string]*syntax.BodyDecl{"Claim": bd}

	raw := map[string]any{"amount": json.Number("1250.50")}
	row, err := unmarshalForeignSchemaBody(raw, bd, bodies)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if verr := validateForeignRow(row, bd, "", bodies, 1, 1, "go.claim"); verr != nil {
		t.Fatalf("shape belt: %v", verr)
	}
	dv, ok := row.Fields["amount"].(DecimalValue)
	if !ok || dv.N != 125050 || dv.Scale != 2 {
		t.Fatalf("foreign captured = %+v, want {N:125050 Scale:2}", row.Fields["amount"])
	}

	bad := map[string]any{"amount": json.Number("1.005")}
	if _, err := unmarshalForeignSchemaBody(bad, bd, bodies); err == nil || !strings.Contains(err.Error(), "does not fit") {
		t.Fatalf("fraction overflow = %v, want a `does not fit` refusal", err)
	}
}
