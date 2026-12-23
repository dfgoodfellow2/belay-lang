package interp

import (
	"io"
	"strings"
	"sync"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// This file is the B1 verification of the concurrency arc's I1 (the gym
// split): the interpreter whose pump runs tasks is per-request, threaded
// through Capability.Call, never read from a gym back-pointer. Before I1 the
// gym carried `in *Interp` and every `interp.New` overwrote it (SetInterp,
// last-writer-wins), so under a concurrent serve a spawned task could pump
// through the WRONG request's interpreter. These tests pin the split from both
// sides: the deterministic threading pin (one gym, two interpreters — the pump
// charges the interpreter the call was threaded through, never the other) and
// the concurrent two-goroutine fixture (two full runs pumping at once under
// -race, each reaching its own interpreter).

// spawnRendezvousSrc is the rendezvous fixture: main spawns a producer and
// recvs on an unbuffered channel, so the recv parks and the pump must run the
// spawned sender through the SAME interpreter that called recv.
const spawnRendezvousSrc = `fn producer(channels: ChanCapability, ch: chan<Int>, n: Int) -> Int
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

// TestSpawnPumpChargesItsThreadingInterpreter is the B1 regression pin. One
// gym, two interpreters — the exact shape a concurrent serve creates (two
// `interp.New` over one shared gym). A spawn + poll driven through interp A
// must pump through A: the worker's run charges A's step counter and leaves B
// untouched. Before the split (the `gym.in` back-pointer, last SetInterp
// wins), this exact drive pumped through B — the pin fails on the old shape
// and passes on the threaded one.
func TestSpawnPumpChargesItsThreadingInterpreter(t *testing.T) {
	prog := loadSource(t, spawnRendezvousSrc)
	gym := NewGym(1, io.Discard)
	inA := New(prog, gym, Options{})
	inB := New(prog, gym, Options{})

	cv, ok := gym.CapabilityFor(capType("SpawnCapability"), "spawner").(CapValue)
	if !ok || cv.Cap == nil {
		t.Fatal("no spawn capability handle")
	}
	chans, ok := gym.CapabilityFor(capType("ChanCapability"), "channels").(CapValue)
	if !ok || chans.Cap == nil {
		t.Fatal("no chan capability handle")
	}
	// The direct Call bypasses the entry binder: the task's arguments are the
	// already-evaluated bindings, so the capability and a buffered channel
	// (one the pump can settle the worker on without a parked receiver) ride
	// positionally after the task's name.
	chv, err := chans.Cap.Call(inA, "new", []Value{IntValue(3)}, 1, 1)
	if err != nil {
		t.Fatalf("chan.new through A: %s", err.Error())
	}
	tv, err := cv.Cap.Call(inA, "spawn", []Value{StringValue("producer"), chans, chv, IntValue(42)}, 1, 1)
	if err != nil {
		t.Fatalf("spawn through A: %s", err.Error())
	}
	st, err := cv.Cap.Call(inA, "poll", []Value{tv}, 1, 1)
	if err != nil {
		t.Fatalf("poll through A: %s", err.Error())
	}
	if got := Render(st); got != "TaskStatus.ok" {
		t.Fatalf("task status = %s, want TaskStatus.ok (the pump ran the worker)", got)
	}
	// The pump charged the interpreter it was threaded through.
	if inA.Steps() == 0 {
		t.Fatal("interp A pumped zero steps — the pump did not run through A")
	}
	if inB.Steps() != 0 {
		t.Fatalf("interp B charged %d steps — the pump leaked to the wrong interpreter", inB.Steps())
	}
}

// TestNilInterpRefusesThePump pins the nil backstop: a capability call with no
// interpreter still refuses the suspension path with the same diagnostic the
// old nil `gym.in` check produced — a pump is never reachable without a
// threaded interpreter to run it on.
func TestNilInterpRefusesThePump(t *testing.T) {
	prog := loadSource(t, spawnRendezvousSrc)
	gym := NewGym(1, io.Discard)
	New(prog, gym, Options{})
	cv, ok := gym.CapabilityFor(capType("SpawnCapability"), "spawner").(CapValue)
	if !ok || cv.Cap == nil {
		t.Fatal("no spawn capability handle")
	}
	if _, err := cv.Cap.Call(nil, "poll", []Value{TaskValue{ID: 1}}, 1, 1); err == nil {
		t.Fatal("poll with a nil interpreter succeeded")
	} else if !strings.Contains(err.Msg, "needs the running scheduler") {
		t.Fatalf("message = %q, want the no-scheduler diagnostic", err.Msg)
	}
}

// TestConcurrentRunsPumpTheirOwnInterpreter is the plan's two-goroutine
// fixture: two full request-shaped runs — each its own gym, sharing the
// load-immutable program the way the serve door shares `rt.prog` — run at the
// same time, each spawning a task and pumping a rendezvous through its own
// interpreter. Each run's outcome and step charge are its own; under
// `-race` the fixture is the catching gate for any pump state still reachable
// through a shared field.
func TestConcurrentRunsPumpTheirOwnInterpreter(t *testing.T) {
	prog := loadSource(t, spawnRendezvousSrc)

	type outcome struct {
		val   Value
		err   *belayerr.Err
		steps int
	}
	const runs = 4
	results := make(chan outcome, runs)
	var wg sync.WaitGroup
	for i := 0; i < runs; i++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			// One request's world: a fresh gym and a fresh interpreter over the
			// shared, load-immutable program. No run touches another's pump.
			gym := NewGym(seed, io.Discard)
			in := New(prog, gym, Options{})
			v, rerr := in.RunEntry()
			results <- outcome{val: v, err: rerr, steps: in.Steps()}
		}(int64(11 + i))
	}
	wg.Wait()
	close(results)

	seen := 0
	for res := range results {
		seen++
		if res.err != nil {
			t.Fatalf("concurrent run: %s", res.err.Error())
		}
		if got := Render(res.val); got != "Result.ok(42)" {
			t.Fatalf("concurrent run final = %s, want Result.ok(42)", got)
		}
		if res.steps == 0 {
			t.Fatal("concurrent run pumped zero steps — its pump never ran")
		}
	}
	if seen != runs {
		t.Fatalf("collected %d outcomes, want %d", seen, runs)
	}
}
