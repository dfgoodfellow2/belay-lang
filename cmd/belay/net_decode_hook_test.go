package main

// NET-1c: the adapter-hook decode path. The interp core parses no text; this
// cmd/belay-level test installs the adapter's JSON decoder as the hook (exactly
// as serve does) and proves the response decode flows through the schema binder.

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
)

const netDecodeHookProgram = `module test exposing ()

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

body Rec {
  n: Int
  d: Decimal<2>
}

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let c = net.host("api.github.com")
  let got = c.get("/x")
  dispatch got on Result {
    when ok(resp) {
      let dec = resp.body_json("Rec")
      dispatch dec on Result {
        when ok(rec) { let _ = out.print(rec) }
        when err(e) { let _ = out.print(e) }
      }
    }
    when err(e) { let _ = out.print(e) }
  }
  0
}
`

func TestNetDecodeAdapterHookPath(t *testing.T) {
	src := []byte(netDecodeHookProgram)
	sources := []check.Source{{Name: "test.belay", Src: src}}
	if errs := check.LoadProjectInWorld(sources, "w").AllErrors(); len(errs) != 0 {
		t.Fatalf("program is not check-green: %v", errs)
	}
	cp := construct.Construct([]construct.Source{{Name: "test.belay", Src: src}}, "w")
	prog, err := interp.LoadProgram(cp)
	if err != nil {
		t.Fatalf("load program: %v", err)
	}

	var buf strings.Builder
	g := interp.NewGym(1, &buf)
	// No pre-parsed tree: the hook must parse the body text.
	g.SetNetResponses(map[string]interp.NetResponse{
		"api.github.com\x00/x": {Status: 200, Body: `{"n":7,"d":3.14}`},
	})
	in := interp.New(prog, g, interp.Options{})
	in.SetJSONDecoder(func(text string) (interp.JSONValue, bool) {
		v, derr := decodeJSONBodyBytes([]byte(text))
		if derr != nil {
			return interp.JSONValue{}, false
		}
		return v, true
	})
	if _, rerr := in.RunEntry(); rerr != nil {
		t.Fatalf("run: %v", rerr)
	}
	out := buf.String()
	if !strings.Contains(out, "3.14") || !strings.Contains(out, "n: 7") {
		t.Fatalf("hook-path decode = %q, want Rec{n:7, d:3.14}", out)
	}
}
