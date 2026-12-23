package interp

import (
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// M28a: the deterministic scheduler.
//
// Concurrency in the gym is a MODEL, not real parallelism: the gym is a
// single-threaded Go program, and this file is the whole scheduler. A run has
// one MAIN task and any number of spawned tasks; a task is a named function
// plus its already-evaluated arguments (there are no closure values, so a task
// is named, not captured). The same program and seed always produce the same
// execution, byte for byte.
//
// The four rules that make that true:
//
//  1. RUN TO COMPLETION, EXCEPT AT A RENDEZVOUS. A started task runs until it
//     returns, fails, or blocks on an unbuffered channel operation. It is never
//     preempted at an arbitrary step, so a task's own effects between blocking
//     points are atomic with respect to other tasks.
//
//  2. THE PUMP. A blocked task needs no saved continuation: its call stack
//     stays alive on the Go stack, and its channel operation runs READY tasks
//     until the rendezvous can complete, then returns to the blocked task.
//     Suspension is that nesting. A chain of parked tasks is therefore a Go
//     stack, bounded by the call-depth guard (`--fuel` and the depth limit are
//     both run-wide).
//
//  3. THE SEEDED PICK. With one ready task the scheduler takes it, drawing
//     nothing (a single-task run is seed-independent). With several it draws
//     an index from the gym's scheduler stream and removes that entry. The
//     stream is seeded from the run seed and is SEPARATE from the program's
//     `random` capability, so scheduling never perturbs `random` and vice
//     versa. Pick order is the model's only seeded choice; everything else
//     follows from the program, so different seeds may interleave differently
//     and the same seed never does.
//
//  4. SPAWN DOES NOT PREEMPT. `spawn` appends the new task to the ready queue
//     and returns the handle immediately; the spawned body starts at the next
//     pick. This is what makes the producer-before-consumer ordering explicit:
//     spawn the receiver first if the very next operation is a send.
//
// Ordering axioms (declared here, pinned by the interpreter tests):
//
//   - The ready queue is FIFO in spawn order; a pick removes one entry and
//     leaves the rest in order.
//   - Rendezvous waiters are FIFO per channel, per direction: the oldest
//     parked send is the one a recv takes, the oldest parked recv is the one a
//     send fills.
//   - A blocked task RESUMES when the pump that satisfied it unwinds, i.e.
//     AFTER the task that satisfied it finishes or blocks. A send consumed by
//     recv therefore returns after the receiving task has moved on.
//   - After the main task returns, the run DRAINS the ready queue: every
//     spawned task runs to completion before the run reports its value.
//   - The step budget is shared, so fuel is charged across tasks.
//   - A deadlock (nothing ready, everything blocked) is E_DEADLOCK, never a
//     hang; a crashed task is a TaskStatus value; a crash nobody polled fails
//     the run closed.

// LoopID is the scheduler-level identity of a runloop instance (IT5-2a). Its
// name is the loop declaration's name, which is also the loop's partition key;
// a run declares at most one instance per loop and nested loops are refused, so
// the name identifies the owner. The tag is scheduling metadata only: no
// Value, capability, or diagnostic surface renders it to the program, and the
// language accounting is unchanged.
type LoopID struct {
	Name string
}

// taskStatus is a task's lifecycle state. It mirrors the Base TaskStatus enum:
// running -> ok, or running -> crashed.
type taskStatus int

const (
	taskRunning taskStatus = iota
	taskOK
	taskCrashed
)

// taskState is one schedulable task: its function, its bound arguments, and
// its lifecycle. A task never leaves the table, so its handle stays valid for
// the whole run (polling a finished task is legal and reports the same status).
type taskState struct {
	id   int64
	name string
	fn   *Func
	args []Value
	// line and col are the spawn site, used for diagnostics.
	line, col int
	status    taskStatus
	// reason is the crash diagnostic's message (empty unless crashed).
	reason string
	// observed is set when a poll reports a terminal status. The end of the
	// run refuses to hide a crash nobody looked at (fail closed, rule 10).
	observed bool
	// started is true once the task has begun. The ready queue holds only
	// unstarted tasks: a started task is either running on the Go stack or
	// parked inside its pump, and in both cases it is not schedulable.
	started bool
	// waiting names the operation a parked task is blocked on, for the
	// deadlock diagnostic. Empty when the task is not blocked.
	waiting string
	// owner is the runloop whose handler (transitively) spawned this task, or
	// nil for main/top-level spawns. IT5-2a attaches the tag so the IT5-2b
	// drain can join the loop's child closure; nothing reads it yet, so the
	// tag is inert and programs without runloops behave exactly as before.
	// It is scheduling metadata, never a program value.
	owner *LoopID
}

// newTask appends a task to the run's table. Ids start at 1 and are the
// table index + 1, so a forged handle is detectable (task() bounds-checks).
//
// COPY-ON-BOUNDARY (memory-arc milestone ①): the task table retains its own
// clone of the arguments, never the caller's values. A task outlives the spawn
// statement (it is picked up at a later schedule point), so a region-owned
// argument must not be reachable through taskState.args.
//
// The table is PER-RUN state owned by the Interp (the concurrency arc's I2
// cutover): one request owns its table, so concurrent requests never race the
// appends, and a run's end-of-run crash scan (`unobservedCrash`) sees only its
// own tasks — never another request's unpolled crash.
func (in *Interp) newTask(name string, fn *Func, args []Value, line, col int) *taskState {
	return in.newTaskOwnedBy(nil, name, fn, args, line, col)
}

// newTaskOwnedBy is newTask with the scheduler's owner-loop tag (IT5-2a). The
// tag is copied so a later mutation of the caller's LoopID cannot retag a task
// that is already attributed.
func (in *Interp) newTaskOwnedBy(owner *LoopID, name string, fn *Func, args []Value, line, col int) *taskState {
	owned := make([]Value, len(args))
	for i, arg := range args {
		owned[i] = cloneValue(arg)
	}
	var tag *LoopID
	if owner != nil {
		copied := *owner
		tag = &copied
	}
	t := &taskState{
		id:     int64(len(in.tasks)) + 1,
		name:   name,
		fn:     fn,
		args:   owned,
		line:   line,
		col:    col,
		status: taskRunning,
		owner:  tag,
	}
	in.tasks = append(in.tasks, t)
	return t
}

// task resolves a task handle id, or nil when the run never issued it.
func (in *Interp) task(id int64) *taskState {
	if id < 1 || id > int64(len(in.tasks)) {
		return nil
	}
	return in.tasks[id-1]
}

// enqueue makes an unstarted task ready.
func (in *Interp) enqueue(t *taskState) { in.ready = append(in.ready, t.id) }

// withLoop installs loop as the dynamic owner-loop tag and returns a restore
// function. The IT5-2b runtime wraps a handler call in it, so every task the
// handler spawns — and every task those tasks spawn, transitively — carries the
// tag. It is scheduling metadata only; no program surface reads it.
func (in *Interp) withLoop(loop *LoopID) func() {
	prev := in.loop
	in.loop = loop
	return func() { in.loop = prev }
}

// childrenOf returns every task the scheduler attributed to loop, in creation
// order. This is the set the IT5-2b drain settles (§3.2 step 3); the returned
// slice is fresh, so a caller cannot retag the table through it.
func (in *Interp) childrenOf(loop LoopID) []*taskState {
	var out []*taskState
	for _, t := range in.tasks {
		if t.owner != nil && t.owner.Name == loop.Name {
			out = append(out, t)
		}
	}
	return out
}

// childrenSettled reports whether every task attributed to loop has reached a
// terminal status. It is the done-predicate for the drain's join.
func (in *Interp) childrenSettled(loop LoopID) bool {
	for _, t := range in.tasks {
		if t.owner != nil && t.owner.Name == loop.Name && t.status == taskRunning {
			return false
		}
	}
	return true
}

// settleChildren runs ready tasks until every task attributed to loop is
// terminal. The IT5-2b drain consumes this as §3.2 step 3: children are never
// cancelled, and a child blocked with no runnable task is the deterministic
// E_DEADLOCK rather than a hang. Order is the scheduler's ready-queue order.
//
// budget is the settle-phase bound on pump iterations, distinct from the
// run-wide fuel counter (IT-5 §11.3): a loop's shutdown must not consume the
// program's budget, and a settle that cannot reach its done-predicate within
// the bound exits honestly instead of running forever.
func (in *Interp) settleChildren(loop LoopID, budget, line, col int) *belayerr.Err {
	return in.pumpUntilBudget(func() bool { return in.childrenSettled(loop) },
		"runloop `"+loop.Name+"` children to settle", budget, line, col)
}

// taskID is the id of the task currently executing, or 0 outside a task body.
func (in *Interp) taskID() int64 {
	if in.current == nil {
		return 0
	}
	return in.current.id
}

// nextReady removes and returns one ready task, or nil when the queue is
// empty. The pick rule is the model's one seeded choice (see the file comment).
func (in *Interp) nextReady() *taskState {
	n := len(in.ready)
	if n == 0 {
		return nil
	}
	idx := 0
	if n > 1 {
		idx = int(in.sched.Int64N(int64(n)))
	}
	id := in.ready[idx]
	in.ready = append(in.ready[:idx], in.ready[idx+1:]...)
	return in.task(id)
}

// runTask runs one task to completion (or to a crash). A body failure becomes
// TaskStatus.crashed — a value the monitor polls — except the two run-wide
// guards: a fuel exhaustion and a deadlock abort the run, because they mean the
// model itself cannot continue honestly (a per-task crash would hide the fact
// that the budget or the scheduler is exhausted).
func (in *Interp) runTask(t *taskState) *belayerr.Err {
	t.started = true
	prev := in.current
	prevLoop := in.loop
	in.current = t
	// A task inherits its owner loop for the duration of its body, so a spawn
	// inside it is attributed transitively (§3.2 step 3).
	in.loop = t.owner
	_, err := in.invoke(t.fn, t.args, t.line, t.col)
	in.loop = prevLoop
	in.current = prev
	if err != nil {
		t.status = taskCrashed
		t.reason = err.Msg
		if fatalTaskErr(err) {
			return err
		}
		return nil
	}
	t.status = taskOK
	return nil
}

// fatalTaskErr reports whether err aborts the whole run instead of becoming a
// task crash value. Fuel and deadlock are scheduler/guard failures, not
// program-level expected failures.
func fatalTaskErr(err *belayerr.Err) bool {
	return err != nil && (err.Code == belayerr.EFuel || err.Code == belayerr.EDeadlock)
}

// pumpUntil runs ready tasks until done() reports the blocked operation can
// proceed. This is the suspension mechanism: the blocked task's stack stays
// alive while other tasks run. When nothing is ready and done() is still false,
// no future event can unblock the task, so the run fails with E_DEADLOCK rather
// than hanging. waiting names the blocked operation for that diagnostic.
//
// It is the unbounded form (budget 0); the settle path passes an explicit
// budget through pumpUntilBudget.
func (in *Interp) pumpUntil(done func() bool, waiting string, line, col int) *belayerr.Err {
	return in.pumpUntilBudget(done, waiting, 0, line, col)
}

// pumpUntilBudget is pumpUntil with a bound on pump iterations. A non-positive
// budget means unbounded. A budget that runs out before done() reports true is
// a scheduler guard failure: the settle phase cannot silently succeed or hang,
// so it exits with E_DEADLOCK naming the exhausted budget. (The dedicated
// drain code E_DRAIN_EXCEEDED lands with the IT5-2b-ii drain mechanics.)
func (in *Interp) pumpUntilBudget(done func() bool, waiting string, budget, line, col int) *belayerr.Err {
	if in.current != nil {
		in.current.waiting = waiting
		defer func() { in.current.waiting = "" }()
	}
	for i := 0; !done(); i++ {
		if budget > 0 && i >= budget {
			return belayerr.Deadlock(line, col,
				"deadlock: "+waiting+" exceeded its settle budget of "+strconv.Itoa(budget)+" scheduled tasks", []string{
					"the settle phase is bounded so a loop shutdown cannot run forever",
					"a child that never reaches a terminal status is a scheduler deadlock, not a waitable state",
				}...)
		}
		t := in.nextReady()
		if t == nil {
			who := "a task"
			if in.current != nil {
				who = "task #" + strconv.FormatInt(in.current.id, 10) + " (`" + in.current.name + "`)"
			}
			return belayerr.Deadlock(line, col,
				"deadlock: "+who+" is blocked on "+waiting+" and no task can run", []string{
					"every task is blocked on a channel and no task is ready to unblock one",
					"spawn the peer task before the blocking operation, or send/recv on a buffered channel",
					"a buffered channel returns ChanError.full/empty instead of suspending when it cannot proceed",
				}...)
		}
		if err := in.runTask(t); err != nil {
			return err
		}
	}
	return nil
}

// drainTasks runs every remaining ready task to completion. It is called once,
// after the main task returns, so a run's work is never cut short by its entry
// point finishing first.
func (in *Interp) drainTasks() *belayerr.Err {
	for {
		t := in.nextReady()
		if t == nil {
			return nil
		}
		if err := in.runTask(t); err != nil {
			return err
		}
	}
}

// unobservedCrash enforces rule 10 at the end of the run: a spawned task's
// crash is a value, but a value nobody polled would be a silently lost failure.
// The run fails closed instead, naming the task and its reason.
func (in *Interp) unobservedCrash() *belayerr.Err {
	for _, t := range in.tasks {
		if t.status != taskCrashed || t.observed {
			continue
		}
		return belayerr.Runtime(t.line, t.col,
			"spawned task `"+t.name+"` crashed and its crash was never observed", []string{
				"a task crash is a value: poll the handle to observe it (`spawn.poll(t)`)",
				"an unobserved crash fails the run closed rather than hiding a failure",
				"the crash was: " + t.reason,
			}...)
	}
	return nil
}

// spawnTask implements `spawn(name, args...)`. The program is resolved at spawn
// time and everything is checked before the task is enqueued: an unknown name,
// a generic task, or a wrong arity is a call-site runtime error (fail closed),
// not a task that silently does nothing.
//
// Spawn does not preempt: the task is appended to the ready queue and the
// handle is returned. The body starts at the next pick (documented in the file
// comment).
func (in *Interp) spawnTask(name string, args []Value, line, col int) (Value, *belayerr.Err) {
	if in.prog == nil {
		return nil, belayerr.Runtime(line, col, "`spawn` needs a loaded program")
	}
	fn, ok := in.prog.Fns[name]
	if !ok {
		hints := []string{}
		for _, cand := range belayerr.DidYouMean(name, in.prog.FunctionNames()) {
			hints = append(hints, "did you mean `"+cand+"`?")
		}
		hints = append(hints,
			"spawn names a same-file function: `spawn(\"worker\", ...)`",
			"available functions: "+joinNames(in.prog.FunctionNames()))
		return nil, belayerr.Runtime(line, col, "spawn: no function named `"+name+"`", hints...)
	}
	if len(fn.TypeParams) > 0 {
		return nil, belayerr.Runtime(line, col,
			"spawn: `"+name+"` is generic; a task must be monomorphic", []string{
				"a spawned task is one concrete function, so it has no type arguments to infer",
				"wrap the generic call in a monomorphic fn and spawn that",
			}...)
	}
	if len(args) != len(fn.Params) {
		hints := []string{
			"task `" + name + "` declares " + strconv.Itoa(len(fn.Params)) + " parameter(s)",
			"arguments after the task name are bound positionally",
		}
		if sig := funcSignatureText(fn); sig != "" {
			hints = append(hints, "signature: `"+sig+"`")
		}
		return nil, belayerr.Runtime(line, col,
			"spawn: `"+name+"` expects "+strconv.Itoa(len(fn.Params))+" argument(s), got "+strconv.Itoa(len(args)),
			hints...)
	}
	t := in.newTaskOwnedBy(in.loop, name, fn, args, line, col)
	in.enqueue(t)
	return TaskValue{ID: t.id}, nil
}

// pollTask implements `poll(t)`: the deterministic join. It runs ready tasks
// until the target settles, then reports its TaskStatus. Reporting a terminal
// status marks the crash observed, which is what lets the end-of-run check
// distinguish a handled crash from a lost one.
//
// A task cannot poll itself: it is running by definition, and joining yourself
// can never terminate.
func (in *Interp) pollTask(tv Value, line, col int) (Value, *belayerr.Err) {
	handle, ok := tv.(TaskValue)
	if !ok {
		return nil, argTypeErr("spawn", "poll", 0, tv, "task", line, col)
	}
	t := in.task(handle.ID)
	if t == nil {
		return nil, belayerr.Runtime(line, col,
			"task handle #"+strconv.FormatInt(handle.ID, 10)+" is not live in this run", []string{
				"a task handle is returned by `spawn(name, args...)`",
				"task handles cannot be forged; an id the run never issued is a runtime error",
			}...)
	}
	if in.current == t {
		return nil, belayerr.Runtime(line, col,
			"a task cannot poll itself", []string{
				"poll joins the target task, and a task cannot join itself",
				"poll a handle you were given, or let the task return and communicate over a channel",
			}...)
	}
	if err := in.pumpUntil(func() bool { return t.status != taskRunning },
		"task #"+strconv.FormatInt(t.id, 10)+" (`"+t.name+"`) to settle", line, col); err != nil {
		return nil, err
	}
	switch t.status {
	case taskOK:
		t.observed = true
		return EnumValue{Type: "TaskStatus", Case: "ok"}, nil
	case taskCrashed:
		t.observed = true
		return EnumValue{Type: "TaskStatus", Case: "crashed", Payload: StringValue(t.reason)}, nil
	}
	return EnumValue{Type: "TaskStatus", Case: "running"}, nil
}

// funcSignatureText renders a function's declared signature for diagnostics.
func funcSignatureText(fn *Func) string {
	if fn == nil {
		return ""
	}
	parts := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		parts[i] = p.Name + ": " + typeLabel(p.Type)
	}
	sig := fn.Name + "(" + strings.Join(parts, ", ") + ")"
	if fn.Return != nil {
		sig += " -> " + typeLabel(fn.Return)
	}
	return sig
}

func joinNames(names []string) string {
	if len(names) == 0 {
		return "(none)"
	}
	return strings.Join(names, ", ")
}
