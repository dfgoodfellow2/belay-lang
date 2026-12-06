package backend

// NET-1d: the compiled E_BUILD guard. A net program checks green but the
// compiled tier refuses it (naming NET-2), so there is no silent
// check-green/build-red state.

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
)

const netBuildProgram = `module netbuild exposing ()

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 1024 connect_timeout_ms 100 total_timeout_ms 200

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

func TestNetBuildRefusedNamingNET2(t *testing.T) {
	src := []byte(netBuildProgram)

	// The net program is check-green (the kernel contract is complete).
	if errs := check.LoadProjectInWorld([]check.Source{{Name: "netbuild.belay", Src: src}}, "w").AllErrors(); len(errs) != 0 {
		t.Fatalf("net program is not check-green: %v", errs)
	}

	// The compiled tier refuses it, naming NET-2 — never a silent build.
	cp := construct.Construct([]construct.Source{{Name: "netbuild.belay", Src: src}}, "w")
	_, err := EmitProgram(cp, 1, nil, nil)
	if err == nil {
		t.Fatal("EmitProgram accepted a net program; want an E_BUILD naming NET-2")
	}
	if !strings.Contains(err.Error(), "NET-2") {
		t.Fatalf("build refusal = %q, want it to name NET-2", err.Error())
	}
}
