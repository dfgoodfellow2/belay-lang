package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// runloopGateGreenProgram is the IT5-1c green-loop fixture copied from
// check/runloop_test.go so this door test is self-contained: a runloop with two
// variants, one arm each, a state record of durable values, a grant the demo
// world provides, and handlers returning `Result<state, _>`. Every check row
// passes, so this is exactly the program the runtime doors must refuse (IT5-1d)
// while `check` stays green.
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

// requireRunloopRuntimeRefusal asserts one door refused the green runloop with
// exactly the honest E_RUNLOOP_RUNTIME diagnostic, naming the runloop.
func requireRunloopRuntimeRefusal(t *testing.T, door string, code int, stdout, stderr string) {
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
	for _, want := range []string{"`belay check` is the only green door", "IT5-2"} {
		if !strings.Contains(joined, want) {
			t.Errorf("%s hints missing %q:\n%s", door, want, joined)
		}
	}
}

// TestRunloopCheckDoorStaysGreen pins the other half of IT5-1d: the check door
// evaluates the runloop rows and passes, so the refusal is not a check defect
// leaking into the shared gate.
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

// TestRunloopRunDoorRefuses pins `run`: a check-clean runloop has no interpreter
// runtime until IT5-2, so the door refuses after the shared gate rather than
// executing a declaration with no semantics.
func TestRunloopRunDoorRefuses(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	code, stdout, stderr := runCLI(t, "", "run", path)
	requireRunloopRuntimeRefusal(t, "run", code, stdout, stderr)
}

// TestRunloopBuildDoorRefuses pins `build`: the backend never lowers a runloop.
// The refusal is the door's own, after the shared gate and before lowering, so
// a native binary with no runtime cannot be produced.
func TestRunloopBuildDoorRefuses(t *testing.T) {
	path := writeTemp(t, "orders.belay", runloopGateGreenProgram)
	out := filepath.Join(t.TempDir(), "orders.bin")
	code, stdout, stderr := runCLI(t, "", "build", path, "-o", out)
	requireRunloopRuntimeRefusal(t, "build", code, stdout, stderr)
}

// TestRunloopServeDoorRefuses pins `serve`: the listener refuses after the
// shared gate, before any program loads, so a served runloop cannot start with
// no semantics. The fixture sits in a repository whose human policy grants the
// governed `--listen` flag, so the runloop refusal is what the door reaches
// (an ungranted listen would stop earlier at E_POLICY for a different reason).
func TestRunloopServeDoorRefuses(t *testing.T) {
	path := writeRepoProgram(t, "orders.belay", runloopGateGreenProgram, "--listen")
	code, stdout, stderr := runCLI(t, "", "serve", "--listen", "127.0.0.1:0", path)
	requireRunloopRuntimeRefusal(t, "serve", code, stdout, stderr)
}
