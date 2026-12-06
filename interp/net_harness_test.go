package interp

// NET-2b-a: the interp net-to-harness path. A FAKE go.net foreign (built at test
// time, the foreign-demo precedent) proves the production wiring: the net
// capability synthesizes the call into the declared go.net surface. The
// scripted path (SetNetResponses) stays the deterministic default.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	netStubOnce sync.Once
	netStubBin  string
	netStubErr  error
)

const netStubMain = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func main() {
	in := bufio.NewReader(os.Stdin)
	line, _ := in.ReadBytes('\n')
	var req struct {
		Args map[string]json.RawMessage ` + "`json:\"args\"`" + `
	}
	_ = json.Unmarshal(line, &req)
	host := ""
	if raw, ok := req.Args["host"]; ok {
		_ = json.Unmarshal(raw, &host)
	}
	var res map[string]any
	switch {
	case strings.Contains(host, "timeout"):
		res = map[string]any{"refused": true, "reason": "transport: timeout"}
	case strings.Contains(host, "refuse"):
		res = map[string]any{"refused": true, "reason": "refused by fake"}
	default:
		res = map[string]any{"status": 200, "body": "{\"ok\":true}", "resolved": []string{"1.2.3.4"}}
	}
	out, _ := json.Marshal(map[string]any{"ok": true, "result": res})
	fmt.Println(string(out))
}
`

func netStub(t *testing.T) string {
	t.Helper()
	netStubOnce.Do(func() {
		dir, err := os.MkdirTemp("", "belay-net-stub-")
		if err != nil {
			netStubErr = err
			return
		}
		src := filepath.Join(dir, "main.go")
		if werr := os.WriteFile(src, []byte(netStubMain), 0o644); werr != nil {
			netStubErr = werr
			return
		}
		bin := filepath.Join(dir, "go-net-stub")
		cmd := exec.Command("go", "build", "-o", bin, src)
		if out, berr := cmd.CombinedOutput(); berr != nil {
			netStubErr = berr
			t.Logf("stub build: %s", out)
			return
		}
		netStubBin = bin
	})
	if netStubErr != nil {
		t.Fatalf("build fake go.net harness: %v", netStubErr)
	}
	return netStubBin
}

const netHarnessProgram = `module test exposing ()

foreign trusted go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

capability HttpNet: Net hosts ["api.github.com", "refuse.example", "timeout.example"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn fetch(net: HttpNet, out: PrintCapability, host: String) -> Int
{
  let c = net.host(host)
  let r = c.get("/x")
  let _ = out.print(r)
  0
}

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let _ = fetch(net, out, "api.github.com")
  let _ = fetch(net, out, "refuse.example")
  let _ = fetch(net, out, "timeout.example")
  0
}
`

func TestNetHarnessPath(t *testing.T) {
	bin := netStub(t)
	src := netHarnessProgram
	prog := loadInWorld(t, src, "w")
	var buf strings.Builder
	g := NewGym(1, &buf)
	g.SetForeignHarness(&Harness{
		Binaries: map[string]string{"go.net": bin},
		Timeout:  5_000_000_000, // 5s
	})
	in := New(prog, g, Options{})
	if _, err := in.RunEntry(); err != nil {
		t.Fatalf("run: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Result.ok(Response{status: 200") {
		t.Fatalf("harness round-trip missing: %q", out)
	}
	if !strings.Contains(out, "NetError.refused") {
		t.Fatalf("harness refusal missing: %q", out)
	}
	if !strings.Contains(out, "NetError.timeout") {
		t.Fatalf("harness timeout mapping missing: %q", out)
	}
}

// TestNetParityScriptedVsForeign pins the same request semantics through the two
// transports: a 200 is ok(Response) in both; a refusal is NetError.refused in
// both. TLS / the range check live in the foreign (the scripted transport has no
// network), so the parity is status/refusal semantics, not byte-identical bodies.
func TestNetParityScriptedVsForeign(t *testing.T) {
	// Scripted: 200 for the known path, refused for a miss.
	scriptedSrc := `module test exposing ()

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn go(net: HttpNet, out: PrintCapability, path: String) -> Int
{
  let c = net.host("api.github.com")
  let r = c.get(path)
  let _ = out.print(r)
  0
}

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let _ = go(net, out, "/x")
  let _ = go(net, out, "/missing")
  0
}
`
	var sb strings.Builder
	sg := NewGym(1, &sb)
	sg.SetNetResponses(map[string]NetResponse{netKey("api.github.com", "/x"): {Status: 200, Body: "B"}})
	sin := New(loadInWorld(t, scriptedSrc, "w"), sg, Options{})
	if _, err := sin.RunEntry(); err != nil {
		t.Fatalf("scripted run: %v", err)
	}
	scr := sb.String()
	if !strings.Contains(scr, "Result.ok(Response{status: 200") || !strings.Contains(scr, "NetError.refused") {
		t.Fatalf("scripted semantics = %q, want ok(200) + refused", scr)
	}

	// Foreign: 200 for the fake's default host, refused for refuse.example.
	bin := netStub(t)
	var fb strings.Builder
	fg := NewGym(1, &fb)
	fg.SetForeignHarness(&Harness{Binaries: map[string]string{"go.net": bin}, Timeout: 5_000_000_000})
	fin := New(loadInWorld(t, netHarnessProgram, "w"), fg, Options{})
	if _, err := fin.RunEntry(); err != nil {
		t.Fatalf("foreign run: %v", err)
	}
	for_ := fb.String()
	if !strings.Contains(for_, "Result.ok(Response{status: 200") || !strings.Contains(for_, "NetError.refused") {
		t.Fatalf("foreign semantics = %q, want ok(200) + refused", for_)
	}
}
