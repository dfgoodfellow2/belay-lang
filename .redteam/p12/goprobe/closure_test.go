package goprobe

import (
	"strings"
	"testing"
)

// P12-E4 — workaround probe: a net capability head that CONTAINS the substring
// but is not the reserved `NetCapability`.
const p12E4 = `module probe exposing ()

capability GitHubCapability: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability GitHubCapability: Net
  capability PrintCapability: Print
}

fn go(net: GitHubCapability, out: PrintCapability, path: String) -> Int {
  let c = net.host("api.github.com")
  let r = c.get(path)
  let _ = out.print(r)
  0
}

fn main(net: GitHubCapability, out: PrintCapability) -> Int {
  let _ = go(net, out, "/x")
  0
}
`

// P12-E5 — db control with the proper scope declaration (pass-11 scope2 shape),
// to confirm capability pass-through is fine when the head contains Capability.
const p12E5 = `module probe exposing ()

role Student
scope StudentScope(id: Int) for Student

world w {
  capability Store: Db
  capability PrintCapability: Print
}

fn go(store: DbCapability, out: PrintCapability, p: Principal<Student>) -> Int {
  let s = store.scoped(p)
  let _ = out.print(s)
  0
}

fn main(store: DbCapability, out: PrintCapability) -> Int {
  let _ = go(store, out)
  0
}
`

func TestP12EWorkaround(t *testing.T) {
	for name, src := range map[string]string{"E4 GitHubCapability": p12E4, "E5 db control": p12E5} {
		diags := checkSrc(t, src, "w")
		t.Logf("%s check diags (%d):\n%s", name, len(diags), strings.Join(diags, "\n"))
	}
}
