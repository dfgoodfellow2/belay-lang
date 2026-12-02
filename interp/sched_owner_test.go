package interp

import (
	"io"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// settleBudget is a generous settle-phase bound for the tests: the fixtures
// schedule a handful of tasks, so the budget is only there to satisfy the
// bounded API, never to fire.
const settleBudget = 10000

// TestSpawnOwnerTag pins the IT5-2a attribution rule: a spawn made while a
// loop context is installed carries that loop's tag, and a spawn made outside
// one carries nil (the main/top-level case).
func TestSpawnOwnerTag(t *testing.T) {
	src := `fn worker() -> Int
{
  1
}

fn main(spawner: SpawnCapability) -> Int
{
  0
}
`
	prog := loadSource(t, src)
	gym := NewGym(1, io.Discard)
	in := New(prog, gym, Options{})

	orders := LoopID{Name: "orders"}
	restore := in.withLoop(&orders)
	if _, err := in.spawnTask("worker", nil, 1, 1); err != nil {
		t.Fatalf("spawn in loop context: %s", err.Error())
	}
	restore()

	if _, err := in.spawnTask("worker", nil, 2, 1); err != nil {
		t.Fatalf("main-level spawn: %s", err.Error())
	}

	if len(gym.tasks) != 2 {
		t.Fatalf("tasks = %d, want 2", len(gym.tasks))
	}
	if gym.tasks[0].owner == nil || gym.tasks[0].owner.Name != "orders" {
		t.Fatalf("loop spawn owner = %v, want orders", gym.tasks[0].owner)
	}
	if gym.tasks[1].owner != nil {
		t.Fatalf("main-level spawn owner = %v, want nil", gym.tasks[1].owner)
	}

	// The tag is metadata only: it is not a program value, and normal program
	// behavior does not read it.
	if got := gym.childrenOf(LoopID{Name: "orders"}); len(got) != 1 || got[0] != gym.tasks[0] {
		t.Fatalf("childrenOf(orders) = %v, want just the tagged task", got)
	}
	if got := gym.childrenOf(LoopID{Name: "billing"}); len(got) != 0 {
		t.Fatalf("childrenOf(billing) = %v, want empty", got)
	}
}

// TestSpawnInMainHasNoOwner drives the real entry path: the main task and the
// task it spawns are both untagged, so programs without runloops take exactly
// the pre-IT5-2a scheduler path.
func TestSpawnInMainHasNoOwner(t *testing.T) {
	src := `fn worker() -> Int
{
  1
}

fn main(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("worker")
  0
}
`
	prog := loadSource(t, src)
	gym := NewGym(1, io.Discard)
	in := New(prog, gym, Options{})
	if _, err := in.RunEntry(); err != nil {
		t.Fatalf("run: %s", err.Error())
	}
	if len(gym.tasks) != 2 {
		t.Fatalf("tasks = %d, want main + worker", len(gym.tasks))
	}
	for _, task := range gym.tasks {
		if task.owner != nil {
			t.Fatalf("task %q owner = %v, want nil outside a runloop", task.name, task.owner)
		}
	}
}

// TestChildrenOfAndSettleChildren pins the join seam: childrenOf enumerates
// exactly the loop's tasks, and settling the loop runs them — including the
// transitive child spawned by an owned task — in the scheduler's order.
func TestChildrenOfAndSettleChildren(t *testing.T) {
	src := `fn leaf() -> Int
{
  1
}

fn parent(spawner: SpawnCapability) -> Int
{
  let t: task = spawner.spawn("leaf")
  0
}

fn worker() -> Int
{
  2
}

fn main(spawner: SpawnCapability) -> Int
{
  0
}
`
	prog := loadSource(t, src)
	gym := NewGym(1, io.Discard)
	in := New(prog, gym, Options{})
	spawnCap := gym.CapabilityFor(capType("SpawnCapability"), "spawner")

	orders := LoopID{Name: "orders"}
	restore := in.withLoop(&orders)
	if _, err := in.spawnTask("parent", []Value{spawnCap}, 1, 1); err != nil {
		t.Fatalf("spawn parent: %s", err.Error())
	}
	restore()

	billing := LoopID{Name: "billing"}
	restore = in.withLoop(&billing)
	if _, err := in.spawnTask("worker", nil, 1, 1); err != nil {
		t.Fatalf("spawn billing worker: %s", err.Error())
	}
	restore()

	if got := gym.childrenOf(orders); len(got) != 1 || got[0].name != "parent" {
		t.Fatalf("childrenOf(orders) before settle = %v, want just parent", got)
	}
	if gym.childrenSettled(orders) {
		t.Fatal("childrenSettled(orders) = true before the parent ran")
	}

	if err := in.settleChildren(orders, settleBudget, 1, 1); err != nil {
		t.Fatalf("settleChildren(orders): %s", err.Error())
	}
	if !gym.childrenSettled(orders) {
		t.Fatal("childrenSettled(orders) = false after settleChildren")
	}

	children := gym.childrenOf(orders)
	if len(children) != 2 {
		t.Fatalf("childrenOf(orders) after settle = %d tasks, want parent + transitive leaf", len(children))
	}
	for _, child := range children {
		if child.owner == nil || child.owner.Name != "orders" {
			t.Fatalf("child %q owner = %v, want orders", child.name, child.owner)
		}
		if child.status != taskOK {
			t.Fatalf("child %q status = %v, want ok", child.name, child.status)
		}
	}
	if children[0].name != "parent" || children[1].name != "leaf" {
		t.Fatalf("childrenOf order = %q,%q, want creation order parent,leaf", children[0].name, children[1].name)
	}
	if got := gym.childrenOf(billing); len(got) != 1 || got[0].name != "worker" {
		t.Fatalf("childrenOf(billing) = %v, want just worker", got)
	}
}

// TestSettleChildrenDeadlock pins the drain's honest exit: a loop child parked
// on a rendezvous no task can satisfy makes settling E_DEADLOCK, never a hang.
func TestSettleChildrenDeadlock(t *testing.T) {
	src := `fn stuck(channels: ChanCapability, ch: chan<Int>) -> Int
{
  let r: Result<Int, ChanError> = channels.recv(ch)
  0
}

fn parent(channels: ChanCapability, spawner: SpawnCapability) -> Int
{
  let ch: chan<Int> = channels.new(0)
  let t: task = spawner.spawn("stuck", channels, ch)
  0
}

fn main(spawner: SpawnCapability) -> Int
{
  0
}
`
	prog := loadSource(t, src)
	gym := NewGym(1, io.Discard)
	in := New(prog, gym, Options{})
	chanCap := gym.CapabilityFor(capType("ChanCapability"), "channels")
	spawnCap := gym.CapabilityFor(capType("SpawnCapability"), "spawner")

	orders := LoopID{Name: "orders"}
	restore := in.withLoop(&orders)
	_, err := in.spawnTask("parent", []Value{chanCap, spawnCap}, 1, 1)
	restore()
	if err != nil {
		t.Fatalf("spawn parent: %s", err.Error())
	}

	err = in.settleChildren(orders, settleBudget, 1, 1)
	if err == nil {
		t.Fatal("settling a loop with a blocked child succeeded")
	}
	if err.Code != belayerr.EDeadlock {
		t.Fatalf("code = %s, want E_DEADLOCK", err.Code)
	}
}
