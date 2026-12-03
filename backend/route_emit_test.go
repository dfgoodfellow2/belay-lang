package backend

// C3-3b-ii: the route emission. These tests pin the flip the increment lands:
// a route-only program is no longer refused with E_NO_MAIN, the emitter builds
// the C route table from the interpreter's own Program.Routes, and the compiled
// binary's entry is the socket rather than a `main` fn.
//
//   - route-only: emission succeeds, the C carries the table and the serve
//     main, and the emitted unit compiles against Build (the includes the
//     serve main needs are part of the artifact under test);
//   - mf_routes: a program with BOTH a `main` and a route keeps its ordinary
//     main AND gains the table — the additive guard, so a program that ran
//     before this increment still runs;
//   - body-route: a JSON request body is an honest chain-position refusal
//     (E_BUILD naming the later link), not a silently omitted route;
//   - serve: the compiled route-only program actually serves — a real
//     loopback connection gets HTTP/1.1 200 and the handler's body.

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
)

// routeOnlyProgram is the smallest useful route-only program: no `fn main`,
// no runloop, one GET route returning a record. Under `belay run` this shape
// is E_NO_MAIN; under `belay build` it is the serve tier's entry.
const routeOnlyProgram = `module health exposing ()

type Health {
  status: String
}

route GET /health public () -> Health
{
  Health(status: "ok")
}
`

// routeBodyProgram is the T-1 shape: a route that declares a nominal JSON
// request body. The compiled serve tier binds path parameters only, so this is
// refused with E_BUILD naming the body binder as the later link.
const routeBodyProgram = `module claims exposing ()

body Address {
  street: Tainted<String>
}

role Admin

route POST /claims
  (p: Principal<Admin, Write>)
  body Address
  -> Int
{
  0
}
`

// emitRouteOnly loads src as one construct, checks it, and lowers the same
// construct the checker consumed. A check failure is a fixture bug, not the
// behavior under test.
func emitRouteOnly(t *testing.T, src string) (string, error) {
	t.Helper()
	// The file basename is the module namespace, so name the source after the
	// fixture's module header (the same rule the build doors apply).
	name := "route.belay"
	for _, line := range strings.Split(src, "\n") {
		if fields := strings.Fields(strings.TrimSpace(line)); len(fields) >= 2 && fields[0] == "module" {
			name = fields[1] + ".belay"
			break
		}
	}
	sources := []construct.Source{{Name: name, Src: []byte(src)}}
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	return EmitProgram(p.Program, 1, projectObligations(p), projectInstantiations(p))
}

// TestRouteOnlyEmitsServeMain pins the flip: a route-only program emits the
// table and the socket main instead of E_NO_MAIN. The table is the one the
// interpreter dispatches over, so the entry names the route's method and path.
func TestRouteOnlyEmitsServeMain(t *testing.T) {
	csrc, err := emitRouteOnly(t, routeOnlyProgram)
	if err != nil {
		t.Fatalf("emit route-only: %v (want the serve main, not E_NO_MAIN)", err)
	}
	for _, want := range []string{
		"static const bel_route_entry bel_route_entries[] = {",
		`{"GET", "/health", "GET /health"`,
		"int main(int argc, char **argv)",
		`strcmp(argv[i], "--port")`,
		"bel_rt_serve_open(host, port, bel_route_serve_dispatch, &ctx)",
		"bel_rt_self_confine(\".\", argv[0])",
		"bel_rt_self_confine_note()",
		`fprintf(stderr, "serve: listening on http://%s:%d`,
		"bel_rt_session_store_new()",
		"/* seed: 1 */",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q:\n%s", want, csrc)
		}
	}
	// The serve main parses --port and prints the address; those libc calls
	// need the two includes. Build below is the real proof, but the assertion
	// names the artifact when it regresses.
	for _, inc := range []string{"#include <string.h>", "#include <stdlib.h>"} {
		if !strings.Contains(csrc, inc) {
			t.Errorf("route-only emitted C missing %q:\n%s", inc, csrc)
		}
	}

	// C3-4c: the startup order is pinned in the artifact itself. The listener
	// is bound first (so no bind-port rule is needed), self-confinement is
	// applied second (before any request is parsed), and the accept loop is
	// entered last.
	iBind := strings.Index(csrc, "bel_rt_serve_open(host, port")
	iConfine := strings.Index(csrc, "bel_rt_self_confine(\".\", argv[0])")
	iRun := strings.Index(csrc, "bel_rt_serve_run(srv)")
	if iBind < 0 || iConfine < 0 || iRun < 0 || !(iBind < iConfine && iConfine < iRun) {
		t.Errorf("route-only serve main lost the pinned order bind < confine < accept (bind=%d confine=%d accept=%d):\n%s",
			iBind, iConfine, iRun, csrc)
	}

	// The emitted unit compiles against the shipped runtime. This is the
	// regression guard for the includes: an atoi/strcmp/fprintf/INT64_C use
	// without its header is a build failure, not just a missing line.
	requireCC(t)
	out := t.TempDir() + "/route_only"
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build route-only: %v\nC source:\n%s", err, csrc)
	}
}

// TestRouteWithMainKeepsMainAndTable pins the additive guard: a program that
// already had a `main` (mf_routes) still emits that main, and the route table
// is added alongside it rather than replacing the entry.
func TestRouteWithMainKeepsMainAndTable(t *testing.T) {
	sources := readProjectSources(t, "testdata/differential/multifile/mf_routes")
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	csrc, err := EmitProgram(p.Program, 1, projectObligations(p), projectInstantiations(p))
	if err != nil {
		t.Fatalf("emit mf_routes: %v", err)
	}
	for _, want := range []string{
		"int main(void)",
		"static const bel_route_entry bel_route_entries[] = {",
		`{"GET", "/value", "GET /value"`,
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted mf_routes C missing %q:\n%s", want, csrc)
		}
	}
	// The additive guard cuts both ways: the serve main belongs to the
	// route-only shape and must not shadow the program's own entry.
	if strings.Contains(csrc, "int main(int argc, char **argv)") {
		t.Errorf("mf_routes emitted the serve main over its own main:\n%s", csrc)
	}
}

// TestRouteBodyRefusedAsLaterLink pins the honest refusal: the compiled serve
// tier has no JSON body binder, so a body route is E_BUILD naming that later
// link instead of emitting a route that would bind nothing.
func TestRouteBodyRefusedAsLaterLink(t *testing.T) {
	_, err := emitRouteOnly(t, routeBodyProgram)
	if err == nil {
		t.Fatal("emit body route: want refusal, got a program")
	}
	e, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error = %T %v, want *belayerr.Err", err, err)
	}
	if e.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want %s", e.Code, belayerr.EBuild)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"POST /claims", "body", "a later link"} {
		if !strings.Contains(joined, want) {
			t.Errorf("refusal missing %q:\n%s", want, joined)
		}
	}
}

// TestRouteOnlyBinaryServes is the end-to-end pin: the emitted route-only
// program compiles, runs with a kernel-chosen port, announces the listening
// address on stderr, and answers a real loopback request with the handler's
// value. This is the compiled serve tier's first whole-artifact evidence.
func TestRouteOnlyBinaryServes(t *testing.T) {
	requireCC(t)
	csrc, err := emitRouteOnly(t, routeOnlyProgram)
	if err != nil {
		t.Fatalf("emit route-only: %v", err)
	}
	out := t.TempDir() + "/route_serve"
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
	}

	cmd := exec.Command(out, "--port", "0")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	// The serve loop runs until stopped; kill it however this test exits.
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	// Read stderr until the announcement. The scan runs in a goroutine so a
	// program that never listens fails the test instead of hanging it.
	type announce struct {
		addr string
		err  error
	}
	ch := make(chan announce, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		const prefix = "serve: listening on http://"
		for sc.Scan() {
			line := sc.Text()
			if i := strings.Index(line, prefix); i >= 0 {
				rest := line[i+len(prefix):]
				if sp := strings.IndexByte(rest, ' '); sp >= 0 {
					rest = rest[:sp]
				}
				ch <- announce{addr: rest}
				return
			}
		}
		if err := sc.Err(); err != nil {
			ch <- announce{err: err}
			return
		}
		ch <- announce{err: fmt.Errorf("stderr closed before the listen announcement")}
	}()

	var addr string
	select {
	case a := <-ch:
		if a.err != nil {
			t.Fatalf("waiting for listen: %v", a.err)
		}
		addr = a.addr
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the listen announcement")
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("listen address = %q, want a 127.0.0.1:<port> address", addr)
	}

	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: "+addr+"\r\n\r\n"); err != nil {
		t.Fatalf("write request: %v", err)
	}
	resp, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	wire := string(resp)
	if !strings.HasPrefix(wire, "HTTP/1.1 200 OK") {
		t.Fatalf("response is not 200:\n%s", wire)
	}
	if !strings.Contains(wire, `{"status":"ok"}`) {
		t.Fatalf("response body is not the handler's record:\n%s", wire)
	}
}
