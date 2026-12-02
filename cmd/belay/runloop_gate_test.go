package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// runloopGateGreenProgram is the IT5-1c green-loop fixture copied from
// check/runloop_test.go so this door test is self-contained: a runloop with two
// variants, one arm each, a state record of durable values, a grant the demo
// world provides, and handlers returning `Result<state, _>`. Every check row
// passes, so this is exactly the program `run` executes (IT5-2b-iii) while
// build and serve keep their honest refusals.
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

// requireRunloopDoorRefusal asserts one refusing door emitted exactly the
// honest E_RUNLOOP_RUNTIME diagnostic for its own missing capability, naming
// the runloop.
func requireRunloopDoorRefusal(t *testing.T, door string, code int, stdout, stderr string) {
	t.Helper()
	if code != 2 {
		t.Fatalf("%s exit = %d, want 2 (stdout %q stderr %q)", door, code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("%s stdout = %q, want empty (a refusal is not a result)", door, stdout)
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stderr), &e); err != nil {
		t.Fatalf("%s stderr is not a diagnostic: %v\n%s", door, err, stderr)
	}
	if e.Code != belayerr.ERunloopRuntime {
		t.Fatalf("%s code = %s, want %s", door, e.Code, belayerr.ERunloopRuntime)
	}
	if !strings.Contains(e.Msg, "runloop `orders`") {
		t.Errorf("%s message = %q, want the runloop named", door, e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	switch door {
	case "build":
		for _, want := range []string{"the C tier does not compile runloops yet (the C-1 identity arc)", "`belay run --events <file>` is the green door"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s hints missing %q:\n%s", door, want, joined)
			}
		}
	case "serve":
		for _, want := range []string{"serve hosts runloops when the stream reader lands (IT5-3)", "`belay run --events <file>` is the green door"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s hints missing %q:\n%s", door, want, joined)
			}
		}
	default:
		t.Fatalf("unknown refusing door %q", door)
	}
}

// TestRunloopCheckDoorStaysGreen pins the shared gate: the check door evaluates
// the runloop rows and passes, so the build/serve refusals are not a check
// defect leaking out of the shared gate.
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
	events := writeEvents(t, runloopGateTrace)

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

// TestRunloopRunDoorWithoutEvents pins the documented no-trace behavior: init
// and the immediate empty drain run, with no per-event lines.
func TestRunloopRunDoorWithoutEvents(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	code, stdout, stderr := runCLI(t, "", "run", path)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stderr != "" {
		t.Errorf("run stderr = %q, want empty", stderr)
	}
	for _, want := range []string{"runloop: orders", "drained: 0", "settled: 0"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("run stdout missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "event:") {
		t.Errorf("no-trace run handled an event:\n%s", stdout)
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

// TestRunloopBuildDoorRefuses pins `build`: the C tier never lowers a runloop,
// so the door refuses after the shared gate and before lowering.
func TestRunloopBuildDoorRefuses(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	out := filepath.Join(t.TempDir(), "orders.bin")
	code, stdout, stderr := runCLI(t, "", "build", path, "-o", out)
	requireRunloopDoorRefusal(t, "build", code, stdout, stderr)
}

// TestRunloopServeDoorRefuses pins `serve`: the listener refuses after the
// shared gate, before any program loads, because the stream reader that feeds a
// served loop lands in IT5-3. The fixture sits in a repository whose human
// policy grants the governed `--listen` flag, so the runloop refusal is what
// the door reaches (an ungranted listen would stop earlier at E_POLICY).
func TestRunloopServeDoorRefuses(t *testing.T) {
	path := writeRepoProgram(t, "orders.belay", runloopGateGreenProgram, "--listen")
	code, stdout, stderr := runCLI(t, "", "serve", "--listen", "127.0.0.1:0", path)
	requireRunloopDoorRefusal(t, "serve", code, stdout, stderr)
}
