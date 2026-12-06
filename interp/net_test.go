package interp

// NET-1b-ii-b: the scripted gym transport.

import (
	"strings"
	"testing"
)

func netProgram(cfg string, call string) string {
	return `module test exposing ()

capability HttpNet: Net hosts ["api.github.com"] ` + cfg + `

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let c = net.host("api.github.com")
  let r = ` + call + `
  let _ = out.print(r)
  0
}
`
}

const netCfg = `max_response_bytes 32 connect_timeout_ms 100 total_timeout_ms 200`

func runNet(t *testing.T, src string, responses map[string]NetResponse) string {
	t.Helper()
	prog := loadInWorld(t, src, "w")
	var buf strings.Builder
	g := NewGym(1, &buf)
	g.SetNetResponses(responses)
	in := New(prog, g, Options{})
	if _, err := in.RunEntry(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return buf.String()
}

func TestNetScriptedRoundTrip(t *testing.T) {
	out := runNet(t, netProgram(netCfg, `c.get("/users")`),
		map[string]NetResponse{netKey("api.github.com", "/users"): {Status: 200, Body: `{"ok":true}`}})
	if !strings.Contains(out, "Result.ok(Response{status: 200") {
		t.Fatalf("round-trip output = %q, want Result.ok(Response)", out)
	}
}

func TestNetScriptedMissFailClosed(t *testing.T) {
	out := runNet(t, netProgram(netCfg, `c.get("/nope")`), map[string]NetResponse{})
	if !strings.Contains(out, "NetError.refused") {
		t.Fatalf("miss output = %q, want NetError.refused", out)
	}
}

func TestNetCapRefusal(t *testing.T) {
	big := strings.Repeat("x", 40) // > max_response_bytes 32
	out := runNet(t, netProgram(netCfg, `c.get("/big")`),
		map[string]NetResponse{netKey("api.github.com", "/big"): {Status: 200, Body: big}})
	if !strings.Contains(out, "NetError.refused") {
		t.Fatalf("over-cap output = %q, want NetError.refused", out)
	}
}

func TestNetTimeoutRefusal(t *testing.T) {
	out := runNet(t, netProgram(netCfg, `c.get("/slow")`),
		map[string]NetResponse{netKey("api.github.com", "/slow"): {Status: 200, Body: "ok", DelayMS: 500}})
	if !strings.Contains(out, "NetError.timeout") {
		t.Fatalf("slow output = %q, want NetError.timeout", out)
	}
}

func TestNetStatusMapping(t *testing.T) {
	out := runNet(t, netProgram(netCfg, `c.get("/missing")`),
		map[string]NetResponse{netKey("api.github.com", "/missing"): {Status: 404, Body: "no"}})
	if !strings.Contains(out, "NetError.status") {
		t.Fatalf("non-2xx output = %q, want NetError.status", out)
	}
}

// F-F/NET-5: the net capability family's method table has `host` so VerifyWorld
// passes at the run door.
func TestCapabilityMethodsNet(t *testing.T) {
	methods := capabilityMethods("net")
	found := false
	for _, m := range methods {
		if m == "host" {
			found = true
		}
	}
	if !found {
		t.Fatalf("capabilityMethods(net) = %v, want it to include host", methods)
	}
}
