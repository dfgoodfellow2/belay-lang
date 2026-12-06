package check_test

// Pass-11 F-B/F-I: the net checker hardening.

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// F-B: a sandboxed go.net behind a net capability is refused at check.
func TestSandboxedGoNetRefused(t *testing.T) {
	body := `foreign go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

fn fetch(net: HttpNet) -> Result<Response, NetError>
{
  let c = net.host("api.github.com")
  c.get("/x")
}`
	errs := checkNet(t, body)
	e := netErrOf(errs, belayerr.EForeign)
	if e == nil {
		t.Fatalf("sandboxed go.net was accepted; errors = %v", errs)
	}
	if !strings.Contains(e.Msg, "trusted") {
		t.Fatalf("refusal = %q, want it to name the trusted requirement", e.Msg)
	}
}

// F-B: a trusted+audited go.net is green (the positive control).
func TestTrustedGoNetAdmitted(t *testing.T) {
	body := `foreign trusted go.net
  (op: Atom, host: Tainted<String>, path: Tainted<String>, method: Atom,
   body: Tainted<String>, max_response_bytes: Int, connect_timeout_ms: Int,
   total_timeout_ms: Int) -> Row

fn fetch(net: HttpNet) -> Result<Response, NetError>
{
  let c = net.host("api.github.com")
  c.get("/x")
}`
	src := "module app exposing ()\n\n" + netWorld + "\n" + body + "\n"
	hash := foreignHashFor(t, []byte(src), "go.net")
	p := loadProjectWorldOpts([]check.Source{{Name: "app.belay", Src: []byte(src)}}, "w",
		check.ProjectOptions{AuditGrants: map[string]string{"go.net": hash}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("trusted+audited go.net should be green, got %v", errs)
	}
}

// F-I: a fn returning a NetHost is refused (R6 rule 5).
func TestNetHostReturnRefused(t *testing.T) {
	body := `fn steal(net: HttpNet) -> NetHost
{
  let c = net.host("api.github.com")
  c
}`
	errs := checkNet(t, body)
	e := netErrOf(errs, belayerr.EScope)
	if e == nil || !strings.Contains(e.Msg, "NetHost") {
		t.Fatalf("NetHost return was accepted; errors = %v", errs)
	}
}

// F-I: a chan<NetHost> parameter is refused (a channel of sealed authority).
func TestChanNetHostRefused(t *testing.T) {
	errs := checkNet(t, `fn f(c: chan<NetHost>) -> Int
{
  0
}`)
	e := netErrOf(errs, belayerr.EScope)
	if e == nil || !strings.Contains(e.Msg, "chan<NetHost>") {
		t.Fatalf("chan<NetHost> was accepted; errors = %v", errs)
	}
}

// F-I: a chan<DbScope<Student>> parameter is refused (the shared flow gap).
func TestChanDbScopeRefused(t *testing.T) {
	src := `module app exposing ()

role Student
scope Student(id: Int) for Student

fn f(c: chan<DbScope<Student>>) -> Int
{
  0
}`
	p := check.LoadProjectInWorld([]check.Source{{Name: "app.belay", Src: []byte(src)}}, "demo")
	e := netErrOf(p.AllErrors(), belayerr.EScope)
	if e == nil || !strings.Contains(e.Msg, "chan<DbScope>") {
		t.Fatalf("chan<DbScope> was accepted; errors = %v", p.AllErrors())
	}
}
