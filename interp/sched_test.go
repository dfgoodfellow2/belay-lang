package interp

import (
	"io"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestSpawnRunToCompletion pins the basic scheduler shape: spawn enqueues a
// named task, poll joins it, and a task that returns becomes TaskStatus.ok.
// The spawned value is not returned through the status — a task's payload goes
// over a channel — so the handle's job is the lifecycle.
func TestSpawnRunToCompletion(t *testing.T) {
	src := `fn worker(n: Int) -> Int
{
  n * 2
}

fn main(spawner: SpawnCapability) -> TaskStatus
{
  let t: task = spawner.spawn("worker", 21)
  spawner.poll(t)
}
`
	res := runSource(t, src, 5, Options{})
	if res.err != nil {
		t.Fatalf("run: %s", res.err.Error())
	}
	if got := Render(res.val); got != "TaskStatus.ok" {
		t.Fatalf("final = %s, want TaskStatus.ok", got)
	}
}

// TestSpawnDeterministicAcrossRuns pins the core claim: the same program and
// seed produce the same output, byte for byte. Two tasks print; the pick order
// is seeded, so a run is reproducible even though the interleaving is not the
// declaration order.
func TestSpawnDeterministicAcrossRuns(t *testing.T) {
	src := `fn a(out: PrintCapability) -> Int
{
  let u: Unit = out.print("a")
  1
}

fn b(out: PrintCapability) -> Int
{
  let u: Unit = out.print("b")
  2
}

fn main(spawner: SpawnCapability, out: PrintCapability) -> Int
{
  let ta: task = spawner.spawn("a", out)
  let tb: task = spawner.spawn("b", out)
  let sa: TaskStatus = spawner.poll(ta)
  let sb: TaskStatus = spawner.poll(tb)
  0
}
`
	first := runSource(t, src, 11, Options{})
	if first.err != nil {
		t.Fatalf("run: %s", first.err.Error())
	}
	for i := 0; i < 4; i++ {
		again := runSource(t, src, 11, Options{})
		if again.err != nil {
			t.Fatalf("run %d: %s", i, again.err.Error())
		}
		if again.out != first.out {
			t.Fatalf("run %d output = %q, want reproducible %q", i, again.out, first.out)
		}
		if Render(again.val) != Render(first.val) {
			t.Fatalf("run %d value = %s, want %s", i, Render(again.val), Render(first.val))
		}
	}
	// Both tasks ran: the run is not cut short by the main task returning.
	if !strings.Contains(first.out, "a\n") || !strings.Contains(first.out, "b\n") {
		t.Fatalf("output = %q, want both task prints", first.out)
	}
}

// TestSpawnCrashIsValue pins rule 10: a failure inside a spawned task is a
// VALUE the poll observes, not interpreter death. The main task keeps running
// and reports the crashed status with the task's diagnostic.
func TestSpawnCrashIsValue(t *testing.T) {
	src := `fn boom(n: Int) -> Int
{
  n / (n - 1)
}

fn main(spawner: SpawnCapability) -> TaskStatus
{
  let t: task = spawner.spawn("boom", 1)
  spawner.poll(t)
}
`
	res := runSource(t, src, 3, Options{})
	if res.err != nil {
		t.Fatalf("a crash in a spawned task must be a value, got run error: %s", res.err.Error())
	}
	got := Render(res.val)
	if !strings.HasPrefix(got, "TaskStatus.crashed(") || !strings.Contains(got, "division by zero") {
		t.Fatalf("final = %s, want TaskStatus.crashed(\"division by zero\")", got)
	}
}

// TestSpawnUnobservedCrashFailsRun pins the fail-closed end-of-run check: a
// crash nobody polled is never silently green.
func TestSpawnUnobservedCrashFailsRun(t *testing.T) {
	src := `fn boom(n: Int) -> Int
{
  n / (n - 1)
}

fn main(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("boom", 1)
  0
}
`
	res := runSource(t, src, 3, Options{})
	if res.err == nil {
		t.Fatal("an unobserved task crash must fail the run")
	}
	joined := res.err.Msg + "\n" + strings.Join(res.err.Hints, "\n")
	if !strings.Contains(joined, "never observed") {
		t.Fatalf("diagnostic = %q, want an unobserved-crash message", joined)
	}
	if !strings.Contains(joined, "spawn.poll") {
		t.Fatalf("diagnostic = %q, want the poll repair hint", joined)
	}
}

// TestSpawnUnknownNameFailsClosed pins spawn's name resolution: a name with no
// same-file function is a call-site runtime error, not a task that does
// nothing.
func TestSpawnUnknownNameFailsClosed(t *testing.T) {
	src := `fn main(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("nope", 1)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("spawn of an unknown function succeeded")
	}
	if !strings.Contains(res.err.Msg, "no function named `nope`") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

// TestSpawnArityFailsClosed pins the runtime arity check: the checker rejects
// a bad spawn, but a direct call still refuses to bind the wrong number of
// arguments.
func TestSpawnArityFailsClosed(t *testing.T) {
	src := `fn worker(a: Int, b: Int) -> Int
{
  a + b
}

fn main(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("worker", 1)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("spawn with the wrong arity succeeded")
	}
	if !strings.Contains(res.err.Msg, "expects 2 argument(s), got 1") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

// TestPollForgedHandleFailsClosed pins task-handle identity, mirroring the
// channel rule: an id the run never issued is a runtime error.
func TestPollForgedHandleFailsClosed(t *testing.T) {
	src := `fn main(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("worker", 1)
  let s: TaskStatus = spawner.poll(t)
  0
}

fn worker(n: Int) -> Int
{
  n
}
`
	// Exercise the gym directly with a fabricated handle.
	prog := loadSource(t, src)
	gym := NewGym(1, nil)
	in := New(prog, gym, Options{})
	cv, ok := gym.CapabilityFor(capType("SpawnCapability"), "spawner").(CapValue)
	if !ok || cv.Cap == nil {
		t.Fatal("no spawn capability handle")
	}
	_, err := cv.Cap.Call(in, "poll", []Value{TaskValue{ID: 99}}, 1, 1)
	if err == nil {
		t.Fatal("poll on a forged handle succeeded")
	}
	if !strings.Contains(err.Msg, "not live") {
		t.Fatalf("message = %q, want a not-live diagnostic", err.Msg)
	}

}

// TestUnbufferedSendThenRecv pins one rendezvous order: a receiver parks first,
// a spawned sender hands its value straight to it, and the receiver's Value is
// the sent one.
func TestUnbufferedSendThenRecv(t *testing.T) {
	src := `fn producer(channels: ChanCapability, ch: chan<Int>, n: Int) -> Int
{
  let s: Result<Unit, ChanError> = channels.send(ch, n)
  n
}

fn main(channels: ChanCapability, spawner: SpawnCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(0)
  let t: task = spawner.spawn("producer", channels, ch, 42)
  channels.recv(ch)
}
`
	res := runSource(t, src, 7, Options{})
	if res.err != nil {
		t.Fatalf("run: %s", res.err.Error())
	}
	if got := Render(res.val); got != "Result.ok(42)" {
		t.Fatalf("final = %s, want Result.ok(42)", got)
	}
}

// TestUnbufferedSendParksFirst pins the other rendezvous order: the sender
// runs first, parks, the receiver takes the parked value, and the sender
// resumes when the pump unwinds. The main task is the sender and the spawned
// task is the receiver, so the park happens before any pick.
func TestUnbufferedSendParksFirst(t *testing.T) {
	src := `fn receiver(channels: ChanCapability, ch: chan<Int>) -> Result<Int, ChanError>
{
  channels.recv(ch)
}

fn main(channels: ChanCapability, spawner: SpawnCapability) -> Result<Unit, ChanError>
{
  let ch: chan<Int> = channels.new(0)
  let b: task = spawner.spawn("receiver", channels, ch)
  let s: Result<Unit, ChanError> = channels.send(ch, 7)
  let sb: TaskStatus = spawner.poll(b)
  s
}
`
	res := runSource(t, src, 9, Options{})
	if res.err != nil {
		t.Fatalf("run: %s", res.err.Error())
	}
	if got := Render(res.val); got != "Result.ok(())" {
		t.Fatalf("final = %s, want Result.ok(()) (the rendezvous delivered)", got)
	}
}

// TestUnbufferedCloseWakesWaiter pins close's wake rule: a task parked on a
// rendezvous that never arrives is released with ChanError.closed, so a close
// is never a silent drop and never a hang.
func TestUnbufferedCloseWakesWaiter(t *testing.T) {
	src := `fn stranded(channels: ChanCapability, ch: chan<Int>) -> Result<Int, ChanError>
{
  channels.recv(ch)
}

fn closer(channels: ChanCapability, ch: chan<Int>) -> Int
{
  let c: Result<Unit, ChanError> = channels.close(ch)
  1
}

fn main(channels: ChanCapability, spawner: SpawnCapability) -> TaskStatus
{
  let ch: chan<Int> = channels.new(0)
  let a: task = spawner.spawn("stranded", channels, ch)
  let b: task = spawner.spawn("closer", channels, ch)
  spawner.poll(a)
}
`
	// The stranded receiver parks; poll pumps the closer, which closes the
	// channel and wakes the receiver with `closed`; the run ends.
	res := runSource(t, src, 2, Options{})
	if res.err != nil {
		t.Fatalf("run: %s (a close must wake the waiter, not deadlock)", res.err.Error())
	}
	if got := Render(res.val); got != "TaskStatus.ok" {
		t.Fatalf("final = %s, want TaskStatus.ok", got)
	}
}

// TestUnbufferedDeadlock pins fail-closed scheduling: a rendezvous with no peer
// and nothing ready is E_DEADLOCK, never a hang.
func TestUnbufferedDeadlock(t *testing.T) {
	src := `fn main(channels: ChanCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(0)
  channels.recv(ch)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("an unpeered rendezvous succeeded")
	}
	if res.err.Code != belayerr.EDeadlock {
		t.Fatalf("code = %s, want E_DEADLOCK", res.err.Code)
	}
	if !strings.Contains(res.err.Msg, "deadlock") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

// TestFuelChargedAcrossTasks pins the shared budget: a spawned task's steps
// count against the run's fuel, and exhaustion aborts the run (it is a guard,
// not a task crash value).
func TestFuelChargedAcrossTasks(t *testing.T) {
	src := `fn spin(n: Int) -> Int
{
  spin(n)
}

fn main(spawner: SpawnCapability) -> TaskStatus
{
  let t: task = spawner.spawn("spin", 1)
  spawner.poll(t)
}
`
	res := runSource(t, src, 1, Options{Fuel: 600})
	if res.err == nil {
		t.Fatal("a spawning recursion exhausted no fuel")
	}
	if res.err.Code != belayerr.EFuel {
		t.Fatalf("code = %s, want E_FUEL", res.err.Code)
	}
}

// TestSpawnDoesNotPreempt pins the documented spawn rule: the body starts at
// the next pick, so a print after spawn runs BEFORE the task's print when the
// main task never blocks.
func TestSpawnDoesNotPreempt(t *testing.T) {
	src := `fn worker(out: PrintCapability) -> Int
{
  let u: Unit = out.print("task")
  1
}

fn main(spawner: SpawnCapability, out: PrintCapability) -> Int
{
  let t: task = spawner.spawn("worker", out)
  let u: Unit = out.print("main")
  0
}
`
	res := runSource(t, src, 4, Options{})
	if res.err != nil {
		t.Fatalf("run: %s", res.err.Error())
	}
	if res.out != "main\ntask\n" {
		t.Fatalf("output = %q, want main before the spawned task", res.out)
	}
}

// TestSpawnCopiesArguments is the task half of the memory-arc milestone ①
// copy-on-boundary rule: the task table retains its own clone of the spawn
// arguments, so mutating the caller's value after spawn cannot reach the task.
func TestSpawnCopiesArguments(t *testing.T) {
	g := NewGym(1, io.Discard)
	in := New(nil, g, Options{})
	program := &RowValue{Fields: map[string]Value{
		"name":  StringValue("First"),
		"items": ListValue{StringValue("a")},
	}}
	in.newTask("worker", nil, []Value{program}, 1, 1)
	if len(in.tasks) != 1 {
		t.Fatalf("tasks = %d, want 1", len(in.tasks))
	}
	program.Fields["name"] = StringValue("Mutated")
	program.Fields["items"].(ListValue)[0] = StringValue("mutated")

	got, ok := in.tasks[0].args[0].(*RowValue)
	if !ok {
		t.Fatalf("task arg = %T, want *RowValue", in.tasks[0].args[0])
	}
	if name := got.Fields["name"]; name != StringValue("First") {
		t.Fatalf("task arg name = %v, want First (task table aliased the caller's value)", name)
	}
	items, ok := got.Fields["items"].(ListValue)
	if !ok || len(items) == 0 || items[0] != StringValue("a") {
		t.Fatalf("task arg items = %v, want [\"a\"] (task table aliased the caller's slice)", got.Fields["items"])
	}
}
