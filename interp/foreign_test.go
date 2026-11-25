package interp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belay-lang/belay/syntax"
)

var (
	demoBinaryOnce sync.Once
	demoBinaryPath string
	demoBinaryErr  error
)

// foreignDemoBinary builds cmd/foreign-demo once per test process and returns
// its path. Building at test time keeps the fixture honest: the binary the
// harness spawns is the source in this repository, not a checked-in blob.
func foreignDemoBinary(t *testing.T) string {
	t.Helper()
	demoBinaryOnce.Do(func() {
		root, err := testRepoRoot()
		if err != nil {
			demoBinaryErr = err
			return
		}
		dir, err := os.MkdirTemp("", "belay-foreign-demo-")
		if err != nil {
			demoBinaryErr = err
			return
		}
		out := filepath.Join(dir, "foreign-demo")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/foreign-demo")
		cmd.Dir = root
		if build, err := cmd.CombinedOutput(); err != nil {
			demoBinaryErr = err
			t.Logf("go build output: %s", build)
			return
		}
		demoBinaryPath = out
	})
	if demoBinaryErr != nil {
		t.Fatalf("build foreign demo: %v", demoBinaryErr)
	}
	return demoBinaryPath
}

// testRepoRoot walks up from the test's working directory to the module root.
func testRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", os.ErrNotExist
		}
		dir = parent
	}
}

func stringParam(name string) []syntax.Param {
	return []syntax.Param{{Name: name, Type: &syntax.Type{Kind: syntax.TypeName, Name: "String"}}}
}

// TestForeignProtocolRoundTrip proves the request/response protocol carries
// scalars, arguments, and an object result into runtime values.
func TestForeignProtocolRoundTrip(t *testing.T) {
	bin := foreignDemoBinary(t)
	h := &Harness{Binaries: map[string]string{"ping": bin, "read_file": bin}, Timeout: 5 * time.Second}

	v, err := h.Call(&syntax.ForeignDecl{Name: "ping"}, nil, 1, 1)
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if v != BoolValue(true) {
		t.Fatalf("ping = %s, want true", Render(v))
	}

	// read_file takes one string argument and answers with a string, or an
	// ok:false error that the harness turns into E_FOREIGN.
	decl := &syntax.ForeignDecl{Name: "read_file", Params: stringParam("path")}
	_, err = h.Call(decl, []Value{StringValue("missing.txt")}, 2, 3)
	if err == nil {
		t.Fatal("read_file of a missing file should fail")
	}
	if !strings.Contains(err.Msg, "no such file") {
		t.Fatalf("message = %q, want a missing-file error", err.Msg)
	}
	if err.Line != 2 || err.Col != 3 {
		t.Fatalf("position = %d:%d, want 2:3", err.Line, err.Col)
	}
}

// TestForeignMarshalLimits documents the seam's data boundary: capabilities
// are powers, not data, and never cross.
func TestForeignMarshalLimits(t *testing.T) {
	bin := foreignDemoBinary(t)
	h := &Harness{Binaries: map[string]string{"ping": bin}}
	decl := &syntax.ForeignDecl{Name: "ping", Params: stringParam("cap")}
	_, err := h.Call(decl, []Value{CapValue{}}, 1, 1)
	if err == nil {
		t.Fatal("a capability argument should not cross the seam")
	}
	if !strings.Contains(err.Msg, "cannot cross the seam") {
		t.Fatalf("message = %q", err.Msg)
	}
}

// TestForeignMarshalValueRoundTrip checks scalars, lists, and objects survive
// the JSON boundary, and that objects arrive as Rows so field reads work.
func TestForeignMarshalValueRoundTrip(t *testing.T) {
	original := &RowValue{Fields: map[string]Value{
		"id":    IntValue(3),
		"name":  StringValue("meal"),
		"ok":    BoolValue(true),
		"tags":  ListValue{StringValue("a"), StringValue("b")},
		"empty": UnitValue{},
	}}
	raw, err := marshalForeignValue(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	decoded, err := decodeForeignJSON(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	back, err := unmarshalForeignValue(decoded)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := `Row{empty: (), id: 3, name: "meal", ok: true, tags: ["a", "b"]}`
	if got := Render(back); got != want {
		t.Fatalf("round trip = %s, want %s", got, want)
	}
	if _, err := unmarshalForeignValue(json.Number("1.5")); err == nil {
		t.Fatal("a fractional number should not decode into Int")
	}
}

// TestForeignMissingBinary: a declared foreign with no mapping keeps the M3.5
// E_FOREIGN, and a mapping gap is named at the call site.
func TestForeignMissingBinary(t *testing.T) {
	h := &Harness{Binaries: map[string]string{}}
	_, err := h.Call(&syntax.ForeignDecl{Name: "ping"}, nil, 4, 2)
	if err == nil {
		t.Fatal("expected E_FOREIGN")
	}
	if !strings.Contains(err.Msg, "no binary provided for foreign `ping`") {
		t.Fatalf("message = %q", err.Msg)
	}
	if err.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", err.Code)
	}

	// A harness with a mapping for something else still refuses ping.
	h2 := &Harness{Binaries: map[string]string{"other": "/bin/true"}}
	if _, err := h2.Call(&syntax.ForeignDecl{Name: "ping"}, nil, 1, 1); err == nil {
		t.Fatal("expected E_FOREIGN for an unmapped foreign")
	}
}

// TestForeignTimeoutKill proves the harness kills a hung foreign and reports
// the budget rather than blocking the run.
func TestForeignTimeoutKill(t *testing.T) {
	script := filepath.Join(t.TempDir(), "slow.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nread line\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	h := &Harness{
		Binaries: map[string]string{"slow": script},
		Timeout:  200 * time.Millisecond,
	}
	start := time.Now()
	_, err := h.Call(&syntax.ForeignDecl{Name: "slow"}, nil, 1, 1)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected a timeout")
	}
	if !strings.Contains(err.Msg, "timeout") || !strings.Contains(err.Msg, "killed") {
		t.Fatalf("message = %q, want a timeout kill", err.Msg)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("timeout took %s, want a prompt kill", elapsed)
	}
}

// TestForeignProtocolViolation: garbage on stdout is reported, not decoded
// into a surprise value.
func TestForeignProtocolViolation(t *testing.T) {
	script := filepath.Join(t.TempDir(), "garbage.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nread line\nprintf 'not json\\n'\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	h := &Harness{Binaries: map[string]string{"bad": script}, Timeout: time.Second}
	_, err := h.Call(&syntax.ForeignDecl{Name: "bad"}, nil, 1, 1)
	if err == nil {
		t.Fatal("expected a protocol error")
	}
	if !strings.Contains(err.Msg, "protocol violation") {
		t.Fatalf("message = %q, want a protocol violation", err.Msg)
	}
}

// TestForeignNetBlockedUnderSandbox is the milestone's headline: a sandboxed
// foreign that declares no net bound cannot reach the network, because the
// harness spawns it inside a network namespace where no network exists.
func TestForeignNetBlockedUnderSandbox(t *testing.T) {
	if !UnshareAvailable() {
		t.Skip("unshare -r -n is unavailable on this host; enforcement is degraded")
	}
	bin := foreignDemoBinary(t)
	h := &Harness{
		Binaries: map[string]string{"try_net": bin},
		Enforce:  true,
		Timeout:  10 * time.Second,
	}
	decl := &syntax.ForeignDecl{Name: "try_net"}
	_, err := h.Call(decl, nil, 1, 1)
	if err == nil {
		t.Fatal("try_net succeeded inside a network namespace; enforcement is broken")
	}
	if !strings.Contains(err.Msg, "network unavailable") {
		t.Fatalf("message = %q, want a network failure, not a protocol failure", err.Msg)
	}
}

// TestForeignWrapperSelection proves the tier, not the bounds text, chooses
// the wrapper: sandboxed gets the namespace, trusted does not.
func TestForeignWrapperSelection(t *testing.T) {
	h := &Harness{
		Binaries: map[string]string{"try_net": "/bin/true"},
		Enforce:  true,
		probe:    func() bool { return true },
	}
	sandboxed := h.Enforcement(&syntax.ForeignDecl{Name: "try_net"})
	if !sandboxed.NetIsolated {
		t.Fatalf("sandboxed enforcement = %#v, want NetIsolated", sandboxed)
	}
	trusted := h.Enforcement(&syntax.ForeignDecl{Name: "try_net", Trusted: true})
	if trusted.NetIsolated {
		t.Fatalf("trusted enforcement = %#v, want no namespace wrapper", trusted)
	}
	records := strings.Join(h.Records(&syntax.ForeignDecl{Name: "try_net", Trusted: true}), "\n")
	if !strings.Contains(records, "tier=trusted") || !strings.Contains(records, "net=declared") {
		t.Fatalf("trusted records = %q", records)
	}
}

// TestForeignEnforcementDegradesHonestly covers the two degraded paths: an
// explicit --no-enforce, and declared net bounds that M5a cannot narrow.
func TestForeignEnforcementDegradesHonestly(t *testing.T) {
	noEnforce := &Harness{
		Binaries: map[string]string{"try_net": "/bin/true"},
		Enforce:  false,
		probe:    func() bool { return true },
	}
	e := noEnforce.Enforcement(&syntax.ForeignDecl{Name: "try_net"})
	if e.NetIsolated || !strings.Contains(e.Reason, "--no-enforce") {
		t.Fatalf("--no-enforce = %#v, want a recorded degraded mode", e)
	}

	netDecl := &syntax.ForeignDecl{
		Name:   "try_net",
		Bounds: []syntax.VerbInstance{{Name: "net.allow", Args: []syntax.Arg{{Kind: syntax.ArgAtom, Value: ".x"}}, HasArgs: true}},
	}
	granted := noEnforce.Enforcement(netDecl)
	if !granted.NetGranted || granted.NetIsolated {
		t.Fatalf("net-bound = %#v, want declared (coarsened), not isolated", granted)
	}
	if !strings.Contains(granted.Reason, "coarsen") {
		t.Fatalf("reason = %q, want a coarsening note", granted.Reason)
	}
}

// TestForeignFSScoping: a sandboxed foreign runs with cwd set to a fresh empty
// scratch directory. A relative path that exists outside it is invisible. The
// honest limit is documented: absolute paths are not confined by cwd.
func TestForeignFSScoping(t *testing.T) {
	bin := foreignDemoBinary(t)
	h := &Harness{Binaries: map[string]string{"read_file": bin}, Timeout: 5 * time.Second}
	decl := &syntax.ForeignDecl{Name: "read_file", Params: stringParam("path")}
	_, err := h.Call(decl, []Value{StringValue("go.mod")}, 1, 1)
	if err == nil {
		t.Fatal("read_file found go.mod; the scratch cwd is not empty")
	}
	if !strings.Contains(err.Msg, "no such file") {
		t.Fatalf("message = %q, want a missing-file error from the empty scratch dir", err.Msg)
	}
}

// TestForeignInGymWithoutMapping keeps the pre-harness contract: an installed
// harness without a mapping for this foreign still reports E_FOREIGN.
func TestForeignInGymWithoutMapping(t *testing.T) {
	src := `foreign go.ping() -> Bool

fn main() -> Bool
{
  go.ping()
}`
	prog := loadSource(t, src)
	var buf strings.Builder
	gym := NewGym(1, &buf)
	in := New(prog, gym, Options{})
	_, err := in.RunEntry()
	if err == nil {
		t.Fatal("expected E_FOREIGN")
	}
	if !strings.Contains(err.Msg, "not available in the gym") {
		t.Fatalf("message = %q", err.Msg)
	}

	// An installed harness without a mapping for this foreign names the gap.
	gymUnmapped := NewGym(1, &buf)
	gymUnmapped.SetForeignHarness(&Harness{Binaries: map[string]string{}})
	inUnmapped := New(loadSource(t, src), gymUnmapped, Options{})
	if _, err := inUnmapped.RunEntry(); err == nil || !strings.Contains(err.Msg, "no binary provided") {
		t.Fatalf("unmapped harness error = %v, want a named mapping gap", err)
	}

	gym2 := NewGym(1, &buf)
	gym2.SetForeignHarness(&Harness{Binaries: map[string]string{"go.ping": foreignDemoBinary(t)}})
	in2 := New(loadSource(t, src), gym2, Options{})
	v, err := in2.RunEntry()
	if err != nil {
		t.Fatalf("mapped foreign: %v", err)
	}
	if v != BoolValue(true) {
		t.Fatalf("value = %s, want true", Render(v))
	}
}
