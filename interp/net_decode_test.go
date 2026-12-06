package interp

// NET-1c: the response decode through the schema binder, on the gym's
// pre-parsed tree path.

import (
	"strings"
	"testing"
)

const netDecodeBody = `body Rec {
  n: Int
  d: Decimal<2>
}`

func netDecodeProgram(mainBody string) string {
	return `module test exposing ()

capability HttpNet: Net hosts ["api.github.com"] ` + netCfg + `

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

` + netDecodeBody + `

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let c = net.host("api.github.com")
` + mainBody + `
  0
}
`
}

const decodeDispatch = `  let got = c.get("/x")
  dispatch got on Result {
    when ok(resp) {
      let dec = resp.body_json("Rec")
      dispatch dec on Result {
        when ok(rec) { let _ = out.print(rec) }
        when err(e) { let _ = out.print(e) }
      }
    }
    when err(e) { let _ = out.print(e) }
  }`

func num(s string) JSONValue { return JSONValue{Kind: JSONNumber, Num: s} }

func runNetDecode(t *testing.T, resp NetResponse) string {
	t.Helper()
	prog := loadInWorld(t, netDecodeProgram(decodeDispatch), "w")
	var buf strings.Builder
	g := NewGym(1, &buf)
	g.SetNetResponses(map[string]NetResponse{netKey("api.github.com", "/x"): resp})
	in := New(prog, g, Options{})
	if _, err := in.RunEntry(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return buf.String()
}

func TestNetDecodeExactDecimal(t *testing.T) {
	tree := &JSONValue{Kind: JSONObject, Object: []JSONMember{
		{Key: "n", Value: num("7")},
		{Key: "d", Value: num("3.14")},
	}}
	out := runNetDecode(t, NetResponse{Status: 200, Body: "ignored", JSON: tree})
	if !strings.Contains(out, "3.14") || !strings.Contains(out, "n: 7") {
		t.Fatalf("decode output = %q, want Rec{n:7, d:3.14}", out)
	}
}

func TestNetDecodeFractionOverflowRefused(t *testing.T) {
	// n is an Int; a fractional JSON number is a decode failure, not a truncate.
	tree := &JSONValue{Kind: JSONObject, Object: []JSONMember{
		{Key: "n", Value: num("3.14")},
		{Key: "d", Value: num("1.00")},
	}}
	out := runNetDecode(t, NetResponse{Status: 200, Body: "ignored", JSON: tree})
	if !strings.Contains(out, "NetError.refused") {
		t.Fatalf("fraction-overflow output = %q, want NetError.refused", out)
	}
}
