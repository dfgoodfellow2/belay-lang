package goprobe

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/interp"
)

// P12-A — re-verify pass-11 P11-NET-6 at HEAD d6465c5: is the Response record
// still untyped in the checker? Three legs: the body echo (hostile foreign
// body into a clean String), the field pin (status: Int at run time bound as
// String), and the scripted run tier with a hostile body.
const p12A = `module probe exposing ()

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn fetch(net: HttpNet) -> Result<Response, NetError> {
  let c = net.host("api.github.com")
  c.get("/")
}

fn launder(net: HttpNet) -> String {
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

fn main(net: HttpNet, out: PrintCapability) -> Int {
  let _ = out.print(launder(net))
  0
}
`

func TestP12AResponseUntyped(t *testing.T) {
	diags := checkSrc(t, p12A, "w")
	t.Logf("check diags (%d):\n%s", len(diags), strings.Join(diags, "\n"))

	// Scripted run tier: a hostile 200 body; the ok arm echoes it.
	opts := checkOpts()
	project := loadProject(p12A, "w")
	_ = opts
	if errs := project.AllErrors(); len(errs) > 0 {
		t.Logf("check refused the program; run leg skipped")
		return
	}
	prog, lerr := interp.LoadInWorld([]byte(p12A), nil, "w")
	if lerr != nil {
		t.Fatalf("load: %v", errText(lerr))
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

// P12-F — the belay-net foreign, driven directly on the harness protocol.
// Legs: (a) the MaxInt64 cap regression (pass-11 P11-NET-1 fix, F1);
// (b) the widened forbidden() (F2: CGNAT/NAT64/6to4/fec0/0.0.0.0/8);
// (c) NEW: path-content handling — the URL is built as "https://" + host +
// path with no path validation (main.go:169). Probes: space, CRLF, "@userinfo",
// "://" scheme confusion. A path that changes the EFFECTIVE host while the
// allow-list matched the declared one is allow-list scope creep.
func buildNetForeign(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "belay-net")
	// (scrubbed: personal home path — the recipe's substituted form
	// ~/Projects/Personal/belay/cmd/belay-net is not shell-expanded by
	// exec.Command, so the repo-relative form is used instead; this
	// module's replace directive pins the repo root at ../../..)
	cmd := exec.Command("go", "build", "-o", bin, filepath.Join("..", "..", "..", "cmd", "belay-net"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("foreign build failed: %v: %s", err, out)
	}
	return bin
}

func callNet(t *testing.T, bin, host, path, method string, maxBytes int64) map[string]any {
	t.Helper()
	args := map[string]any{
		"op":                 ".request",
		"host":               host,
		"path":               path,
		"method":             method,
		"body":               "",
		"max_response_bytes": maxBytes,
		"connect_timeout_ms": 800,
		"total_timeout_ms":   1500,
	}
	raw, _ := json.Marshal(map[string]any{"op": "call", "fn": "go.net", "args": args})
	cmd := exec.Command(bin)
	cmd.Stdin = strings.NewReader(string(raw) + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return map[string]any{"exec-error": err.Error(), "stdout": string(out)}
	}
	var resp map[string]any
	if jerr := json.Unmarshal(out, &resp); jerr != nil {
		return map[string]any{"json-error": jerr.Error(), "stdout": string(out)}
	}
	return resp
}

func pretty(v any) string {
	b, _ := json.MarshalIndent(v, "", " ")
	return string(b)
}

func TestP12FNetForeign(t *testing.T) {
	bin := buildNetForeign(t)
	if bin == "" {
		return
	}

	cases := []struct {
		name string
		host string
		path string
		n    int64
	}{
		{"cap MaxInt64 (P11-NET-1 regression)", "example.com", "/", 9223372036854775807},
		{"cap 1<<40 (the new ceiling)", "example.com", "/", 1 << 40},
		{"cgnat 100.64.0.1 (F2)", "100.64.0.1", "/", 4096},
		{"zero8 0.1.2.3 (F2)", "0.1.2.3", "/", 4096},
		{"space in path", "example.com", "/a b", 4096},
		{"CRLF in path", "example.com", "/x\r\nX-Injected: y", 4096},
		{"userinfo @ in path", "example.com", "@evil.example/", 4096},
		{"scheme confusion in path", "example.com", "://evil.example/", 4096},
		{"absolute-url path", "example.com", "https://evil.example/", 4096},
		{"dotdot path", "example.com", "/../admin", 4096},
	}
	for _, c := range cases {
		got := callNet(t, bin, c.host, c.path, "GET", c.n)
		t.Logf("%-42s host=%-12s -> %s", c.name, c.host, pretty(got))
	}
}

// P12-G — the run door at HEAD with the REAL foreign mapped (P11-NET-5 fix
// verification): interp-level e2e through the harness, plus VerifyWorld.
func TestP12GRunDoorRealForeign(t *testing.T) {
	bin := buildNetForeign(t)
	if bin == "" {
		return
	}
	src := `module probe exposing ()

foreign trusted go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

capability HttpNet: Net hosts ["example.com"] max_response_bytes 65536 connect_timeout_ms 2000 total_timeout_ms 8000

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn main(net: HttpNet, out: PrintCapability) -> Int {
  let c = net.host("example.com")
  let r = c.get("/")
  let _ = out.print(r)
  0
}
`
	diags := checkSrc(t, src, "w")
	t.Logf("check diags (%d):\n%s", len(diags), strings.Join(diags, "\n"))
	f, perr := syntaxParse(src)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	prog, lerr := interp.LoadInWorld([]byte(src), f, "w")
	if lerr != nil {
		t.Fatalf("load: %v", errText(lerr))
	}
	var sb strings.Builder
	gym := interp.NewGymInWorld(1, &sb, "w")
	gym.SetForeignHarness(&interp.Harness{Binaries: map[string]string{"go.net": bin}, Timeout: 10 * time.Second})
	if verr := gym.VerifyWorld(prog); verr != nil {
		t.Logf("VerifyWorld: %s", errText(verr))
	} else {
		t.Logf("VerifyWorld: ok")
	}
	in := interp.New(prog, gym, interp.Options{})
	_, rerr := in.RunEntry()
	t.Logf("run stdout:\n%s", sb.String())
	t.Logf("run err: %s", errText(rerr))
}

var _ = fmt.Sprint
var _ = os.Getenv
