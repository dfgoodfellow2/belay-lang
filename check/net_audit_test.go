package check_test

// NET-2b: the go.net foreign's audit gate (the go.sqlite/go.auth_core pattern).

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

const netForeignProgram = `module app exposing ()

foreign trusted go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200

world w {
  capability HttpNet: Net
}

fn fetch(net: HttpNet) -> Result<Response, NetError>
{
  let c = net.host("api.github.com")
  c.get("/x")
}
`

func TestNetAuditGrantIsGreen(t *testing.T) {
	src := []byte(netForeignProgram)
	hash := foreignHashFor(t, src, "go.net")
	p := loadProjectWorldOpts([]check.Source{{Name: "app.belay", Src: src}}, "w",
		check.ProjectOptions{AuditGrants: map[string]string{"go.net": hash}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("audited go.net should check clean, got %v", errs)
	}
}

func TestNetAuditMissingGrantDenies(t *testing.T) {
	p := loadProjectWorldOpts([]check.Source{{Name: "app.belay", Src: []byte(netForeignProgram)}}, "w", check.ProjectOptions{})
	if errs := errorsWithCode(p.AllErrors(), belayerr.EForeign); len(errs) == 0 {
		t.Fatalf("trusted go.net without a grant should be E_FOREIGN, got %v", p.AllErrors())
	}
}

func TestNetAuditTamperDemotes(t *testing.T) {
	src := []byte(netForeignProgram)
	good := foreignHashFor(t, src, "go.net")
	tampered := strings.Replace(string(src),
		"max_response_bytes: Int, connect_timeout_ms: Int,\n   total_timeout_ms: Int",
		"max_response_bytes: Int, connect_timeout_ms: Int,\n   total_timeout_ms: Int, extra: Int",
		1)
	if tampered == string(src) {
		t.Fatal("tamper did not change the declaration")
	}
	p := loadProjectWorldOpts([]check.Source{{Name: "app.belay", Src: []byte(tampered)}}, "w",
		check.ProjectOptions{AuditGrants: map[string]string{"go.net": good}})
	errs := errorsWithCode(p.AllErrors(), belayerr.EForeign)
	if len(errs) != 1 {
		t.Fatalf("tampered declaration E_FOREIGN = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "audit grant") {
		t.Errorf("message = %q, want a hash-mismatch explanation", errs[0].Msg)
	}
}
