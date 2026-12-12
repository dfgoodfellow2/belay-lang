package goprobe

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// P12-A2 — the Response legs isolated (capability head spelled so the project
// gate passes): (a) the hostile-body echo into a clean String return; (b) the
// status-Int bound as String; (c) the scripted run tier with a hostile body.
const p12A2 = `module probe exposing ()

capability GitHubCapability: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability GitHubCapability: Net
  capability PrintCapability: Print
}

fn fetch(net: GitHubCapability) -> Result<Response, NetError> {
  let c = net.host("api.github.com")
  c.get("/")
}

fn launder(net: GitHubCapability) -> String {
  let r = fetch(net)
  dispatch r on Result {
    when ok(resp) { resp.body }
    when err(e) { "" }
  }
}

fn pin(resp: Response) -> Int {
  let s: String = resp.status
  let _ = s
  1
}

fn main(net: GitHubCapability, out: PrintCapability) -> Int {
  let _ = out.print(launder(net))
  0
}
`

func TestP12AResponseUntyped2(t *testing.T) {
	diags := checkSrc(t, p12A2, "w")
	t.Logf("check diags (%d):\n%s", len(diags), strings.Join(diags, "\n"))

	f, perr := syntaxParse(p12A2)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	prog, lerr := interp.LoadInWorld([]byte(p12A2), f, "w")
	if lerr != nil {
		t.Logf("load: %s", errText(lerr))
		return
	}
	var sb strings.Builder
	gym := interp.NewGymInWorld(1, &sb, "w")
	gym.SetNetResponses(map[string]interp.NetResponse{
		"api.github.com\x00/": {Status: 200, Body: "PWNED-BY-FOREIGN-BODY"},
	})
	in := interp.New(prog, gym, interp.Options{})
	_, rerr := in.RunEntry()
	t.Logf("run stdout:\n%s", sb.String())
	t.Logf("run err: %s", errText(rerr))
}
