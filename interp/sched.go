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
}

// newTask appends a task to the run's table. Ids start at 1 and are the
// table index + 1, so a forged handle is detectable (task() bounds-checks).
//
// COPY-ON-BOUNDARY (memory-arc milestone ①): the task table retains its own
// clone of the arguments, never the caller's values. A task outlives the spawn
// statement (it is picked up at a later schedule point), so a region-owned
// argument must not be reachable through taskState.args.
func (g *Gym) newTask(name string, fn *Func, args []Value, line, col int) *taskState {
	owned := make([]Value, len(args))
	for i, arg := range args {
		owned[i] = cloneValue(arg)
	}
	t := &taskState{
		id:     int64(len(g.tasks)) + 1,
		name:   name,
		fn:     fn,
		args:   owned,
		line:   line,
		col:    col,
		status: taskRunning,
	}
	g.tasks = append(g.tasks, t)
	return t
}

// task resolves a task handle id, or nil when the run never issued it.
func (g *Gym) task(id int64) *taskState {
	if id < 1 || id > int64(len(g.tasks)) {
		return nil
	}
	return g.tasks[id-1]
}

// enqueue makes an unstarted task ready.
func (g *Gym) enqueue(t *taskState) { g.ready = append(g.ready, t.id) }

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
	g := in.gym
	n := len(g.ready)
	if n == 0 {
		return nil
	}
	idx := 0
	if n > 1 {
		idx = int(g.sched.Int64N(int64(n)))
	}
	id := g.ready[idx]
	g.ready = append(g.ready[:idx], g.ready[idx+1:]...)
	return g.task(id)
}

// runTask runs one task to completion (or to a crash). A body failure becomes
// TaskStatus.crashed — a value the monitor polls — except the two run-wide
// guards: a fuel exhaustion and a deadlock abort the run, because they mean the
// model itself cannot continue honestly (a per-task crash would hide the fact
// that the budget or the scheduler is exhausted).
func (in *Interp) runTask(t *taskState) *belayerr.Err {
	t.started = true
	prev := in.current
	in.current = t
	_, err := in.invoke(t.fn, t.args, t.line, t.col)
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
func (in *Interp) pumpUntil(done func() bool, waiting string, line, col int) *belayerr.Err {
	if in.current != nil {
		in.current.waiting = waiting
		defer func() { in.current.waiting = "" }()
	}
	for !done() {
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
	for _, t := range in.gym.tasks {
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
	t := in.gym.newTask(name, fn, args, line, col)
	in.gym.enqueue(t)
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
	t := in.gym.task(handle.ID)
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
