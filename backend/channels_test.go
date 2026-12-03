package backend

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// channelProgram is a checked, runnable channel program: it creates a buffered
// channel, sends, receives, and closes. `belay run` executes it; `belay build`
// must refuse it.
const channelProgram = `fn main(channels: ChanCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(2)
  let s: Result<Unit, ChanError> = channels.send(ch, 1)
  let c: Result<Unit, ChanError> = channels.close(ch)
  channels.recv(ch)
}
`

// TestEmitRejectsChannels pins the channel chain position. Channels are a later
// link than the C tier, so Emit refuses the program rather than emitting C
// whose semantics would diverge from `belay run`. This is also why the
// differential harness does not carry channel fixtures: there is no second
// implementation to compare against yet (the boundary test below substitutes).
func TestEmitRejectsChannels(t *testing.T) {
	f := parseFile(t, channelProgram)
	_, err := Emit([]byte(channelProgram), f, 1)
	if err == nil {
		t.Fatal("Emit accepted a channel program, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error type = %T, want *errors.Err", err)
	}
	if be.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want E_BUILD", be.Code)
	}
	joined := be.Msg + "\n" + strings.Join(be.Hints, "\n")
	for _, want := range []string{"later chain link", "channel use", "`belay run`"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestEmitRejectsChannelHelper pins that a channel used only by a helper (not
// the entry point) is still refused: the walk covers every declaration kind,
// so the boundary cannot be slipped by moving channels out of `main`.
func TestEmitRejectsChannelHelper(t *testing.T) {
	src := `fn drain(channels: ChanCapability, ch: chan<Int>) -> Result<Int, ChanError>
{
  channels.recv(ch)
}

fn main(channels: ChanCapability) -> Int
{
  0
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	if err == nil {
		t.Fatal("Emit accepted a program with a channel-typed helper, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok || be.Code != belayerr.EBuild {
		t.Fatalf("error = %v, want E_BUILD", err)
	}
}

// spawnProgram is a checked, runnable task program: it spawns a named task and
// joins it. `belay run` executes it; `belay build` must refuse it.
const spawnProgram = `fn worker(n: Int) -> Int
{
  n
}

fn main(spawner: SpawnCapability) -> TaskStatus
{
  let t: task = spawner.spawn("worker", 21)
  spawner.poll(t)
}
`

// TestEmitRejectsTasks pins the task chain position. The deterministic task
// scheduler is a later link than the C tier, so Emit refuses the program rather
// than emitting C whose concurrency semantics would diverge from `belay run`.
func TestEmitRejectsTasks(t *testing.T) {
	f := parseFile(t, spawnProgram)
	_, err := Emit([]byte(spawnProgram), f, 1)
	if err == nil {
		t.Fatal("Emit accepted a task program, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error type = %T, want *errors.Err", err)
	}
	if be.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want E_BUILD", be.Code)
	}
	joined := be.Msg + "\n" + strings.Join(be.Hints, "\n")
	for _, want := range []string{"later chain link", "task use", "`belay run`"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestEmitRejectsTaskHelper pins that a task mentioned only in a helper is still
// refused: the walk covers every declaration kind, so the boundary cannot be
// slipped by moving the task out of `main`.
func TestEmitRejectsTaskHelper(t *testing.T) {
	src := `fn helper(t: task) -> Int
{
  0
}

fn main() -> Int
{
  0
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	if err == nil {
		t.Fatal("Emit accepted a program with a task-typed helper, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok || be.Code != belayerr.EBuild {
		t.Fatalf("error = %v, want E_BUILD", err)
	}
	if !strings.Contains(strings.Join(be.Hints, "\n"), "helper") {
		t.Errorf("diagnostic does not name the helper:\n%s", strings.Join(be.Hints, "\n"))
	}
}

// TestEmitRejectsRealFSWorld pins the declared-root chain position. A world
// that declares fs_root promises root-confined filesystem authority; the C
// runtime has no such confinement, so Emit refuses rather than emitting C with
// wider authority than `belay run --fs-real`. Confining a child is not
// confining the program, and the refusal says exactly that.
func TestEmitRejectsRealFSWorld(t *testing.T) {
	src := `world local {
  fs_root: "./data"
  capability FsCapability: FsRead
}

fn main(fs: FsRead) -> Bool
{
  fs.exists("/x")
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	if err == nil {
		t.Fatal("Emit accepted an fs_root world, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error type = %T, want *errors.Err", err)
	}
	if be.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want E_BUILD", be.Code)
	}
	joined := be.Msg + "\n" + strings.Join(be.Hints, "\n")
	for _, want := range []string{
		"later chain link",
		"fs_root",
		"confining a child is not confining the program",
		"`belay run`",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}
