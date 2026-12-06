package interp

// NET-3: the belay/net pack flows run green on the scripted gym transport — the
// deterministic story that makes the OAuth exchange testable without the internet.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func netPackSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "packs", "belay", "net", "src", name))
	if err != nil {
		t.Fatalf("read pack source %s: %v", name, err)
	}
	return string(b)
}

func str(s string) JSONValue { return JSONValue{Kind: JSONString, Str: s} }

// reModule turns the pack module into a runnable test module and appends a main
// that drives the flow and returns an Int derived from the decoded record.
func reModule(t *testing.T, src, from, main string) string {
	t.Helper()
	head := "module " + from + " exposing ()"
	if !strings.Contains(src, head) {
		t.Fatalf("pack source has no %q header", head)
	}
	out := strings.Replace(src, head, "module test exposing ()", 1)
	return out + "\n" + main + "\n"
}

func TestNetPackJSONAPIRuns(t *testing.T) {
	main := `fn main(net: HttpNet) -> Int
{
  let r = parse_meal(net)
  dispatch r on Result {
    when ok(m) { m.calories }
    when err(e) { 0 }
  }
}`
	src := reModule(t, netPackSource(t, "json_api.belay"), "json_api", main)
	prog := loadInWorld(t, src, "local")
	tree := &JSONValue{Kind: JSONObject, Object: []JSONMember{
		{Key: "name", Value: str("Burrito")},
		{Key: "calories", Value: num("650")},
		{Key: "price", Value: num("3.14")},
	}}
	g := NewGym(1, nil)
	g.SetNetResponses(map[string]NetResponse{
		netKey("api.example.com", "/meal"): {Status: 200, JSON: tree},
	})
	v, err := New(prog, g, Options{}).RunEntry()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if n, ok := v.(IntValue); !ok || int64(n) != 650 {
		t.Fatalf("parse_meal = %v, want Int 650 (the decoded calories)", v)
	}
}

func TestNetPackOAuthExchangeRuns(t *testing.T) {
	main := `fn main(net: HttpNet) -> Int
{
  let r = exchange(net, "client-1", "s3cret", "the-code")
  dispatch r on Result {
    when ok(tok) { tok.expires_in }
    when err(e) { 0 }
  }
}`
	src := reModule(t, netPackSource(t, "oauth_exchange.belay"), "oauth_exchange", main)
	prog := loadInWorld(t, src, "local")
	tree := &JSONValue{Kind: JSONObject, Object: []JSONMember{
		{Key: "access_token", Value: str("AT")},
		{Key: "id_token", Value: str("IDT")},
		{Key: "token_type", Value: str("Bearer")},
		{Key: "expires_in", Value: num("3600")},
	}}
	g := NewGym(1, nil)
	g.SetNetResponses(map[string]NetResponse{
		netKey("oauth.example.com", "/token"): {Status: 200, JSON: tree},
	})
	v, err := New(prog, g, Options{}).RunEntry()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if n, ok := v.(IntValue); !ok || int64(n) != 3600 {
		t.Fatalf("exchange = %v, want Int 3600 (the decoded expires_in)", v)
	}
}
