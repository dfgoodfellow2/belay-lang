package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/tracepin"
)

// runloopGateGreenProgram is the IT5-1c green-loop fixture copied from
// check/runloop_test.go so this door test is self-contained: a runloop with two
// variants, one arm each, a state record of durable values, a grant the demo
// world provides, and handlers returning `Result<state, _>`. Every check row
// passes, so this is exactly the program `run` executes (IT5-2b-iii),
// `serve` hosts against a live stream (IT5-3b), and `build --events` lowers to
// a native binary (CS-2-ii) whose output is byte-identical to `run --events`.
const runloopGateGreenProgram = `module orders exposing (boot, place, paid)

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopGateSecondLoopProgram adds a SECOND green loop with a distinct name.
// v1 defines one loop per program, so the run door must name both and refuse
// rather than pick an interleaving nobody declared.
const runloopGateSecondLoopProgram = runloopGateGreenProgram + `
runloop ledger
  on inbox(OrderMsg)
  capacity 4
  drain at_most(8)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopGateTrace is a two-event trace: one of each declared variant, both
// accepted by the green fixture's handlers. Shutdown is injected by the door,
// so the file itself deliberately omits it.
const runloopGateTrace = `{"variant":"Placed","fields":{"p":2}}
{"variant":"Paid","fields":{"id":7}}
`

// runloopGateAllErrProgram is the green fixture with both handlers returning
// Result.err: every event is refused, so the fold never advances and the final
// state is the init record. The run still runs the loop to completion; the
// refusal is a recorded outcome, not a stopped program.
const runloopGateAllErrProgram = `module orders exposing (boot, place, paid)

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.err(DeskError.Busy)
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.err(DeskError.Busy)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopGateMixedProgram folds on success (Placed adds p to open) and refuses
// on Paid. The state must advance only over the ok events, so a refused event
// leaves the last successful fold in place.
const runloopGateMixedProgram = `module orders exposing (boot, place, paid)

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(OrderDesk(open: desk.open + p))
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.err(DeskError.Busy)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopGateMixedTrace interleaves ok and refused events: Placed(2) folds,
// Paid(7) is refused, Placed(3) folds, so the final state is open = 2 + 3.
const runloopGateMixedTrace = `{"variant":"Placed","fields":{"p":2}}
{"variant":"Paid","fields":{"id":7}}
{"variant":"Placed","fields":{"p":3}}
`

// writeEvents writes a JSONL trace file. It is not writeTemp: a trace must stay
// raw JSONL, with no module header prepended.
func writeEvents(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write events %s: %v", path, err)
	}
	return path
}

// TestRunloopCheckDoorStaysGreen pins the shared gate: the check door evaluates
// the runloop rows and passes, so the serve refusal is not a check defect
// leaking out of the shared gate.
func TestRunloopCheckDoorStaysGreen(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	code, stdout, stderr := runCLI(t, "", "check", path)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if s := decodeSummary(t, strings.TrimSpace(stdout)); !s.OK {
		t.Errorf("summary = %#v, want ok", s)
	}
	if stderr != "" {
		t.Errorf("check stderr = %q, want empty", stderr)
	}
}

// TestRunloopRunDoorExecutes pins the flip: `run --events` now drives the loop
// over the gym's trace, renders one line per handled event plus the drain and
// settlement counts, and is byte-identical on a replay.
func TestRunloopRunDoorExecutes(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	events := writeEventsFor(t, path, runloopGateTrace)

	code, stdout, stderr := runCLI(t, "", "run", "--events", events, path)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stderr != "" {
		t.Errorf("run stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		"runloop: orders",
		"event: Placed ok",
		"event: Paid ok",
		"principal -",
		"drained: 0",
		"settled: 0",
		// The final fold state; both handlers return the desk unchanged, so
		// it is the initial record.
		"state: OrderDesk{open: 0}",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("run stdout missing %q:\n%s", want, stdout)
		}
	}

	code2, stdout2, stderr2 := runCLI(t, "", "run", "--events", events, path)
	if code2 != 0 {
		t.Fatalf("replay exit = %d, want 0 (stderr %q)", code2, stderr2)
	}
	if stdout2 != stdout {
		t.Errorf("replay diverged:\nfirst  = %q\nsecond = %q", stdout, stdout2)
	}
}

// TestRunloopRunDoorWithoutEvents pins the pinned no-trace behavior: the
// committed record is the owned trace, so a bare `belay run` replays and
// verifies it instead of running only init.
func TestRunloopRunDoorWithoutEvents(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	code, stdout, stderr := runCLI(t, "", "run", path)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stderr != "" {
		t.Errorf("run stderr = %q, want empty", stderr)
	}
	for _, want := range []string{"runloop: orders", "event: Placed ok", "event: Paid ok", "drained: 0", "settled: 0", "state: OrderDesk{open: 0}"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("run stdout missing %q:\n%s", want, stdout)
		}
	}
}

// TestRunloopRunDoorExitSemantics pins the run door's completed-outcome exit
// class. A loop that handles every event exits 0. A loop that refuses at least
// one event COMPLETED but recorded a failure, so it exits 1 — the same class as
// a failing `belay test` record, not 4 (the program stopped) and not 2 (the
// program is wrong). The per-event `err` lines and the final state are the
// evidence, and the state advances only over the ok events.
func TestRunloopRunDoorExitSemantics(t *testing.T) {
	cases := []struct {
		name     string
		program  string
		trace    string
		wantCode int
		want     []string
	}{
		{
			name:     "all-ok",
			program:  runloopGateGreenProgram,
			trace:    runloopGateTrace,
			wantCode: 0,
			want: []string{
				"event: Placed ok",
				"event: Paid ok",
				"state: OrderDesk{open: 0}",
			},
		},
		{
			name:     "all-err",
			program:  runloopGateAllErrProgram,
			trace:    runloopGateTrace,
			wantCode: 1,
			want: []string{
				"event: Placed err",
				"event: Paid err",
				// Nothing folded: the state is the init record.
				"state: OrderDesk{open: 0}",
			},
		},
		{
			name:     "mixed",
			program:  runloopGateMixedProgram,
			trace:    runloopGateMixedTrace,
			wantCode: 1,
			want: []string{
				"event: Placed ok",
				"event: Paid err",
				"event: Placed ok",
				// The fold advanced over ok events only: 2 + 3.
				"state: OrderDesk{open: 5}",
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "orders.belay", tc.program)
			events := writeEventsFor(t, path, tc.trace)
			code, stdout, stderr := runCLI(t, "", "run", "--events", events, path)
			if code != tc.wantCode {
				t.Fatalf("run exit = %d, want %d (stdout %q stderr %q)",
					code, tc.wantCode, stdout, stderr)
			}
			if stderr != "" {
				t.Errorf("run stderr = %q, want empty", stderr)
			}
			for _, want := range tc.want {
				if !strings.Contains(stdout, want) {
					t.Errorf("run stdout missing %q:\n%s", want, stdout)
				}
			}
			if tc.name == "all-ok" && strings.Contains(stdout, "err") {
				t.Errorf("all-ok run rendered a refused event:\n%s", stdout)
			}
		})
	}
}

// TestRunloopRunDoorMultipleLoopsRefuses pins v1's one-loop-per-program rule:
// the door names every declared loop and refuses instead of choosing an
// undeclared interleaving.
func TestRunloopRunDoorMultipleLoopsRefuses(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateSecondLoopProgram)
	code, stdout, stderr := runCLI(t, "", "run", path)
	if code != 2 {
		t.Fatalf("run exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("run stdout = %q, want empty", stdout)
	}
	for _, want := range []string{"2 runloops", "`orders`", "`ledger`", "one loop per program"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
}

// TestRunloopBuildDoorLowers is the CS-2-ii flip: `build --events` now lowers
// the runloop to C — the emitter owns the loop main, the arm table, and the
// baked trace — and the binary's stdout is FULLY byte-identical to
// `run --events`. The per-event fuel is compared as bytes (no normalization):
// both tiers charge exactly 3 steps per handler (interp.invoke's one call-entry
// tick plus the two body ticks of `Result.ok(desk)`). Asserting the literal
// fuel 3 as well keeps a future equal-but-wrong regression from hiding behind
// the byte comparison.
func TestRunloopBuildDoorLowers(t *testing.T) {
	requireCCCLI(t)
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	events := writeEventsFor(t, path, runloopGateTrace)

	code, want, stderr := runCLI(t, "", "run", "--events", events, path)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	for _, line := range []string{"event: Placed ok fuel 3", "event: Paid ok fuel 3"} {
		if !strings.Contains(want, line) {
			t.Fatalf("run output missing %q:\n%s", line, want)
		}
	}

	out := filepath.Join(t.TempDir(), "orders.bin")
	code, stdout, stderr := runCLI(t, "", "build", "--events", events, path, "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("build stdout = %q, want empty", stdout)
	}
	got, err := exec.Command(out).Output()
	if err != nil {
		t.Fatalf("run compiled binary: %v", err)
	}
	if string(got) != want {
		t.Fatalf("runloop parity diverged:\n--- run --events ---\n%q\n--- compiled ---\n%q", want, got)
	}
}

// syncBuffer is a mutex-guarded writer for concurrently-produced stderr. The
// serve host, its runloop goroutine, and the stream reader all append while the
// test polls, so a plain bytes.Buffer would race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitForStderr polls a live stderr buffer until it contains want, failing the
// test when the deadline passes.
func waitForStderr(t *testing.T, buf *syncBuffer, want string, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		if strings.Contains(buf.String(), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stderr did not contain %q within %s:\n%s", want, limit, buf.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// appendEvents grows a JSONL stream file in place, exactly as a deployment
// appends durable input. It leaves any prior bytes untouched.
func appendEvents(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open events %s: %v", path, err)
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		t.Fatalf("append events %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close events %s: %v", path, err)
	}
}

// TestServeRunloopWithoutStreamRefuses pins the served-loop input contract: a
// declared runloop with no --loop-events would never receive an event, so the
// door refuses with E_RUNLOOP_RUNTIME and names the missing flag rather than
// inventing a default stream. The refusal happens in loadServe, before any
// socket binds.
func TestServeRunloopWithoutStreamRefuses(t *testing.T) {
	path := writeRepoProgram(t, "orders.belay", runloopGateGreenProgram, "--listen")
	code, stdout, stderr := runCLI(t, "", "serve", "--listen", "127.0.0.1:0", path)
	if code != 2 {
		t.Fatalf("serve exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("serve stdout = %q, want empty (a refusal is not a result)", stdout)
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stderr), &e); err != nil {
		t.Fatalf("serve stderr is not a diagnostic: %v\n%s", err, stderr)
	}
	if e.Code != belayerr.ERunloopRuntime {
		t.Fatalf("serve code = %s, want %s", e.Code, belayerr.ERunloopRuntime)
	}
	if !strings.Contains(e.Msg, "runloop `orders`") {
		t.Errorf("serve message = %q, want the runloop named", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "--loop-events") {
		t.Errorf("serve hints do not name --loop-events:\n%s", joined)
	}
	if !strings.Contains(joined, "JSONL") {
		t.Errorf("serve hints do not describe the JSONL stream shape:\n%s", joined)
	}
}

// TestServeHostsRunloop is the IT5-3b end-to-end pin: a checked green-loop
// program is loaded with a durable --loop-events stream, served on a real
// ephemeral listener, fed two JSONL event lines through the file, and stopped
// through the ctx-cancel (SIGINT) path. The loop handles both events live and
// the same drain/settle accounting `belay run` prints arrives on stderr.
//
// The post-Shutdown Offer assertion sits here because it needs a runtime that
// has actually settled; offering to the (now closed) inbox must report
// AdmissionStopped, never queue the event (IT5-3b's four-line seam).
func TestServeHostsRunloop(t *testing.T) {
	program := writeRepoProgram(t, "orders.belay", runloopGateGreenProgram, "--listen")
	// Start with an empty stream: the reader tails a file that grows, so the
	// two events are appended only after the host is listening.
	stream := writeEvents(t, "")

	var loadOut, loadErr bytes.Buffer
	rt, code := loadServe(oneSourceFile(program), program, serveConfig{
		seed:       1,
		fuel:       interp.DefaultFuel,
		world:      "demo",
		loopEvents: stream,
	}, &loadOut, &loadErr)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, loadErr.String())
	}
	defer rt.close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var progOut, log syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- rt.serve(ctx, ln, interp.SelfConfinement{}, &progOut, &log)
	}()

	// The host announces the bound listener, then boots the loop goroutine and
	// its stream reader.
	waitForStderr(t, &log, "serve: listening on http://", 5*time.Second)
	appendEvents(t, stream, runloopGateTrace)

	// The reader polls every serveLoopPollInterval; give it several ticks to
	// admit both lines before SIGINT. Admitted-but-unprocessed events are still
	// covered by the bounded drain, so this only has to beat the stop.
	time.Sleep(4 * serveLoopPollInterval)

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("serve exit = %d, want 0 (stderr %q)", code, log.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("serve did not return after cancel (stderr %q)", log.String())
	}

	got := log.String()
	for _, want := range []string{
		"serve: listening on http://",
		"loop: orders",
		"stream " + stream,
		"runloop: orders",
		"event: Placed ok",
		"event: Paid ok",
		"drained: ",
		"settled: 0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("serve stderr missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "did not settle within") {
		t.Errorf("loop did not settle before the harness bound:\n%s", got)
	}
	if progOut.String() != "" {
		t.Errorf("stdout carries non-program output:\n%s", progOut.String())
	}

	// (c) Post-Shutdown Offer: the settled inbox refuses admission.
	if adm := rt.loop.InboxQueue.Offer(interp.RawLoopEvent{Variant: "Placed"}); adm != interp.AdmissionStopped {
		t.Errorf("post-Shutdown Offer = %v, want AdmissionStopped", adm)
	}
}

// THE I6 TRACE PIN (design-concurrency §9.6, the B5-boundary item): the
// committed tracepin.Record is byte-identical whether events arrive SERIALly
// (the gym-mode RunLoop that commits records) or CONCURRENTLY (the serve-mode
// ServeLoop fed by the live inbox) in the same admission order. The inbox's
// push is mutex-serialized (loopinbox.go), so ADMISSION ORDER IS TRACE ORDER;
// this pin holds the door to it. The fold fixture is order-visible: Placed
// folds the payload into the state most-significant-first (open = open*10 +
// p), so the final state IS the admission order spelled in digits.

// runloopTraceFoldProgram is the order-visible fold fixture, the green
// IT5-1c shape with one handler edit. The fold keeps digits 1..6 distinct, so
// every admission order produces a different trace and a permutation check is
// exact.
const runloopTraceFoldProgram = `module orders exposing (boot, place, paid)

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(OrderDesk(open: desk.open * 10 + p))
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.err(DeskError.Busy)
}

runloop orders
  on inbox(OrderMsg)
  capacity 16
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// runloopTraceEvents builds the six distinct Placed payloads (digits 1..6).
func runloopTraceEvents() []interp.RawLoopEvent {
	events := make([]interp.RawLoopEvent, 0, 6)
	for p := 1; p <= 6; p++ {
		events = append(events, interp.RawLoopEvent{Variant: "Placed", Fields: map[string]any{"p": p}})
	}
	return events
}

// runloopRecordBytes encodes the committed-record bytes exactly as `belay pin`
// does (pin.go): one Event line per application event carrying its payload
// fields and the state digest after it, then the terminal final digest.
// Identical bytes ⇒ identical trace: variant order, payloads, per-event state,
// and the final fold all agree.
func runloopRecordBytes(t *testing.T, events []interp.RawLoopEvent, out interp.LoopOutcome) []byte {
	t.Helper()
	app := make([]interp.RawLoopEvent, 0, len(events))
	for _, ev := range events {
		if ev.Variant != "Shutdown" {
			app = append(app, ev)
		}
	}
	if len(app) != len(out.Events) || len(out.Events) != len(out.States) {
		t.Fatalf("pin accounting is not index-aligned: app=%d events=%d states=%d",
			len(app), len(out.Events), len(out.States))
	}
	rec := make([]tracepin.Event, len(app))
	for i, ev := range app {
		rec[i] = tracepin.Event{
			Index:   i,
			Variant: ev.Variant,
			Fields:  ev.Fields,
			State:   tracepin.StateDigest(interp.Render(out.States[i])),
		}
	}
	data, err := tracepin.Encode(rec, tracepin.StateDigest(interp.Render(out.State)))
	if err != nil {
		t.Fatalf("encode record: %v", err)
	}
	return data
}

// runloopOpenDigits reads the fold's `open` counter out of a rendered state,
// so the digits themselves are the admission-order witness.
func runloopOpenDigits(t *testing.T, rendered string) int64 {
	t.Helper()
	const marker = "OrderDesk{open: "
	i := strings.Index(rendered, marker)
	if i < 0 {
		t.Fatalf("rendered state %q does not carry the fold's open counter", rendered)
	}
	rest := rendered[i+len(marker):]
	end := strings.IndexByte(rest, '}')
	if end < 0 {
		t.Fatalf("rendered state %q is not a closed record", rendered)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(rest[:end]), 10, 64)
	if err != nil {
		t.Fatalf("rendered state %q does not carry an integer open counter", rendered)
	}
	return n
}

// loadFoldRuntime loads the fold program through the REAL serve door exactly
// as a served process would (a stream named, the loop's own gym built), so the
// concurrent legs run on the startServeLoop construction, not a stand-in.
func loadFoldRuntime(t *testing.T, path string) *serveRuntime {
	t.Helper()
	stream := writeEvents(t, "")
	var loadOut, loadErr bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{
		seed:       1,
		fuel:       interp.DefaultFuel,
		world:      "demo",
		loopEvents: stream,
	}, &loadOut, &loadErr)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, loadErr.String())
	}
	t.Cleanup(rt.close)
	return rt
}

// loopServeResult carries the loop outcome out of its goroutine.
type loopServeResult struct {
	out interp.LoopOutcome
	err error
}

// TestRunloopTraceAdmissionOrderEqualsTraceOrderUnderConcurrency is the
// equivalence pin, in two legs:
//
//   - CONTROLLED admission: every pusher is alive at once (concurrent
//     dispatch) and chained so the serialized pushes land in one chosen
//     order — the committed record is byte-identical to the serial gym-mode
//     record over that same order.
//   - UNCONTROLLED admission: the pushers race into the inbox and the mutex
//     decides the order — the arrival order read back out of the fold's own
//     states (each event folds one digit) is a permutation of the payloads,
//     and the serial trace over THAT order is byte-identical to the
//     concurrent trace. The trace is a pure function of the admission order;
//     no untraced choice (map iteration, goroutine scheduling, telemetry
//     ordering) can sneak into the record.
func TestRunloopTraceAdmissionOrderEqualsTraceOrderUnderConcurrency(t *testing.T) {
	path := writeRepoProgram(t, "orders.belay", runloopTraceFoldProgram, "--listen")
	events := runloopTraceEvents()

	// The serial reference: the gym-mode RunLoop on its own seed-1 gym, the
	// exact construction `belay pin` replays and commits from.
	serialRT := loadFoldRuntime(t, path)
	serialIn := interp.New(serialRT.prog, interp.NewGym(1, io.Discard), serialRT.opts)
	serialOut, serr := serialIn.RunLoop(serialRT.prog, serialRT.loop, events)
	if serr != nil {
		t.Fatalf("serial RunLoop: %v", serr)
	}
	serialRecord := runloopRecordBytes(t, events, serialOut)
	if d := runloopOpenDigits(t, interp.Render(serialOut.State)); d != 123456 {
		t.Fatalf("the serial fold over the digits 1..6 = %d, want 123456 (the order witness must be exact)", d)
	}

	// LEG 1 — controlled admission: concurrent pushers, chained order.
	rt1 := loadFoldRuntime(t, path)
	stop1 := make(chan struct{})
	done1 := make(chan loopServeResult, 1)
	go func() {
		// The startServeLoop construction: one Interp over the loop's own
		// Gym, owned by this one goroutine, live-popping the inbox.
		in := interp.New(rt1.prog, rt1.loopGym, rt1.opts)
		out, err := in.ServeLoop(rt1.prog, rt1.loop, rt1.loop.InboxQueue, stop1)
		done1 <- loopServeResult{out: out, err: err}
	}()

	// Every pusher is alive at once; pusher k waits until pusher k-1's Offer
	// RETURNED Admitted, so the mutex-serialized admissions land in the
	// chosen order while the dispatch itself is concurrent.
	n := len(events)
	ready := make(chan struct{})
	admitted := make([]chan struct{}, n+1)
	for i := range admitted {
		admitted[i] = make(chan struct{})
	}
	var wg sync.WaitGroup
	for k, ev := range events {
		wg.Add(1)
		go func(k int, ev interp.RawLoopEvent) {
			defer wg.Done()
			<-ready
			if k > 0 {
				<-admitted[k] // pusher k waits until pusher k-1's admission returned
			}
			if adm := rt1.loop.InboxQueue.Offer(ev); adm != interp.AdmissionAdmitted {
				t.Errorf("controlled pusher %d: Offer = %v, want Admitted", k, adm)
				return
			}
			close(admitted[k+1])
		}(k, ev)
	}
	close(ready) // all pushers released at once: concurrent dispatch begins
	wg.Wait()    // every Offer returned: all six admitted, in the chosen order
	close(stop1) // the harness's Shutdown: the same bounded drain and settle
	res1 := <-done1
	if res1.err != nil {
		t.Fatalf("controlled ServeLoop: %v", res1.err)
	}
	if got := runloopRecordBytes(t, events, res1.out); !bytes.Equal(got, serialRecord) {
		t.Fatalf("the concurrent trace diverged from the serial record under a controlled admission order:\nserial      = %q\nconcurrent  = %q", serialRecord, got)
	}
	if d := runloopOpenDigits(t, interp.Render(res1.out.State)); d != 123456 {
		t.Fatalf("the controlled concurrent fold = %d, want 123456 (the admission order was chained 1..6)", d)
	}

	// LEG 2 — uncontrolled admission: the pushers race into the inbox and the
	// mutex decides the order. Whatever order lands, the trace must be the
	// serial trace over exactly that order.
	rt2 := loadFoldRuntime(t, path)
	stop2 := make(chan struct{})
	done2 := make(chan loopServeResult, 1)
	go func() {
		in := interp.New(rt2.prog, rt2.loopGym, rt2.opts)
		out, err := in.ServeLoop(rt2.prog, rt2.loop, rt2.loop.InboxQueue, stop2)
		done2 <- loopServeResult{out: out, err: err}
	}()

	var start, wg2 sync.WaitGroup
	start.Add(n)
	for _, ev := range events {
		wg2.Add(1)
		go func(ev interp.RawLoopEvent) {
			defer wg2.Done()
			start.Done()
			start.Wait() // released at once: the inbox mutex decides
			if adm := rt2.loop.InboxQueue.Offer(ev); adm != interp.AdmissionAdmitted {
				t.Errorf("unchained Offer of %v = %v, want Admitted", ev.Fields, adm)
			}
		}(ev)
	}
	wg2.Wait()
	close(stop2)
	res2 := <-done2
	if res2.err != nil {
		t.Fatalf("unchained ServeLoop: %v", res2.err)
	}

	// The arrival order read back out of the fold: open_k = 10*open_{k-1}+p_k,
	// so p_k = open_k − 10·open_{k−1} and the digit deltas ARE the admission
	// order. Every event folds, so the reconstruction is total.
	order := make([]interp.RawLoopEvent, 0, len(res2.out.Events))
	seen := make(map[int64]bool, n)
	prev := int64(0)
	for i, st := range res2.out.States {
		d := runloopOpenDigits(t, interp.Render(st))
		p := d - 10*prev
		if p < 1 || p > int64(n) || seen[p] {
			t.Fatalf("the fold's digit delta at event %d = %d, want a fresh payload 1..%d (the trace stopped being a pure function of the admission order)", i, p, n)
		}
		seen[p] = true
		order = append(order, interp.RawLoopEvent{Variant: res2.out.Events[i].Variant, Fields: map[string]any{"p": int(p)}})
		prev = d
	}
	if len(order) != n {
		t.Fatalf("the concurrent loop handled %d events, want %d", len(order), n)
	}

	serialIn2 := interp.New(rt2.prog, interp.NewGym(1, io.Discard), rt2.opts)
	serialOut2, serr2 := serialIn2.RunLoop(rt2.prog, rt2.loop, order)
	if serr2 != nil {
		t.Fatalf("serial RunLoop over the reconstructed order: %v", serr2)
	}
	if got := runloopRecordBytes(t, order, res2.out); !bytes.Equal(got, runloopRecordBytes(t, order, serialOut2)) {
		t.Fatalf("the concurrent trace diverged from the serial trace over the reconstructed admission order:\nserial      = %q\nconcurrent  = %q", runloopRecordBytes(t, order, serialOut2), got)
	}
}

// runloopGateDBProgram is the ruling-5 fixture: the mapped go.sqlite foreign
// (declared without `trusted`, so no audit grant is owed for a fixture that
// never reaches a db verb) AND a declared runloop in one program.
// serveLoopPlan must refuse it: the loop's runtime is its own Gym and each Gym
// opens its own db client, so a served live loop would double-open the file.
const runloopGateDBProgram = `role Student
scope Student(id: Int) for Student

rows Students {
  name: String
  value: Int
}

foreign go.sqlite
  (op: String) -> Row
  engine: go.sqlite

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// TestServeLiveLoopWithMappedDBStillRefused is ruling 5's re-assert (the
// concurrency arc's I6): the db + live-loop refusal is a REGRESSION if it
// moves, not a feature. A program that declares a runloop AND maps the audited
// go.sqlite foreign refuses at load — before any socket opens, before any
// concurrency exists — because each Gym opens its own db client and a served
// loop would double-open the file. The concurrency arc widened NOTHING here.
func TestServeLiveLoopWithMappedDBStillRefused(t *testing.T) {
	program := writeRepoProgram(t, "orders.belay", runloopGateDBProgram, "--listen")
	bin := belayDBBinary(t)
	root := filepath.Dir(filepath.Dir(program))

	cfg := dbServeConfig(bin, filepath.Join(t.TempDir(), "app.sqlite"))
	cfg.secretsKeyFile = dbSealStore(t, root)
	cfg.loopEvents = writeEvents(t, "")

	var out, errText bytes.Buffer
	rt, code := loadServe(oneSourceFile(program), program, cfg, &out, &errText)
	if rt != nil {
		rt.close()
		t.Fatal("loadServe accepted a live loop over a mapped database")
	}
	if code != 2 {
		t.Fatalf("loadServe code = %d, want 2 (stderr %q)", code, errText.String())
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(errText.String()), &e); err != nil {
		t.Fatalf("stderr is not a diagnostic: %v\n%s", err, errText.String())
	}
	if e.Code != belayerr.ERunloopRuntime {
		t.Fatalf("code = %s, want %s", e.Code, belayerr.ERunloopRuntime)
	}
	if !strings.Contains(e.Msg, "cannot serve a live loop with a mapped database yet") {
		t.Errorf("message = %q, want the standing refusal", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "its own deterministic Gym") || !strings.Contains(joined, "second db client") || !strings.Contains(joined, "ScratchDB") {
		t.Errorf("hints do not state the double-open rule:\n%s", joined)
	}
}
