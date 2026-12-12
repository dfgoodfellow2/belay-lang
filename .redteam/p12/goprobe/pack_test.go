package goprobe

import (
	"strings"
	"testing"
)

// P12-K — the shipped NET-3 pack template composed the normal way: a route
// (or fn) that passes its net capability into the pack's `exchange` helper.
// The pack file itself is single-fn and check-green; composition is the
// intended use. Does the project gate refuse it?
const p12K = `module probe exposing ()

capability HttpNet: Net hosts ["oauth.example.com"] max_response_bytes 65536 connect_timeout_ms 2000 total_timeout_ms 8000

world local {
  capability HttpNet: Net
}

body TokenRequest {
  grant_type: Tainted<String>
  code: Tainted<String>
  client_id: Tainted<String>
  client_secret: Tainted<String>
}

body TokenResponse {
  access_token: Tainted<String>
  id_token: Tainted<String>
  token_type: Tainted<String>
  expires_in: Int
}

fn exchange(net: HttpNet, client_id: Tainted<String>, client_secret: Tainted<String>, code: Tainted<String>) -> Result<TokenResponse, NetError>
{
  let request = TokenRequest(grant_type: "authorization_code", code: code, client_id: client_id, client_secret: client_secret)
  let c = net.host("oauth.example.com")
  let got = c.post("/token", request)
  dispatch got on Result {
    when ok(resp) { resp.body_json("TokenResponse") }
    when err(e) { Result.err(e) }
  }
}

route POST /oauth public_write (net: HttpNet) -> Result<TokenResponse, NetError>
{
  exchange(net, "cid", "secret", "code")
}
`

func TestP12KPackComposition(t *testing.T) {
	diags := checkSrc(t, p12K, "local")
	t.Logf("check diags (%d):\n%s", len(diags), strings.Join(diags, "\n"))
}
