package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// hasHintContains reports whether any hint contains substr. Diagnostics grow
// richer over time, so the spawn tests pin the repair sentence rather than the
// exact hint list.
func hasHintContains(e *belayerr.Err, substr string) bool {
	for _, h := range e.Hints {
		if strings.Contains(h, substr) {
			return true
		}
	}
	return false
}

// TestSpawnChecksClean pins the happy path: a task receives a capability, a
// channel, and a value; spawn returns `task` and poll returns `TaskStatus`.
// This is the shape that makes a task able to communicate: its channel arrives
// as an ordinary argument (there are no globals).
func TestSpawnChecksClean(t *testing.T) {
	res := checkSource(t, `fn worker(channels: ChanCapability, ch: chan<Int>, n: Int) -> Int
{
  let s: Result<Unit, ChanError> = channels.send(ch, n)
  n
}

fn main(channels: ChanCapability, spawner: SpawnCapability) -> TaskStatus
{
  let ch: chan<Int> = channels.new(0)
  let t: task = spawner.spawn("worker", channels, ch, 1)
  spawner.poll(t)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("clean spawn errors = %v, want none", res.Errors)
	}
}

// TestSpawnNameMustBeLiteral pins fail-closed resolution: a computed name
// cannot be type-checked against the task's signature, so it is E_TYPE.
func TestSpawnNameMustBeLiteral(t *testing.T) {
	res := checkSource(t, `fn worker(n: Int) -> Int
{
  n
}

fn main(spawner: SpawnCapability, name: String) -> task
{
  spawner.spawn(name, 1)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("computed spawn name errors = %v, want E_TYPE", res.Errors)
	}
	if !hasHintContains(errs[0], "the name must be a literal") {
		t.Errorf("hints = %v, want the literal repair", errs[0].Hints)
	}
}

// TestSpawnUnknownName pins content resolution: a literal that names no fn is
// E_TYPE with candidates, never a deferred runtime surprise.
func TestSpawnUnknownName(t *testing.T) {
	res := checkSource(t, `fn worker(n: Int) -> Int
{
  n
}

fn main(spawner: SpawnCapability) -> task
{
  spawner.spawn("workr", 1)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("unknown spawn name errors = %v, want E_TYPE", res.Errors)
	}
	if !hasHintContains(errs[0], "did you mean `worker`?") {
		t.Errorf("hints = %v, want the did-you-mean candidate", errs[0].Hints)
	}
}

// TestSpawnArityMismatch pins positional arity against the task's own
// declaration, not the documentation-shaped `spawn(name: String)`.
func TestSpawnArityMismatch(t *testing.T) {
	res := checkSource(t, `fn worker(a: Int, b: Int) -> Int
{
  a + b
}

fn main(spawner: SpawnCapability) -> task
{
  spawner.spawn("worker", 1)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("spawn arity errors = %v, want E_TYPE", res.Errors)
	}
	if !hasHintContains(errs[0], "task `worker` declares:") {
		t.Errorf("hints = %v, want the task signature", errs[0].Hints)
	}
}

// TestSpawnArgumentTypeMismatch pins positional typing: the second argument is
// checked against `b: Int`, not accepted as an opaque capability call.
func TestSpawnArgumentTypeMismatch(t *testing.T) {
	res := checkSource(t, `fn worker(a: Int, b: Int) -> Int
{
  a + b
}

fn main(spawner: SpawnCapability) -> task
{
  spawner.spawn("worker", 1, "two")
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("spawn argument errors = %v, want E_TYPE", res.Errors)
	}
	// The reported mismatch must be the SECOND argument (`Int`), which is what
	// proves the arguments are checked positionally against the task.
	if !strings.Contains(errs[0].Msg, "want Int") || !strings.Contains(errs[0].Msg, "got String") {
		t.Errorf("message = %q, want the second argument typed against `Int`", errs[0].Msg)
	}
}

// TestSpawnTaintSink pins that the task boundary is a taint sink like any
// other declared parameter: a Tainted<String> cannot be spawned into a clean
// String parameter, which would launder it inside the task.
func TestSpawnTaintSink(t *testing.T) {
	res := checkSource(t, `fn worker(s: String) -> Int
{
  s.len()
}

fn main(spawner: SpawnCapability, t: Tainted<String>) -> task
{
  spawner.spawn("worker", t)
}
`)
	errs := resultErrorsWithCode(res, belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("tainted spawn errors = %d, want exactly 1 E_TAINT: %v", len(errs), res.Errors)
	}
	if !hasHintContains(errs[0], "argument 1 to task `worker`") {
		t.Errorf("hints = %v, want the spawn argument named", errs[0].Hints)
	}
}

// TestSpawnTaintedParameterHonest pins the other direction: a task declared to
// accept Tainted<String> is honest, and the wrapper survives into the task.
func TestSpawnTaintedParameterHonest(t *testing.T) {
	res := checkSource(t, `fn worker(t: Tainted<String>) -> Unit
{
}

fn main(spawner: SpawnCapability, t: Tainted<String>) -> task
{
  spawner.spawn("worker", t)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("tainted-parameter spawn errors = %v, want none", res.Errors)
	}
}

// TestSpawnRejectsGenericTask pins the monomorphic rule: a task has no type
// arguments to infer, so a generic fn is refused at check time.
func TestSpawnRejectsGenericTask(t *testing.T) {
	res := checkSource(t, `fn identity<T>(x: T) -> T
{
  x
}

fn main(spawner: SpawnCapability) -> task
{
  spawner.spawn("identity", 1)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("generic spawn errors = %v, want E_TYPE", res.Errors)
	}
	if !hasHintContains(errs[0], "no type arguments to infer") {
		t.Errorf("hints = %v, want the monomorphic repair", errs[0].Hints)
	}
}

// TestPollNeedsTaskHandle pins poll's argument type: only a task handle is
// joinable.
func TestPollNeedsTaskHandle(t *testing.T) {
	res := checkSource(t, `fn main(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("worker", 1)
  let s: TaskStatus = spawner.poll(7)
  0
}

fn worker(n: Int) -> Int
{
  n
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("poll non-task errors = %v, want E_TYPE", res.Errors)
	}
	if !hasHintContains(errs[0], "takes a handle returned by") {
		t.Errorf("hints = %v, want the handle repair", errs[0].Hints)
	}
}

// TestSpawnTaskTypesAreKnown pins that `task` and `TaskStatus` are Base types:
// a signature or annotation may name them without a project declaration.
func TestSpawnTaskTypesAreKnown(t *testing.T) {
	res := checkSource(t, `fn f(t: task) -> TaskStatus
{
  spawner.poll(t)
}
`)
	// The body is intentionally invalid (no `spawner`); what matters is that
	// the signature names resolve, so no E_UNKNOWN_TYPE is reported.
	for _, e := range res.Errors {
		if e.Code == belayerr.EUnknownType {
			t.Fatalf("task/TaskStatus reported as unknown types: %v", e)
		}
	}
	joined := ""
	for _, e := range res.Errors {
		joined += e.Msg + "\n"
	}
	if strings.Contains(joined, "unknown type") {
		t.Fatalf("task types unresolved: %v", res.Errors)
	}
}

// TestSpawnCrossFileAllowed pins MF-2/D-MF-5: a task declared in another
// module resolves through the shared dictionary and checks clean. Cross-file
// spawn is a positive case now, not a one-file refusal.
func TestSpawnCrossFileAllowed(t *testing.T) {
	p := loadProject([]check.Source{
		{Name: "tasks.belay", Src: []byte(`module tasks exposing (worker)

fn worker(n: Int) -> Int
{
  n
}
`)},
		{Name: "main.belay", Src: []byte(`module main exposing (main)

use tasks

fn main(spawner: SpawnCapability) -> task
{
  spawner.spawn("worker", 1)
}
`)},
	})
	if errs := errorsWithCode(p.AllErrors(), belayerr.EPrivate); len(errs) != 0 {
		t.Fatalf("cross-file spawn E_PRIVATE = %v, want none", errs)
	}
	found := false
	for _, rc := range p.Summary.Calls {
		if rc.Call.Callee == "worker" && rc.Kind == check.CalleeFunction && rc.Target == "worker" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cross-file spawn did not resolve to the project task: %+v", p.Summary.Calls)
	}
}

// TestSpawnCrossFilePrivateRefused: exposure still governs a cross-module
// spawn. A task that is not exposed is E_PRIVATE with the expose repair.
func TestSpawnCrossFilePrivateRefused(t *testing.T) {
	p := loadProject([]check.Source{
		{Name: "tasks.belay", Src: []byte(`module tasks exposing ()

fn worker(n: Int) -> Int
{
  n
}
`)},
		{Name: "main.belay", Src: []byte(`module main exposing (main)

use tasks

fn main(spawner: SpawnCapability) -> task
{
  spawner.spawn("worker", 1)
}
`)},
	})
	if errs := errorsWithCode(p.AllErrors(), belayerr.EPrivate); len(errs) != 1 {
		t.Fatalf("cross-file private spawn E_PRIVATE = %v, want 1", p.AllErrors())
	}
}
