package backend

// NET-2c-ii/iii: the compiled synthetic-foreign net lowering. With an audited
// go.net mapping the net route compiles and runs through the fake foreign; a
// NetHost that escapes its `.get`/`.post` use is a build refusal.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/belay-lang/belay/construct"
)

var (
	netFakeOnce sync.Once
	netFakeBin  string
	netFakeErr  error
)

const netFakeMain = `package main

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
	if strings.Contains(host, "refuse") {
		res = map[string]any{"refused": true, "reason": "refused by fake"}
	} else {
		res = map[string]any{"status": 200, "body": "OKBODY", "resolved": []string{"1.2.3.4"}}
	}
	out, _ := json.Marshal(map[string]any{"ok": true, "result": res})
	fmt.Println(string(out))
}
`

func netFakeForeign(t *testing.T) string {
	t.Helper()
	netFakeOnce.Do(func() {
		dir, err := os.MkdirTemp("", "belay-net-fake-")
		if err != nil {
			netFakeErr = err
			return
		}
		src := filepath.Join(dir, "main.go")
		if werr := os.WriteFile(src, []byte(netFakeMain), 0o644); werr != nil {
			netFakeErr = werr
			return
		}
		bin := filepath.Join(dir, "go-net-fake")
		if out, berr := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); berr != nil {
			netFakeErr = berr
			t.Logf("fake build: %s", out)
			return
		}
		netFakeBin = bin
	})
	if netFakeErr != nil {
		t.Fatalf("build fake go.net: %v", netFakeErr)
	}
	return netFakeBin
}

const netLowerProgram = `module netlow exposing ()

foreign trusted go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let c = net.host("api.github.com")
  let r = c.get("/x")
  let _ = out.print(r)
  0
}
`

func netForeignConfig(bin string) *ForeignConfig {
	return &ForeignConfig{Specs: map[string]ForeignSpec{
		"go.net": {Name: "go.net", Binary: bin},
	}, Enforce: false}
}

func TestNetCompiledGetRuns(t *testing.T) {
	requireCC(t)
	bin := netFakeForeign(t)
	cp := construct.Construct([]construct.Source{{Name: "netlow.belay", Src: []byte(netLowerProgram)}}, "w")
	csrc, err := EmitProgramWithForeigns(cp, 1, nil, nil, netForeignConfig(bin))
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	if !strings.Contains(csrc, "bel_net_from_evidence") || !strings.Contains(csrc, "bel_rt_foreign_call") {
		t.Fatalf("emitted C is missing the synthetic net call")
	}
	out := filepath.Join(t.TempDir(), "netlow")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stdout
	if rerr := cmd.Run(); rerr != nil {
		t.Fatalf("run: %v\n%s", rerr, stdout.String())
	}
	if !strings.Contains(stdout.String(), "Result.ok(Response") {
		t.Fatalf("compiled net get output = %q, want Result.ok(Response", stdout.String())
	}
}

func TestNetCompiledPostUsesSharedRenderer(t *testing.T) {
	bin := netFakeForeign(t)
	prog := strings.Replace(netLowerProgram,
		`let r = c.get("/x")`,
		`let r = c.post("/x", 7)`, 1)
	prog = strings.Replace(prog, "module netlow", "module netpost", 1)
	cp := construct.Construct([]construct.Source{{Name: "netpost.belay", Src: []byte(prog)}}, "w")
	csrc, err := EmitProgramWithForeigns(cp, 1, nil, nil, netForeignConfig(bin))
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	if !strings.Contains(csrc, "bel_render_json") {
		t.Fatalf("post lowering does not use the shared bel_render_json")
	}
}

const netEscapeProgram = `module netesc exposing ()

foreign trusted go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
  capability PrintCapability: Print
}

fn steal(net: HttpNet) -> NetHost
{
  let c = net.host("api.github.com")
  c
}

fn main(net: HttpNet, out: PrintCapability) -> Int
{
  let c = net.host("api.github.com")
  let _ = c.get("/x")
  let _ = out.print("x")
  0
}
`

func TestNetEscapeRefused(t *testing.T) {
	bin := netFakeForeign(t)
	cp := construct.Construct([]construct.Source{{Name: "netesc.belay", Src: []byte(netEscapeProgram)}}, "w")
	_, err := EmitProgramWithForeigns(cp, 1, nil, nil, netForeignConfig(bin))
	if err == nil {
		t.Fatal("a NetHost returned from a fn was not refused at build")
	}
	if !strings.Contains(err.Error(), "NetHost escapes") {
		t.Fatalf("escape refusal = %q, want it to name the sealed NetHost boundary", err.Error())
	}
}

// TestNetBuildBothDirections pins the NET-2 story in one place: with an audited
// go.net mapping the compiled net route builds and runs; without it, the build
// refuses naming NET-2.
func TestNetBuildBothDirections(t *testing.T) {
	requireCC(t)
	bin := netFakeForeign(t)
	cp := construct.Construct([]construct.Source{{Name: "netlow.belay", Src: []byte(netLowerProgram)}}, "w")

	// Audited: build and run.
	csrc, err := EmitProgramWithForeigns(cp, 1, nil, nil, netForeignConfig(bin))
	if err != nil {
		t.Fatalf("audited emit: %v", err)
	}
	out := filepath.Join(t.TempDir(), "netlow-both")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("audited build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stdout
	if rerr := cmd.Run(); rerr != nil {
		t.Fatalf("audited run: %v\n%s", rerr, stdout.String())
	}
	if !strings.Contains(stdout.String(), "Result.ok(Response") {
		t.Fatalf("audited compiled net output = %q, want Result.ok(Response", stdout.String())
	}

	// Unaudited: no fc mapping -> E_BUILD naming NET-2.
	_, uerr := EmitProgram(cp, 1, nil, nil)
	if uerr == nil {
		t.Fatal("unaudited net program was emitted; want E_BUILD")
	}
	if !strings.Contains(uerr.Error(), "NET-2") {
		t.Fatalf("unaudited refusal = %q, want it to name NET-2", uerr.Error())
	}
}
