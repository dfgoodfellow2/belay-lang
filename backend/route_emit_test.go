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
//   - body-route: a JSON request body emits its schema table (the flip is
//     landed — body-binder increment 2); the entry names the table and the
//     wrapper forwards the bound record positionally;
//   - serve: the compiled route-only program actually serves — a real
//     loopback connection gets HTTP/1.1 200 and the handler's body.

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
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
// request body. Since body-binder increment 2 the flip is landed: the route
// emits, the declared schema lowers to a static body-schema table, and the
// route entry names it (the dispatcher binds the buffered request body
// against it and appends the bound record as the LAST parameter).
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
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{PinFS: runloopPinFS(name, src)})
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
		"bel_rt_self_confine(\".belay-scratch\", argv[0], bel_rt_serve_port(srv))",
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
	// is bound first (so the resolved port is known and C-P2-1's BIND_TCP pin
	// can be scoped to exactly it), self-confinement is applied second
	// (before any request is parsed), and the accept loop is entered last.
	iBind := strings.Index(csrc, "bel_rt_serve_open(host, port")
	iConfine := strings.Index(csrc, "bel_rt_self_confine(\".belay-scratch\", argv[0], bel_rt_serve_port(srv))")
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

// TestRouteBodyEmitsSchemaTable pins the flip (body-binder increment 2): a
// body route is no longer refused — deriveRoutePlan emits the declared
// schema's table, the route entry names it, and the wrapper forwards the
// bound record positionally. The whole-program artifact compiles against
// the shipped runtime, so the emitted body path is buildable, not just
// well-formed text.
func TestRouteBodyEmitsSchemaTable(t *testing.T) {
	csrc, err := emitRouteOnly(t, routeBodyProgram)
	if err != nil {
		t.Fatalf("emit body route: %v (want the emitted serve program, not a refusal)", err)
	}
	for _, want := range []string{
		"static const bel_body_schema bel_body_s_Address = { \"Address\", bel_body_f_bel_body_s_Address, 1 };",
		"route_h0, INT64_C(0), &bel_body_s_Address},",
		// The wrapper forwards the whole Fn.Params positionally: the
		// declared principal AND the synthetic body record the dispatcher
		// appended last (len(Fn.Params) == 2, while the entry carries only
		// the principal as a bel_route_param).
		"route_claims(g, 13, 2, params[0], params[1]);",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted body route missing %q:\n%s", want, csrc)
		}
	}
	requireCC(t)
	out := t.TempDir() + "/route_body"
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build body route: %v\nC source:\n%s", err, csrc)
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
	if !strings.Contains(wire, `Health{status: "ok"}`) {
		t.Fatalf("response body is not the handler's record:\n%s", wire)
	}
}

// combinedLoopRouteProgram is the C3-4d shape: one declared runloop AND one
// route in the same program. Before this increment such a program was accepted
// by the checker but the emitter had no entry for it; now the combined main
// carries both the loop lowering and the route table.
const combinedLoopRouteProgram = runloopOrderProgram + `
type Health {
  status: String
}

route GET /health public () -> Health
{
  Health(status: "ok")
}
`

// combinedProject loads src as one construct and checks it. A check failure is
// a fixture bug, not the behavior under test.
func combinedProject(t *testing.T, src string) *check.Project {
	t.Helper()
	name := "orders.belay"
	for _, line := range strings.Split(src, "\n") {
		if fields := strings.Fields(strings.TrimSpace(line)); len(fields) >= 2 && fields[0] == "module" {
			name = fields[1] + ".belay"
			break
		}
	}
	p := check.LoadProjectWithOptions([]construct.Source{{Name: name, Src: []byte(src)}}, check.ProjectOptions{PinFS: runloopPinFS(name, src)})
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	return p
}

// emitCombined lowers the combined fixture with the given baked trace, exactly
// as `belay build --events` would.
func emitCombined(t *testing.T, src string, events []interp.RawLoopEvent) (string, error) {
	t.Helper()
	p := combinedProject(t, src)
	return EmitProgramWithForeignsAndEvents(p.Program, 1, projectObligations(p), projectInstantiations(p), nil, events)
}

// combinedLoopEvents is the two-event trace used by the parity test. The
// emitter appends the reserved Shutdown marker itself.
func combinedLoopEvents() []interp.RawLoopEvent {
	return []interp.RawLoopEvent{
		{Variant: "Placed", Fields: map[string]any{"p": 2}},
		{Variant: "Paid", Fields: map[string]any{"id": 7}},
	}
}

// runInterpretedCombinedLoop executes the same loop in the interpreter and
// renders the outcome exactly as `belay run --events` does, so the compiled
// replay can be compared byte for byte.
func runInterpretedCombinedLoop(t *testing.T, src string, events []interp.RawLoopEvent) string {
	t.Helper()
	p := combinedProject(t, src)
	prog, lerr := interp.LoadProgram(p.Program)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	prog.SetFieldObligations(projectObligations(p))
	var out bytes.Buffer
	gym := interp.NewGym(1, &out)
	in := interp.New(prog, gym, interp.Options{})
	outcome, err := in.RunLoop(prog, prog.Runloops[0], events)
	if err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	fmt.Fprintf(&out, "runloop: %s\n", prog.Runloops[0].Name)
	for _, ev := range outcome.Events {
		status := "ok"
		if !ev.OK {
			status = "err"
		}
		role := ev.PrincipalRole
		if role == "" {
			role = "-"
		}
		fmt.Fprintf(&out, "event: %s %s fuel %d principal %s\n", ev.Variant, status, ev.FuelUsed, role)
	}
	fmt.Fprintf(&out, "drained: %d\nsettled: %d\n", outcome.Drained, outcome.Settled)
	fmt.Fprintf(&out, "state: %s\n", interp.Render(outcome.State))
	return out.String()
}

// TestCombinedLoopEmitsServeAndReplay pins the combined emission: the same
// translation unit carries the route table AND the loop lowering (spec, arms,
// init), and its single main has the two modes — the live serve branch and the
// baked replay branch.
func TestCombinedLoopEmitsServeAndReplay(t *testing.T) {
	csrc, err := emitCombined(t, combinedLoopRouteProgram, combinedLoopEvents())
	if err != nil {
		t.Fatalf("emit combined: %v (want the combined main, not a refusal)", err)
	}
	for _, want := range []string{
		"static const bel_route_entry bel_route_entries[] = {",
		`{"GET", "/health", "GET /health"`,
		"bel_loop_0_dispatch",
		"bel_loop_0_init",
		"bel_loop_0_spec",
		"int main(int argc, char **argv)",
		`strcmp(argv[i], "--serve")`,
		`strcmp(argv[i], "--port")`,
		`strcmp(argv[i], "--loop-events")`,
		"bel_rt_serve_set_tick(srv, bel_combined_loop_tick, &lctx)",
		"bel_rt_json_bind_loop_event_spec(&bel_loop_0_spec, line, &ev)",
		"bel_rt_loop_host_new(&g, &bel_loop_0_spec)",
		"bel_rt_loop_host_feed(c->host, ev.variant, ev.payloads, ev.np)",
		"bel_rt_loop_host_pump_live(c->host, stdout)",
		"bel_rt_serve_route_dispatch(c->gym, req, c->table, resp)",
		"bel_rt_self_confine(\".belay-scratch\", argv[0], bel_rt_serve_port(srv))",
		// The default branch is the loop-only replay, with the trace baked and
		// the Shutdown marker the emitter appends.
		"if (!serve) {",
		"bel_rt_loop_run(&g, &bel_loop_0_spec, bel_trace, 3, stdout)",
		`bel_trace[0].variant = "Placed"`,
		`bel_trace[1].variant = "Paid"`,
		`bel_trace[2].variant = "Shutdown"`,
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("combined emitted C missing %q:\n%s", want, csrc)
		}
	}
	for _, inc := range []string{"#include <string.h>", "#include <stdlib.h>"} {
		if !strings.Contains(csrc, inc) {
			t.Errorf("combined emitted C missing %q:\n%s", inc, csrc)
		}
	}
}

// lockedLog is a concurrency-safe sink for the served program's stdout and
// stderr (exec writes them from separate goroutines).
type lockedLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// waitForListenAddr polls the log until the serve announcement names the
// kernel-chosen loopback address.
func waitForListenAddr(t *testing.T, log *lockedLog, d time.Duration) string {
	t.Helper()
	const prefix = "serve: listening on http://"
	deadline := time.Now().Add(d)
	for {
		s := log.String()
		if i := strings.Index(s, prefix); i >= 0 {
			rest := s[i+len(prefix):]
			if sp := strings.IndexByte(rest, ' '); sp >= 0 {
				rest = rest[:sp]
			} else if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				rest = rest[:nl]
			}
			return rest
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the listen announcement; log:\n%s", s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitForLog polls until the log contains want.
func waitForLog(t *testing.T, log *lockedLog, want string, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		s := log.String()
		if strings.Contains(s, want) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q; log:\n%s", want, s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestCombinedLoopBinaryServesLiveLoop is the C3-4d end-to-end pin: a compiled
// program that declares both a runloop and a route is served with a real
// --loop-events stream. The stream's events are handled by the live loop while
// the same listener answers the route — the compiled scheduler arc's last
// evidence.
func TestCombinedLoopBinaryServesLiveLoop(t *testing.T) {
	requireCC(t)
	csrc, err := emitCombined(t, combinedLoopRouteProgram, nil)
	if err != nil {
		t.Fatalf("emit combined: %v", err)
	}
	out := filepath.Join(t.TempDir(), "combined_serve")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
	}

	stream := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(stream, nil, 0o644); err != nil {
		t.Fatalf("create stream: %v", err)
	}

	log := &lockedLog{}
	cmd := exec.Command(out, "--serve", "--port", "0", "--loop-events", stream)
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	addr := waitForListenAddr(t, log, 10*time.Second)
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("listen address = %q, want 127.0.0.1:<port>", addr)
	}

	// Feed the durable stream only after the host is listening, so the events
	// are consumed by the serve tick rather than a startup read.
	f, err := os.OpenFile(stream, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open stream for append: %v", err)
	}
	lines := "{\"variant\":\"Placed\",\"fields\":{\"p\":2}}\n" +
		"{\"variant\":\"Paid\",\"fields\":{\"id\":7}}\n" +
		"{\"variant\":\"Shutdown\"}\n"
	if _, err := f.WriteString(lines); err != nil {
		f.Close()
		t.Fatalf("append events: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close stream: %v", err)
	}

	served := waitForLog(t, log, "settled: 0", 10*time.Second)
	for _, want := range []string{
		"runloop: orders",
		"event: Placed ok",
		"event: Paid ok",
		"drained: 0",
		"state: OrderDesk{open: 0}",
	} {
		if !strings.Contains(served, want) {
			t.Errorf("live loop output missing %q:\n%s", want, served)
		}
	}

	// The listener keeps serving after the stream's Shutdown: the route answers
	// on the same process.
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
	if !strings.Contains(wire, `Health{status: "ok"}`) {
		t.Fatalf("response body is not the handler's record:\n%s", wire)
	}
}

// TestCombinedLoopDefaultReplaysBakedTrace pins the other mode: with no
// --serve, the combined binary runs the baked replay byte-identically to the
// interpreter's `run --events`, so adding routes did not disturb build parity.
func TestCombinedLoopDefaultReplaysBakedTrace(t *testing.T) {
	requireCC(t)
	events := combinedLoopEvents()
	csrc, err := emitCombined(t, combinedLoopRouteProgram, events)
	if err != nil {
		t.Fatalf("emit combined: %v", err)
	}
	out := filepath.Join(t.TempDir(), "combined_replay")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
	}

	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run compiled default: %v\nstderr: %s", err, stderr.String())
	}

	// The interpreter's trace needs the reserved Shutdown marker the emitter
	// appends when the build door read a non-empty trace.
	trace := append(append([]interp.RawLoopEvent(nil), events...), interp.RawLoopEvent{Variant: "Shutdown"})
	want := runInterpretedCombinedLoop(t, combinedLoopRouteProgram, trace)
	if stdout.String() != want {
		t.Fatalf("combined replay diverged:\n--- interpreted ---\n%q\n--- compiled ---\n%q", want, stdout.String())
	}
}
