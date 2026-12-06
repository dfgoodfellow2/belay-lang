package check_test

// NET-1 layer (a) sub-step (iv): the host-scope structural case + the sealed
// NetHost rules.

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

const netWorld = `capability HttpNet: Net hosts ["api.github.com"]

world w {
  capability HttpNet: Net
}
`

func checkNet(t *testing.T, body string) []*belayerr.Err {
	t.Helper()
	src := "module app exposing ()\n\n" + netWorld + "\n" + body + "\n"
	p := check.LoadProjectInWorld([]check.Source{{Name: "app.belay", Src: []byte(src)}}, "w")
	return p.AllErrors()
}

func netErrOf(errs []*belayerr.Err, code belayerr.Code) *belayerr.Err {
	for _, e := range errs {
		if e.Code == code {
			return e
		}
	}
	return nil
}

// TestNetHostInScope: a declared host mints a NetHost and get/post type.
func TestNetHostInScope(t *testing.T) {
	errs := checkNet(t, `fn fetch(net: HttpNet) -> Result<Response, NetError>
{
  let c = net.host("api.github.com")
  let g = c.get("/users")
  let p = c.post("/users", 7)
  g
}`)
	if len(errs) != 0 {
		t.Fatalf("in-scope program is not check-green: %v", errs)
	}
}

// TestNetHostOutOfScope: a host outside the allow-list is refused, naming the
// declared hosts.
func TestNetHostOutOfScope(t *testing.T) {
	errs := checkNet(t, `fn fetch(net: HttpNet) -> Result<Response, NetError>
{
  let c = net.host("evil.example")
  c.get("/")
}`)
	e := netErrOf(errs, belayerr.EType)
	if e == nil {
		t.Fatalf("out-of-scope host was accepted; errors = %v", errs)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "api.github.com") {
		t.Fatalf("the refusal does not name the declared hosts:\n%s\nmsg: %s", joined, e.Msg)
	}
}

// TestNetHostTainted: a Tainted host is E_TAINT (a user-provided host can never
// choose the target).
func TestNetHostTainted(t *testing.T) {
	errs := checkNet(t, `fn fetch(net: HttpNet, h: Tainted<String>) -> Result<Response, NetError>
{
  let c = net.host(h)
  c.get("/")
}`)
	if netErrOf(errs, belayerr.ETaint) == nil {
		t.Fatalf("Tainted host was not E_TAINT; errors = %v", errs)
	}
}

// TestNetHostNotStorable: a NetHost stored in a record field or an enum payload
// is refused (request-scoped authority must not outlive the request).
func TestNetHostNotStorable(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"record", `type Holder { client: NetHost }`},
		{"enum", `enum Box { holds(c: NetHost) }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs := checkNet(t, tc.body)
			if netErrOf(errs, belayerr.EScope) == nil {
				t.Fatalf("storing a NetHost was accepted; errors = %v", errs)
			}
		})
	}
}

func TestNetResponseBodyJSON(t *testing.T) {
	body := `body Rec {
  n: Int
}

fn decode(net: HttpNet, r: Response) -> Result<Rec, NetError>
{
  r.body_json("Rec")
}`
	if errs := checkNet(t, body); len(errs) != 0 {
		t.Fatalf("body_json with a declared schema is not check-green: %v", errs)
	}
}

func TestNetResponseBodyJSONUnknownSchema(t *testing.T) {
	body := `body Rec {
  n: Int
}

fn decode(net: HttpNet, r: Response) -> Result<Rec, NetError>
{
  r.body_json("Nope")
}`
	errs := checkNet(t, body)
	e := netErrOf(errs, belayerr.EType)
	if e == nil {
		t.Fatalf("unknown schema was accepted; errors = %v", errs)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "Rec") && !strings.Contains(e.Msg, "Nope") {
		t.Fatalf("unknown-schema refusal does not name it:\nmsg=%s\nhints=%v", e.Msg, e.Hints)
	}
}
